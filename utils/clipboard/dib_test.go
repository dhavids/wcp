package clipboard

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

func TestDIBRoundTrip(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	img.SetNRGBA(0, 0, color.NRGBA{255, 0, 0, 255})
	img.SetNRGBA(2, 1, color.NRGBA{0, 0, 255, 128})
	got, err := decodeDIB(encodeDIB(img))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []image.Point{{0, 0}, {2, 1}, {1, 1}} {
		if got.At(p.X, p.Y) != img.At(p.X, p.Y) {
			t.Errorf("pixel %v = %v, want %v", p, got.At(p.X, p.Y), img.At(p.X, p.Y))
		}
	}
}

func TestDIB24BitBottomUp(t *testing.T) {
	// 2x2, 24-bit: each row is 6 bytes padded to 8, bottom row first
	data := make([]byte, dibHeaderSize+16)
	le := binary.LittleEndian
	le.PutUint32(data, dibHeaderSize)
	le.PutUint32(data[4:], 2)
	le.PutUint32(data[8:], 2)
	le.PutUint16(data[14:], 24)
	copy(data[dibHeaderSize:], []byte{0, 255, 0})   // bottom left: green
	copy(data[dibHeaderSize+8:], []byte{255, 0, 0}) // top left: blue
	img, err := decodeDIB(data)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.At(0, 0); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Errorf("top left = %v, want blue", c)
	}
	if c := img.At(0, 1); c != (color.NRGBA{0, 255, 0, 255}) {
		t.Errorf("bottom left = %v, want green", c)
	}
}

func TestDIBZeroAlphaIsOpaque(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	data := encodeDIB(img)
	copy(data[dibHeaderSize:], []byte{10, 20, 30, 0})
	got, err := decodeDIB(data)
	if err != nil {
		t.Fatal(err)
	}
	if c := got.At(0, 0); c != (color.NRGBA{30, 20, 10, 255}) {
		t.Errorf("pixel = %v, want opaque {30 20 10 255}", c)
	}
}
