package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/kbukum/gokit/fs"
	"github.com/kbukum/gokit/logging"
	"github.com/kbukum/gokit/storage"
)

// stagingDir holds in-progress Create files on the same filesystem as the objects but outside the key namespace.
const stagingDir = ".gokit-staging"

var errReservedKey = errors.New("storage: key is reserved for local staging")

func checkKey(key string) error {
	clean := filepath.ToSlash(filepath.Clean("/" + key))
	if clean == "/"+stagingDir || strings.HasPrefix(clean, "/"+stagingDir+"/") {
		return fmt.Errorf("%w: %q", errReservedKey, key)
	}
	return nil
}

// safePath resolves path within basePath and ensures it cannot escape via traversal.
func safePath(basePath, path string) (string, error) {
	if err := checkKey(path); err != nil {
		return "", err
	}
	// Prefix with "/" so Clean removes leading "../" sequences
	fullPath := filepath.Join(basePath, filepath.Clean("/"+path))
	if !strings.HasPrefix(fullPath, basePath+string(filepath.Separator)) && fullPath != basePath {
		return "", fmt.Errorf("storage: path %q escapes base directory", path)
	}
	return fullPath, nil
}

// Register registers a configured local storage provider into the given registry.
// Pass an optional Config to override defaults.
func Register(reg *storage.FactoryRegistry, configs ...Config) error {
	if reg == nil {
		return fmt.Errorf("local: storage registry is nil")
	}
	if len(configs) > 1 {
		return fmt.Errorf("local: at most one config may be provided, got %d", len(configs))
	}
	c := Config{}
	if len(configs) > 0 {
		c = configs[0]
	}
	c.ApplyDefaults()
	if err := c.Validate(); err != nil {
		return err
	}
	return reg.Register(storage.ProviderLocal, func(_ context.Context, _ storage.Config, _ *logging.Logger) (storage.Storage, error) {
		return NewStorage(c.BasePath)
	})
}

// Storage implements storage.Storage using the local filesystem.
type Storage struct {
	basePath string
	// renameFile performs the atomic move; it is a field so tests can exercise
	// the copy-then-delete fallback taken when a rename crosses a mount point.
	renameFile func(oldpath, newpath string) error
}

// NewStorage creates a new local filesystem storage.
func NewStorage(basePath string) (*Storage, error) {
	abs, err := filepath.Abs(basePath)
	if err != nil {
		return nil, fmt.Errorf("storage: resolve base path: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("storage: create base directory: %w", err)
	}
	return &Storage{basePath: abs, renameFile: os.Rename}, nil
}

// Upload replaces the file at path with the data from reader. Readers see the previous content until the new content
// is completely written; a failed or canceled upload leaves it unchanged.
func (s *Storage) Upload(ctx context.Context, path string, reader io.Reader) error {
	fullPath, err := s.writablePath(path)
	if err != nil {
		return err
	}
	return s.publish(ctx, reader, fullPath, func(tmp string) error {
		return os.Rename(tmp, fullPath)
	})
}

// Create writes a complete file in a staging directory outside the key namespace, then hard-links it into place, so
// the key appears atomically and only if it is absent. An occupied key returns an error wrapping [storage.ErrExists].
// The base directory tree must be one filesystem that supports hard links.
// Cancellation is checked before each read and publication. The caller must unblock a reader already inside Read.
func (s *Storage) Create(ctx context.Context, path string, reader io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	fullPath, err := s.writablePath(path)
	if err != nil {
		return err
	}
	return s.publish(ctx, reader, fullPath, func(tmp string) error {
		if err := os.Link(tmp, fullPath); err != nil {
			if errors.Is(err, os.ErrExist) {
				return storage.ExistsError(path)
			}
			return fmt.Errorf("storage: link file: %w", err)
		}
		return nil
	})
}

// writablePath resolves a key for writing without following links out of the base directory, and creates its parent.
func (s *Storage) writablePath(path string) (string, error) {
	if err := checkKey(path); err != nil {
		return "", err
	}
	fullPath, err := fs.ConfinePath(s.basePath, path)
	if err != nil {
		return "", fmt.Errorf("storage: resolve path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o750); err != nil {
		return "", fmt.Errorf("storage: create directory: %w", err)
	}
	return fullPath, nil
}

// publish stages reader's data in a temporary file and hands it to install.
func (s *Storage) publish(ctx context.Context, reader io.Reader, fullPath string, install func(tmp string) error) (resultErr error) {
	staging := filepath.Join(s.basePath, stagingDir)
	if err := os.MkdirAll(staging, 0o700); err != nil {
		return fmt.Errorf("storage: create staging directory: %w", err)
	}
	tmp, err := os.CreateTemp(staging, "write-*")
	if err != nil {
		return fmt.Errorf("storage: create temporary file: %w", err)
	}
	defer func() {
		if rErr := os.Remove(tmp.Name()); rErr != nil && !os.IsNotExist(rErr) {
			resultErr = errors.Join(resultErr, fmt.Errorf("storage: remove temporary file: %w", rErr))
		}
	}()
	_, copyErr := io.Copy(tmp, readFunc(func(p []byte) (int, error) {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		return reader.Read(p)
	}))
	mode := os.FileMode(0o640)
	if info, err := os.Stat(fullPath); err == nil {
		mode = info.Mode().Perm()
	}
	if err := errors.Join(copyErr, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("storage: write file: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return install(tmp.Name())
}

type readFunc func([]byte) (int, error)

func (f readFunc) Read(p []byte) (int, error) { return f(p) }

// Download returns a reader for the local file at the given path.
func (s *Storage) Download(_ context.Context, path string) (io.ReadCloser, error) {
	fullPath, err := safePath(s.basePath, path)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, storage.NotFoundError(path)
		}
		return nil, fmt.Errorf("storage: open file: %w", err)
	}
	return f, nil
}

// Delete removes a local file. Returns nil if the file does not exist.
func (s *Storage) Delete(_ context.Context, path string) error {
	fullPath, err := safePath(s.basePath, path)
	if err != nil {
		return err
	}
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("storage: delete file: %w", err)
	}
	return nil
}

// Exists checks whether a local file exists.
func (s *Storage) Exists(_ context.Context, path string) (bool, error) {
	fullPath, err := safePath(s.basePath, path)
	if err != nil {
		return false, err
	}
	_, err = os.Stat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("storage: stat file: %w", err)
	}
	return true, nil
}

