package local

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type failingReader struct{ data io.Reader }

func (r failingReader) Read(p []byte) (int, error) {
	n, err := r.data.Read(p)
	if errors.Is(err, io.EOF) {
		return n, errors.New("connection reset")
	}
	return n, err
}

func TestUploadFailureKeepsThePreviousObject(t *testing.T) {
	s, err := NewStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := s.Upload(ctx, "report.txt", strings.NewReader("complete")); err != nil {
		t.Fatal(err)
	}

	if err := s.Upload(ctx, "report.txt", failingReader{strings.NewReader("part")}); err == nil {
		t.Fatal("upload of a broken reader succeeded")
	}
	content, err := os.ReadFile(filepath.Join(s.basePath, "report.txt"))
	if err != nil || string(content) != "complete" {
		t.Fatalf("content = %q, %v, want the previous object intact", content, err)
	}
	leftovers, err := os.ReadDir(filepath.Join(s.basePath, stagingDir))
	if err != nil || len(leftovers) != 0 {
		t.Fatalf("staging = %v, %v, want no leftovers", leftovers, err)
	}
}

func TestListMatchesKeyPrefixes(t *testing.T) {
	s, err := NewStorage(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	for _, key := range []string{"logs/app-1.txt", "logs/app-2/x.txt", "logs/other.txt", "logs-old/a.txt", "apple.txt"} {
		if err := s.Upload(ctx, key, strings.NewReader("x")); err != nil {
			t.Fatal(err)
		}
	}
	for prefix, want := range map[string][]string{
		"logs/app-": {"logs/app-1.txt", "logs/app-2/x.txt"},
		"logs/":     {"logs/app-1.txt", "logs/app-2/x.txt", "logs/other.txt"},
		"logs":      {"logs-old/a.txt", "logs/app-1.txt", "logs/app-2/x.txt", "logs/other.txt"},
		"missing/x": {},
	} {
		files, err := s.List(ctx, prefix)
		if err != nil {
			t.Fatalf("List(%q): %v", prefix, err)
		}
		got := make([]string, 0, len(files))
		for _, f := range files {
			got = append(got, f.Path)
		}
		if !slices.Equal(got, want) {
			t.Errorf("List(%q) = %v, want %v", prefix, got, want)
		}
	}
}
