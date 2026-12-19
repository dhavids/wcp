package backend

import (
	"errors"

	"golang.org/x/sys/windows"
)

// connRefused reports whether a dial error means nothing listens there.
func connRefused(err error) bool {
	return errors.Is(err, windows.WSAECONNREFUSED)
}
