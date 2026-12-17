// Package output writes command output to a file or standard output.
package output

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Write replaces a regular file only after write and Close succeed.
// An empty path selects standard output.
func Write(path string, write func(io.Writer) error) error {
	if path == "" {
		return write(os.Stdout)
	}
	info, err := os.Lstat(path)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
		info, err = os.Stat(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// Devices and pipes have to be written in place.
	stage := info == nil || info.Mode().IsRegular()
	name := path
	mode := os.FileMode(0666)
	flags := os.O_WRONLY
	if stage {
		name = filepath.Join(filepath.Dir(path), ".layout-"+rand.Text())
		flags |= os.O_CREATE | os.O_EXCL
		if info != nil {
			mode = info.Mode().Perm()
		}
	}
	f, err := os.OpenFile(name, flags, mode)
	if err != nil {
		return fmt.Errorf("failed to create %s: %w", path, err)
	}
	if stage {
		defer os.Remove(name)
	}
	if stage && info != nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = write(f)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if stage {
		return os.Rename(name, path)
	}
	return nil
}
