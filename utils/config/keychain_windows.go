package config

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// On Windows DPAPI seals secrets to this user's Windows login.

func keychainReady() error {
	_, err := keychainSeal([]byte("check"))
	return err
}

func keychainSeal(plain []byte) ([]byte, error) {
	return dpapi(plain, true)
}

func keychainOpen(sealed []byte) ([]byte, error) {
	return dpapi(sealed, false)
}

// Helpers

func dpapi(data []byte, seal bool) ([]byte, error) {
	if len(data) == 0 {
		data = []byte{0}
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	var err error
	if seal {
		err = windows.CryptProtectData(&in, nil, nil, 0, nil,
			windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&in, nil, nil, 0, nil,
			windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil
}
