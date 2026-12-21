package clipboard

import (
	"errors"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// cfUnicodeText and cfDIB are the clipboard formats for UTF-16 text and a
// bitmap; gmemMoveable is the allocation SetClipboardData requires.
const (
	cfUnicodeText = 13
	cfDIB         = 8
	gmemMoveable  = 0x0002
)

var (
	user32                         = syscall.NewLazyDLL("user32.dll")
	kernel32                       = syscall.NewLazyDLL("kernel32.dll")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc                = kernel32.NewProc("GlobalAlloc")
	procGlobalFree                 = kernel32.NewProc("GlobalFree")
	procGlobalLock                 = kernel32.NewProc("GlobalLock")
	procGlobalUnlock               = kernel32.NewProc("GlobalUnlock")
	procGlobalSize                 = kernel32.NewProc("GlobalSize")
	procRtlMoveMemory              = kernel32.NewProc("RtlMoveMemory")
)

// clipEntry is one format's data for setClipboard.
type clipEntry struct {
	format uintptr
	data   []byte
}

// copyText puts text on the clipboard through the Windows API. clip.exe
// would leave the byte-order mark it needs for Unicode in the text.
func copyText(text string) error {
	units := append(utf16.Encode([]rune(text)), 0)
	data := unsafe.Slice((*byte)(unsafe.Pointer(&units[0])), len(units)*2)
	return setClipboard(clipEntry{cfUnicodeText, data})
}

// pasteText reads the clipboard's text through the Windows API, which
// takes a millisecond where starting PowerShell took half a second.
func pasteText() (string, error) {
	data, err := clipboardData(cfUnicodeText)
	if err != nil || len(data) < 2 {
		return "", err
	}
	units := unsafe.Slice((*uint16)(unsafe.Pointer(&data[0])), len(data)/2)
	for i, u := range units {
		if u == 0 {
			units = units[:i]
			break
		}
	}
	return string(utf16.Decode(units)), nil
}

// Helpers

// clipboardData copies the clipboard's data in format, or returns nil
// when the clipboard holds none.
func clipboardData(format uintptr) ([]byte, error) {
	// The clipboard belongs to the thread that opened it
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return nil, err
	}
	defer procCloseClipboard.Call()
	if ok, _, _ := procIsClipboardFormatAvailable.Call(format); ok == 0 {
		return nil, nil
	}
	handle, _, err := procGetClipboardData.Call(format)
	if handle == 0 {
		return nil, err
	}
	size, _, _ := procGlobalSize.Call(handle)
	ptr, _, err := procGlobalLock.Call(handle)
	if ptr == 0 {
		return nil, err
	}
	defer procGlobalUnlock.Call(handle)
	if size == 0 {
		return nil, nil
	}
	data := make([]byte, size)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&data[0])), ptr, size)
	return data, nil
}

// setClipboard replaces the clipboard's contents with entries, one per
// format, so apps that read different formats all find it.
func setClipboard(entries ...clipEntry) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	for _, e := range entries {
		if err := setClipboardData(e); err != nil {
			return err
		}
	}
	return nil
}

// setClipboardData hands one format's data to the open clipboard.
func setClipboardData(e clipEntry) error {
	size := uintptr(len(e.data))
	handle, _, err := procGlobalAlloc.Call(gmemMoveable, size)
	if handle == 0 {
		return err
	}
	ptr, _, err := procGlobalLock.Call(handle)
	if ptr == 0 {
		procGlobalFree.Call(handle)
		return err
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&e.data[0])), size)
	procGlobalUnlock.Call(handle)
	// On success the clipboard owns handle, so it is freed only on failure
	if ok, _, err := procSetClipboardData.Call(e.format, handle); ok == 0 {
		procGlobalFree.Call(handle)
		return err
	}
	return nil
}

// registeredFormat returns the id of a named clipboard format such as
// "PNG", or 0 when Windows can't register it.
func registeredFormat(name string) uintptr {
	utf, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	id, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(utf)))
	return id
}

// openClipboard retries briefly, since another app may hold the clipboard
// for a moment.
func openClipboard() error {
	for range 10 {
		if ok, _, _ := procOpenClipboard.Call(0); ok != 0 {
			return nil
		}
		time.Sleep(20 * time.Millisecond)
	}
	return errors.New("clipboard: another app is holding the clipboard")
}
