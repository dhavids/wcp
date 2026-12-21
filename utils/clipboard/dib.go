package clipboard

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math/bits"
)

// A DIB is the bitmap Windows keeps on the clipboard: a BITMAPINFOHEADER
// (or its longer V4/V5 forms), optional colour masks, then rows of pixels,
// bottom row first unless the height is negative.
const (
	dibHeaderSize = 40
	biRGB         = 0
	biBitfields   = 3
)

// errDIB means the clipboard bitmap is in a form wcp does not read.
var errDIB = errors.New("clipboard: unsupported bitmap")

// decodeDIB reads a 24- or 32-bit clipboard bitmap.
func decodeDIB(data []byte) (image.Image, error) {
	if len(data) < dibHeaderSize {
		return nil, errDIB
	}
	le := binary.LittleEndian
	headerSize := int(le.Uint32(data))
	width := int(int32(le.Uint32(data[4:])))
	height := int(int32(le.Uint32(data[8:])))
	bpp := int(le.Uint16(data[14:]))
	compression := le.Uint32(data[16:])
	if headerSize < dibHeaderSize || width <= 0 || height == 0 ||
		(bpp != 24 && bpp != 32) {
		return nil, fmt.Errorf("%w (%d-bit)", errDIB, bpp)
	}
	topDown := height < 0
	if topDown {
		height = -height
	}

	masks := [4]uint32{0xff0000, 0xff00, 0xff, 0xff000000}
	offset := headerSize
	switch {
	case compression == biBitfields && headerSize == dibHeaderSize:
		// The masks follow a short header; a longer one holds them itself
		if len(data) < offset+12 {
			return nil, errDIB
		}
		for i := range 3 {
			masks[i] = le.Uint32(data[offset+4*i:])
		}
		masks[3] = 0
		offset += 12
	case compression == biBitfields:
		for i := range 4 {
			masks[i] = le.Uint32(data[40+4*i:])
		}
	case compression != biRGB:
		return nil, fmt.Errorf("%w (compression %d)", errDIB, compression)
	}
	if masks[0] == 0 || masks[1] == 0 || masks[2] == 0 {
		masks = [4]uint32{0xff0000, 0xff00, 0xff, masks[3]}
	}

	stride := (width*bpp + 31) / 32 * 4
	if len(data) < offset+stride*height {
		return nil, errDIB
	}
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	opaque := true
	for y := range height {
		row := data[offset+stride*(height-1-y):]
		if topDown {
			row = data[offset+stride*y:]
		}
		for x := range width {
			var c color.NRGBA
			if bpp == 24 {
				p := row[3*x:]
				c = color.NRGBA{p[2], p[1], p[0], 0xff}
			} else {
				px := le.Uint32(row[4*x:])
				c = color.NRGBA{maskByte(px, masks[0]), maskByte(px, masks[1]),
					maskByte(px, masks[2]), maskByte(px, masks[3])}
				if c.A != 0 {
					opaque = false
				}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	// Most apps leave a 32-bit bitmap's alpha at zero, meaning opaque
	if bpp == 32 && opaque {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 0xff
		}
	}
	return img, nil
}

// encodeDIB writes img as a 32-bit, bottom-up clipboard bitmap.
func encodeDIB(img image.Image) []byte {
	b := img.Bounds()
	width, height := b.Dx(), b.Dy()
	data := make([]byte, dibHeaderSize+4*width*height)
	le := binary.LittleEndian
	le.PutUint32(data, dibHeaderSize)
	le.PutUint32(data[4:], uint32(width))
	le.PutUint32(data[8:], uint32(height))
	le.PutUint16(data[12:], 1)
	le.PutUint16(data[14:], 32)
	le.PutUint32(data[20:], uint32(4*width*height))
	for y := range height {
		row := data[dibHeaderSize+4*width*(height-1-y):]
		for x := range width {
			c := color.NRGBAModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.NRGBA)
			copy(row[4*x:], []byte{c.B, c.G, c.R, c.A})
		}
	}
	return data
}

// Helpers

// maskByte scales the bits of px under mask to 0–255; a zero mask (no
// alpha channel) gives 0.
func maskByte(px, mask uint32) uint8 {
	if mask == 0 {
		return 0
	}
	most := uint64(1)<<bits.OnesCount32(mask) - 1
	v := uint64((px & mask) >> bits.TrailingZeros32(mask))
	return uint8(v * 255 / most)
}
