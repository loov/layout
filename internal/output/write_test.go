package output

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "in")
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"write error", "close error", "success"} {
		err := Write(path, func(w io.Writer) error {
			if _, err := io.WriteString(w, "replacement"); err != nil {
				return err
			}
			switch mode {
			case "write error":
				return errors.New("interrupted")
			case "close error":
				return w.(*os.File).Close()
			}
			return nil
		})
		want := "original"
		if mode == "success" {
			want = "replacement"
		}
		data, readErr := os.ReadFile(path)
		if (err == nil) != (mode == "success") || readErr != nil || string(data) != want {
			t.Fatalf("%s: %v, got %q (%v)", mode, err, data, readErr)
		}
		entries, err := os.ReadDir(dir)
		if err != nil || len(entries) != 1 {
			t.Fatalf("left temporary files: %v, %v", entries, err)
		}
	}
}
