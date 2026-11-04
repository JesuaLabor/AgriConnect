package storage

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalStorageOnlyWritesPlainFileNamesAndNeverOverwrites(t *testing.T) {
	dir := t.TempDir()
	s := NewLocalStorage(filepath.Join(dir, "uploads"))
	for _, bad := range []string{"", ".", "..", "../x.png", "a/b.png", `a\b.png`, "/etc/passwd", "x\x00.png"} {
		if _, err := s.Upload(context.Background(), bad, "image/png", bytes.NewReader([]byte("x"))); err == nil {
			t.Errorf("%q was accepted", bad)
		}
		if err := s.Delete(context.Background(), bad); err == nil {
			t.Errorf("delete of %q was accepted", bad)
		}
	}
	if _, err := s.Upload(context.Background(), "ok.png", "image/png", bytes.NewReader([]byte("one"))); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upload(context.Background(), "ok.png", "image/png", bytes.NewReader([]byte("two"))); err == nil {
		t.Error("an existing file was overwritten")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "uploads", "ok.png")); string(b) != "one" {
		t.Errorf("content %q", b)
	}
	if err := s.Delete(context.Background(), "ok.png"); err != nil {
		t.Error(err)
	}
}