// URL returns a file:// URL for the local file.
func (s *Storage) URL(_ context.Context, path string) (string, error) {
	fullPath, err := safePath(s.basePath, path)
	if err != nil {
		return "", err
	}
	u := &url.URL{Scheme: "file", Path: fullPath}
	return u.String(), nil
}

// Head returns metadata for a single local file.
func (s *Storage) Head(_ context.Context, path string) (storage.FileInfo, error) {
	fullPath, err := safePath(s.basePath, path)
	if err != nil {
		return storage.FileInfo{}, err
	}
	info, err := os.Stat(fullPath)
	if err != nil {
		if os.IsNotExist(err) {
			return storage.FileInfo{}, storage.NotFoundError(path)
		}
		return storage.FileInfo{}, fmt.Errorf("storage: stat file: %w", err)
	}
	if info.IsDir() {
		return storage.FileInfo{}, fmt.Errorf("storage: not a file: %s", path)
	}
	ct := mime.TypeByExtension(filepath.Ext(fullPath))
	if ct == "" {
		ct = "application/octet-stream"
	}
	return storage.FileInfo{
		Path:         path,
		Size:         info.Size(),
		LastModified: info.ModTime(),
		ContentType:  ct,
	}, nil
}

// Copy duplicates the file at srcPath to dstPath, leaving the source in place.
func (s *Storage) Copy(ctx context.Context, srcPath, dstPath string) error {
	if err := storage.CheckDistinctPaths("Copy", srcPath, dstPath); err != nil {
		return err
	}
	return s.copyFile(ctx, srcPath, dstPath)
}

