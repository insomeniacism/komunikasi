package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	_ "image/gif" // register decoder
	"image/jpeg"
	"image/png"
	"net/http"

	"github.com/insomeniacism/komunikasi/internal/application/services"
)

const maxPixels = 50_000_000 // refuse decompression bombs

var ErrUnsupported = errors.New("unsupported image type (use JPEG, PNG, GIF or WebP)")

type Processor struct{}

func NewProcessor() *Processor { return &Processor{} }

// Process validates an upload and re-encodes JPEG/PNG to drop metadata (EXIF, GPS),
// applying EXIF orientation and limiting the longest side to maxSide pixels.
// When square is true the image is center-cropped (used for avatars).
func (p *Processor) Process(data []byte, maxSide int, square bool) (*services.ProcessedImage, error) {
	ct := http.DetectContentType(data)
	switch ct {
	case "image/jpeg", "image/png":
	case "image/gif":
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width*cfg.Height > maxPixels {
			return nil, ErrUnsupported
		}
		return &services.ProcessedImage{Data: data, ContentType: ct, Ext: "gif", Width: cfg.Width, Height: cfg.Height}, nil
	case "image/webp":
		w, h := webpSize(data)
		return &services.ProcessedImage{Data: data, ContentType: ct, Ext: "webp", Width: w, Height: h}, nil
	default:
		return nil, ErrUnsupported
	}

	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width*cfg.Height > maxPixels {
		return nil, ErrUnsupported
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrUnsupported
	}
	img := toRGBA(src)
	if ct == "image/jpeg" {
		img = orient(img, exifOrientation(data))
	}
	if square {
		img = cropSquare(img)
	}
	img = downscale(img, maxSide)

	var buf bytes.Buffer
	out := &services.ProcessedImage{Width: img.Bounds().Dx(), Height: img.Bounds().Dy()}
	if ct == "image/png" {
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err = enc.Encode(&buf, img)
		out.ContentType, out.Ext = "image/png", "png"
	} else {
		err = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85})
		out.ContentType, out.Ext = "image/jpeg", "jpg"
	}
	if err != nil {
		return nil, err
	}
	out.Data = buf.Bytes()
	return out, nil
}

func toRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Bounds().Min == (image.Point{}) {
		return rgba
	}
	b := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), src, b.Min, draw.Src)
	return dst
}

func cropSquare(img *image.RGBA) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	side := min(w, h)
	x0, y0 := (w-side)/2, (h-side)/2
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.Draw(dst, dst.Bounds(), img, image.Pt(x0, y0), draw.Src)
	return dst
}

// downscale shrinks img so its longest side is at most maxSide, averaging source pixels.
func downscale(img *image.RGBA, maxSide int) *image.RGBA {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	if maxSide <= 0 || (w <= maxSide && h <= maxSide) {
		return img
	}
	nw, nh := maxSide, h*maxSide/w
	if h > w {
		nw, nh = w*maxSide/h, maxSide
	}
	nw, nh = max(nw, 1), max(nh, 1)
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy0, sy1 := y*h/nh, max((y+1)*h/nh, y*h/nh+1)
		for x := 0; x < nw; x++ {
			sx0, sx1 := x*w/nw, max((x+1)*w/nw, x*w/nw+1)
			var r, g, b, a, n uint32
			for sy := sy0; sy < sy1; sy++ {
				row := img.Pix[sy*img.Stride:]
				for sx := sx0; sx < sx1; sx++ {
					px := row[sx*4 : sx*4+4]
					r += uint32(px[0])
					g += uint32(px[1])
					b += uint32(px[2])
					a += uint32(px[3])
					n++
				}
			}
			o := dst.Pix[y*dst.Stride+x*4:]
			o[0], o[1], o[2], o[3] = uint8(r/n), uint8(g/n), uint8(b/n), uint8(a/n)
		}
	}
	return dst
}

// orient applies an EXIF orientation (1-8) so pixels display upright without metadata.
func orient(img *image.RGBA, o int) *image.RGBA {
	if o < 2 || o > 8 {
		return img
	}
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	dw, dh := w, h
	if o >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var dx, dy int
			switch o {
			case 2:
				dx, dy = w-1-x, y
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dx, dy = x, h-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			copy(dst.Pix[dy*dst.Stride+dx*4:dy*dst.Stride+dx*4+4], img.Pix[y*img.Stride+x*4:y*img.Stride+x*4+4])
		}
	}
	return dst
}

// exifOrientation reads tag 0x0112 from a JPEG's APP1 Exif segment (1 when absent).
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		size := int(binary.BigEndian.Uint16(data[i+2:]))
		if marker == 0xDA || size < 2 || i+2+size > len(data) {
			return 1
		}
		seg := data[i+4 : i+2+size]
		if marker == 0xE1 && len(seg) > 14 && string(seg[:6]) == "Exif\x00\x00" {
			return tiffOrientation(seg[6:])
		}
		i += 2 + size
	}
	return 1
}

func tiffOrientation(t []byte) int {
	if len(t) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	off := int(bo.Uint32(t[4:]))
	if off+2 > len(t) {
		return 1
	}
	n := int(bo.Uint16(t[off:]))
	for k := 0; k < n; k++ {
		e := off + 2 + k*12
		if e+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[e:]) == 0x0112 {
			v := int(bo.Uint16(t[e+8:]))
			if v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// webpSize reads canvas dimensions from VP8X/VP8/VP8L headers (0 when unknown).
func webpSize(d []byte) (int, int) {
	if len(d) < 30 || string(d[:4]) != "RIFF" || string(d[8:12]) != "WEBP" {
		return 0, 0
	}
	switch string(d[12:16]) {
	case "VP8X":
		w := 1 + int(d[24]) | int(d[25])<<8 | int(d[26])<<16
		h := 1 + int(d[27]) | int(d[28])<<8 | int(d[29])<<16
		return w, h
	case "VP8 ":
		return int(binary.LittleEndian.Uint16(d[26:]) & 0x3fff), int(binary.LittleEndian.Uint16(d[28:]) & 0x3fff)
	case "VP8L":
		b := binary.LittleEndian.Uint32(d[21:])
		return int(b&0x3fff) + 1, int((b>>14)&0x3fff) + 1
	}
	return 0, 0
}
