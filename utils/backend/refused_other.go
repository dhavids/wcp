//go:build !windows

package backend

import (
	"errors"
	"syscall"
)

// connRefused reports whether a dial error means nothing listens there.
func connRefused(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED)
}
