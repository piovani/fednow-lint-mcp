package messagefile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func file(t *testing.T, size int) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "m.xml")
	if err := os.WriteFile(path, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadAcceptsUpToTheLimit(t *testing.T) {
	data, err := Read(file(t, MaxBytes))
	if err != nil || len(data) != MaxBytes {
		t.Errorf("len=%d err=%v", len(data), err)
	}
}

func TestReadRejects(t *testing.T) {
	cases := map[string]struct{ path, want string }{
		"empty path": {"", "path is required"},
		"missing":    {filepath.Join(t.TempDir(), "none"), "no such file"},
		"directory":  {t.TempDir(), "not a regular file"},
		"over limit": {file(t, MaxBytes+1), "larger than"},
		"huge path":  {strings.Repeat("a/", 1<<20), "path is too long"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Read(c.path)
			if err == nil || !strings.Contains(err.Error(), c.want) || len(err.Error()) > 8192 {
				t.Errorf("err = %.200v", err)
			}
		})
	}
}