// Rename moves the file at srcPath to dstPath. It uses an atomic os.Rename when
// possible and falls back to a copy followed by a delete only when the rename
// crosses a device boundary (syscall.EXDEV) that os.Rename cannot handle; any
// other rename error is returned so a permission or I/O failure never silently
// downgrades to a non-atomic, potentially destructive operation.
func (s *Storage) Rename(ctx context.Context, srcPath, dstPath string) error {
	if err := errors.Join(checkKey(srcPath), checkKey(dstPath)); err != nil {
		return err
	}
	if err := storage.CheckDistinctPaths("Rename", srcPath, dstPath); err != nil {
		return err
	}
	srcFull, err := fs.ConfineExistingPath(s.basePath, srcPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storage.NotFoundError(srcPath)
		}
		return fmt.Errorf("storage: resolve source: %w", err)
	}
	dstFull, err := fs.ConfinePath(s.basePath, dstPath)
	if err != nil {
		return fmt.Errorf("storage: resolve destination: %w", err)
	}
	if mErr := os.MkdirAll(filepath.Dir(dstFull), 0o750); mErr != nil {
		return fmt.Errorf("storage: create directory: %w", mErr)
	}
	rErr := s.renameFile(srcFull, dstFull)
	if rErr == nil {
		return nil
	}
	if !errors.Is(rErr, syscall.EXDEV) {
		return fmt.Errorf("storage: rename file: %w", rErr)
	}
	if cErr := s.copyFile(ctx, srcPath, dstPath); cErr != nil {
		return cErr
	}
	if remErr := os.Remove(srcFull); remErr != nil {
		return fmt.Errorf("storage: delete source file: %w", remErr)
	}
	return nil
}

// copyFile copies srcPath to dstPath within the base directory, publishing the destination atomically. Both paths are
// resolved through the filesystem (fs.ConfineExistingPath / fs.ConfinePath) so a
// symlinked key cannot read from or overwrite a file outside basePath, and the
// source permissions and modification time are preserved.
func (s *Storage) copyFile(ctx context.Context, srcPath, dstPath string) error {
	if err := checkKey(srcPath); err != nil {
		return err
	}
	srcFull, err := fs.ConfineExistingPath(s.basePath, srcPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return storage.NotFoundError(srcPath)
		}
		return fmt.Errorf("storage: resolve source: %w", err)
	}
	dstFull, err := s.writablePath(dstPath)
	if err != nil {
		return err
	}
	source, err := os.Open(srcFull)
	if err != nil {
		return fmt.Errorf("storage: open source: %w", err)
	}
	defer source.Close() //nolint:errcheck // read-only
	info, err := source.Stat()
	if err != nil {
		return fmt.Errorf("storage: stat source: %w", err)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("storage: not a file: %s", srcPath)
	}
	if dstInfo, err := os.Stat(dstFull); err == nil && os.SameFile(info, dstInfo) {
		return fmt.Errorf("storage: copy source and destination are the same file: %s", srcPath)
	}
	return s.publish(ctx, source, dstFull, func(tmp string) error {
		if err := errors.Join(os.Chmod(tmp, info.Mode().Perm()), os.Chtimes(tmp, info.ModTime(), info.ModTime())); err != nil {
			return fmt.Errorf("storage: copy metadata: %w", err)
		}
		if err := os.Rename(tmp, dstFull); err != nil {
			return fmt.Errorf("storage: publish copy: %w", err)
		}
		return nil
	})
}

// List returns metadata for all files whose slash-separated key starts with prefix.
func (s *Storage) List(_ context.Context, prefix string) ([]storage.FileInfo, error) {
	if err := checkKey(prefix); err != nil {
		return nil, err
	}
	want := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+prefix)), "/")
	if strings.HasSuffix(prefix, "/") && want != "" {
		want += "/"
	}
	// Walk the deepest directory every matching key lives in.
	baseDir, err := safePath(s.basePath, want[:strings.LastIndex(want, "/")+1])
	if err != nil {
		return nil, err
	}

	files := []storage.FileInfo{}

	err = filepath.Walk(baseDir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			if path == filepath.Join(s.basePath, stagingDir) {
				return filepath.SkipDir
			}
			return nil
		}
		relPath, err := filepath.Rel(s.basePath, path)
		if err != nil {
			return err
		}
		key := filepath.ToSlash(relPath)
		if strings.HasPrefix(key, want) {
			ct := mime.TypeByExtension(filepath.Ext(path))
			if ct == "" {
				ct = "application/octet-stream"
			}
			files = append(files, storage.FileInfo{
				Path:         key,
				Size:         info.Size(),
				LastModified: info.ModTime(),
				ContentType:  ct,
			})
		}
		return nil
	})
	if err != nil {
		if os.IsNotExist(err) {
			return []storage.FileInfo{}, nil
		}
		return nil, fmt.Errorf("storage: list files: %w", err)
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})

	return files, nil
}

// compile-time check
var (
	_ storage.Storage        = (*Storage)(nil)
	_ storage.CreateProvider = (*Storage)(nil)
)
