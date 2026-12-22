package clipboard

import (
	"bytes"
	"image/png"
)

// pngSignature starts every PNG file.
const pngSignature = "\x89PNG\r\n\x1a\n"

// pasteImageWindows reads the clipboard's image through the Windows API:
// the PNG that browsers and Office put there when there is one, which
// keeps transparency, otherwise the bitmap every app provides.
func pasteImageWindows() ([]byte, error) {
	if format := registeredFormat("PNG"); format != 0 {
		data, err := clipboardData(format)
		if err == nil && bytes.HasPrefix(data, []byte(pngSignature)) {
			return data, nil
		}
	}
	data, err := clipboardData(cfDIB)
	if err != nil || data == nil {
		return nil, err
	}
	img, err := decodeDIB(data)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// copyImageWindows puts png on the clipboard both as PNG and as a bitmap,
// since some apps paste only one of them.
func copyImageWindows(data []byte) error {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	entries := []clipEntry{{cfDIB, encodeDIB(img)}}
	if format := registeredFormat("PNG"); format != 0 {
		entries = append(entries, clipEntry{format, data})
	}
	return setClipboard(entries...)
}
