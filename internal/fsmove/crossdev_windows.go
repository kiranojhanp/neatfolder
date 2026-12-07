//go:build windows

package fsmove

import (
	"errors"
	"syscall"
)

// errorNotSameDevice is Windows' ERROR_NOT_SAME_DEVICE (0x11), returned by
// MoveFile when source and target live on different volumes.
const errorNotSameDevice syscall.Errno = 17

func isCrossDevice(err error) bool {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno == errorNotSameDevice
	}
	return false
}
