// Package fsmove moves files within and across filesystems.
package fsmove

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
)

// File moves source to target. It uses rename when possible and falls back to
// copying when the two paths live on different filesystems. It never
// overwrites an existing target.
func File(source, target string) error {
	// Refuse to clobber. The caller resolves name clashes; reaching this error
	// means our view of the filesystem was stale, so it is safe to abort.
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("%s: %w", target, fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	err := os.Rename(source, target)
	if err == nil {
		return nil
	}
	if !isCrossDevice(err) {
		return err
	}
	return copyThenRemove(source, target)
}

func copyThenRemove(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	info, err := in.Stat()
	if err != nil {
		return err
	}

	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm())
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(target)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(target)
		return err
	}
	if err := os.Remove(source); err != nil {
		return errors.Join(errors.New("copied file but could not remove source"), err)
	}
	return nil
}
