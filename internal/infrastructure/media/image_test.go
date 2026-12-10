package media

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestProcessStripsAndDownscales(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for x := 0; x < 400; x++ {
		src.Set(x, 0, color.RGBA{255, 0, 0, 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	out, err := NewProcessor().Process(buf.Bytes(), 100, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.ContentType != "image/png" || out.Width != 100 || out.Height != 50 {
		t.Fatalf("got %s %dx%d", out.ContentType, out.Width, out.Height)
	}
	sq, err := NewProcessor().Process(buf.Bytes(), 64, true)
	if err != nil || sq.Width != 64 || sq.Height != 64 {
		t.Fatalf("square: %v %dx%d", err, sq.Width, sq.Height)
	}
}

func TestProcessAppliesOrientation(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 40, 20))
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, src, nil); err != nil {
		t.Fatal(err)
	}
	// Insert an APP1 Exif segment with orientation 6 (rotate 90°) after SOI.
	tiff := []byte{'M', 'M', 0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, 6, 0, 0, 0, 0, 0, 0}
	app1 := append([]byte("Exif\x00\x00"), tiff...)
	seg := append([]byte{0xFF, 0xE1, byte((len(app1) + 2) >> 8), byte(len(app1) + 2)}, app1...)
	data := append(append([]byte{0xFF, 0xD8}, seg...), buf.Bytes()[2:]...)
	if o := exifOrientation(data); o != 6 {
		t.Fatalf("orientation = %d", o)
	}
	out, err := NewProcessor().Process(data, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != 20 || out.Height != 40 {
		t.Fatalf("expected rotated 20x40, got %dx%d", out.Width, out.Height)
	}
	if bytes.Contains(out.Data, []byte("Exif")) {
		t.Fatal("EXIF not stripped")
	}
}

func TestProcessRejectsNonImages(t *testing.T) {
	if _, err := NewProcessor().Process([]byte("<svg onload=alert(1)>"), 100, false); err == nil {
		t.Fatal("svg/html accepted")
	}
}
