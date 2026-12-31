package record

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/kbukum/gokit/dataset/payload"
	"github.com/kbukum/gokit/dataset/stage"
	apperrors "github.com/kbukum/gokit/errors"
	"github.com/kbukum/gokit/fs"
	"github.com/kbukum/gokit/stream"
)

// FileSource is a [stage.Source] that reads a tabular file in one of the supported [Format]s.
// Reading is deferred to stream time and bounded by limits,
// so the source composes with the generic collector. Its cache key fingerprints the format
// and path.
type FileSource struct {
	name   string
	path   string
	format Format
	limits payload.Limits
}

// NewFileSource returns a file-backed record source in the given format.
func NewFileSource(name, path string, format Format, limits payload.Limits) *FileSource {
	return &FileSource{name: name, path: path, format: format, limits: limits.WithDefaults()}
}

// Name returns the source's identifier.
func (s *FileSource) Name() string { return s.name }

// CacheKey fingerprints the source by format and path.
func (s *FileSource) CacheKey() json.RawMessage {
	return stage.Config(map[string]string{"format": s.format.String(), "path": s.path})
}

// Stream reads the file lazily, surfacing any read
// or parse error on the first pull rather than at construction time.
func (s *FileSource) Stream(context.Context) *stream.Pipeline[Record] {
	return stream.FromFunc(func(ctx context.Context) stream.Iterator[Record] {
		p, err := s.read()
		if err != nil {
			return &failIter{err: err}
		}
		return p.Iter(ctx)
	})
}

// read dispatches to the reader for the configured format.
func (s *FileSource) read() (*stream.Pipeline[Record], error) {
	switch s.format {
	case FormatCSV:
		return ReadCSV(s.path, s.limits)
	case FormatJSONArray:
		return ReadJSONArray(s.path, s.limits)
	case FormatJSONLines:
		return ReadJSONLines(s.path, s.limits)
	default:
		return nil, apperrors.InvalidInput("format", "unknown record format")
	}
}

// FileTarget is a [stage.Target] that writes records to a file in one of the supported [Format]s via an atomic replace,
// so a partial write never leaves a truncated file. The file is cumulative: records already in it are kept,
// so an incremental run adds to an earlier one. Publishing is at least once; [FileTarget.Reset] starts over.
type FileTarget struct {
	name    string
	path    string
	format  Format
	loaded  bool
	base    []byte
	records []Record
}

var _ stage.Resettable = (*FileTarget)(nil)

// NewFileTarget returns a file-backed record target in the given format.
func NewFileTarget(name, path string, format Format) *FileTarget {
	return &FileTarget{name: name, path: path, format: format}
}

// Name returns the target's identifier.
func (t *FileTarget) Name() string { return t.name }

// Reset removes the file.
func (t *FileTarget) Reset(context.Context) error {
	if err := os.Remove(t.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return apperrors.Internal(err)
	}
	t.loaded, t.base, t.records = true, nil, nil
	return nil
}

// Publish adds the records to the file and reports the total record count now on disk.
// Publishing is driven from the collector's single main loop,
// so the accumulator is not shared across goroutines.
func (t *FileTarget) Publish(ctx context.Context, items *stream.Pipeline[Record]) (stage.PublishResult, error) {
	if err := t.load(); err != nil {
		return stage.PublishResult{}, err
	}
	collected, err := stream.Collect(ctx, items)
	if err != nil {
		return stage.PublishResult{}, err
	}
	records := append(slices.Clip(t.records), collected...)
	content, n, err := t.render(ctx, records)
	if err != nil {
		return stage.PublishResult{}, err
	}
	if err := fs.WriteAtomicReplace(t.path, content, "record-"); err != nil {
		return stage.PublishResult{}, err
	}
	t.records = records
	return stage.PublishResult{
		TargetName:       t.name,
		Location:         t.path,
		RecordsPublished: n,
	}, nil
}

// load reads the records already in the file once, within the default payload limit.
func (t *FileTarget) load() error {
	if t.loaded {
		return nil
	}
	data, err := fs.ReadFileLimit(t.path, payload.DefaultLimits().MaxInMemoryBytes)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	t.loaded, t.base = true, data
	return nil
}

// render appends records to the loaded content. JSON formats keep earlier records byte for byte, so numbers keep their precision.
func (t *FileTarget) render(ctx context.Context, records []Record) (content []byte, total int, err error) {
	var buf bytes.Buffer
	switch t.format {
	case FormatCSV:
		old, err := ParseCSV(t.base)
		if err != nil {
			return nil, 0, err
		}
		n, err := WriteCSV(ctx, &buf, stream.FromSlice(append(old, records...)))
		return buf.Bytes(), n, err
	case FormatJSONLines:
		old, err := ParseJSONLines(t.base)
		if err != nil {
			return nil, 0, err
		}
		buf.Write(t.base)
		if len(t.base) > 0 && !bytes.HasSuffix(t.base, []byte("\n")) {
			buf.WriteByte('\n')
		}
		n, err := WriteJSONLines(ctx, &buf, stream.FromSlice(records))
		return buf.Bytes(), len(old) + n, err
	case FormatJSONArray:
		var rows []json.RawMessage
		if len(t.base) > 0 {
			if err := json.Unmarshal(t.base, &rows); err != nil {
				return nil, 0, apperrors.InvalidInput("json_array", "existing file is not a JSON array").WithCause(err)
			}
		}
		for _, rec := range records {
			row, err := json.Marshal(rec.ToJSON())
			if err != nil {
				return nil, 0, apperrors.Internal(err)
			}
			rows = append(rows, row)
		}
		data, err := json.Marshal(rows)
		if err != nil {
			return nil, 0, apperrors.Internal(err)
		}
		return data, len(rows), nil
	default:
		return nil, 0, apperrors.InvalidInput("format", "unknown record format")
	}
}

// failIter yields err on first pull, deferring a read error into the stream.
type failIter struct{ err error }

func (it *failIter) Next(context.Context) (Record, bool, error) { return Record{}, false, it.err }
func (it *failIter) Close() error                               { return nil }
