// Package media cleans pictures before they are stored: a picture is decoded and written out again, so everything that is not the
// picture goes: camera metadata (location, device, time), comments, trailing data and payloads hidden in unused parts of the file.
package media

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"

	"golang.org/x/image/webp"
)

// MaxPixels caps the decoded size of a picture (about 40 megapixels, a large phone photo), so a small file that expands to gigabytes
// of pixels (a decompression bomb) is refused before it is decoded.
const MaxPixels = 40_000_000

// ErrNotPicture is returned for bytes that are not a picture of the claimed type, or are too large once decoded.
var ErrNotPicture = errors.New("the file is not a valid picture, or it is too large")

// Result is a cleaned picture.
type Result struct {
	Data        []byte
	Ext         string // the extension of what was written (a WebP is written as PNG)
	ContentType string
}

// Clean decodes the picture in src (ext is its claimed extension: .jpg, .jpeg, .png, .gif or .webp, lower case) and writes it again.
// JPEG keeps its orientation (it is applied to the pixels, because the tag that carried it is dropped), GIF keeps its frames and
// timing, PNG and JPEG are re-encoded, and WebP is written as PNG (the standard library cannot write WebP).
func Clean(ext string, src io.Reader) (*Result, error) {
	raw, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}
	var cfg image.Config
	switch ext {
	case ".jpg", ".jpeg":
		cfg, err = jpeg.DecodeConfig(bytes.NewReader(raw))
	case ".png":
		cfg, err = png.DecodeConfig(bytes.NewReader(raw))
	case ".gif":
		cfg, err = gif.DecodeConfig(bytes.NewReader(raw))
	case ".webp":
		cfg, err = webp.DecodeConfig(bytes.NewReader(raw))
	default:
		return nil, fmt.Errorf("%w: unsupported type %q", ErrNotPicture, ext)
	}
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, ErrNotPicture
	}

	var out bytes.Buffer
	switch ext {
	case ".jpg", ".jpeg":
		img, err := jpeg.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, ErrNotPicture
		}
		img = orient(img, jpegOrientation(raw))
		if err := jpeg.Encode(&out, img, &jpeg.Options{Quality: 88}); err != nil {
			return nil, err
		}
		return &Result{out.Bytes(), ".jpg", "image/jpeg"}, nil
	case ".png":
		img, err := png.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, ErrNotPicture
		}
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return &Result{out.Bytes(), ".png", "image/png"}, nil
	case ".webp":
		img, err := webp.Decode(bytes.NewReader(raw))
		if err != nil {
			return nil, ErrNotPicture
		}
		if err := png.Encode(&out, img); err != nil {
			return nil, err
		}
		return &Result{out.Bytes(), ".png", "image/png"}, nil
	default: // .gif
		g, err := gif.DecodeAll(bytes.NewReader(raw))
		if err != nil || len(g.Image) > 500 {
			return nil, ErrNotPicture
		}
		g.Config = image.Config{}
		if err := gif.EncodeAll(&out, g); err != nil {
			return nil, err
		}
		return &Result{out.Bytes(), ".gif", "image/gif"}, nil
	}
}

// jpegOrientation reads the EXIF orientation (1 to 8) from a JPEG, or 1 when there is none.
func jpegOrientation(b []byte) int {
	if len(b) < 4 || b[0] != 0xFF || b[1] != 0xD8 {
		return 1
	}
	for i := 2; i+4 <= len(b); {
		if b[i] != 0xFF {
			return 1
		}
		marker := b[i+1]
		if marker == 0xDA || marker == 0xD9 { // start of scan: no more headers
			return 1
		}
		n := int(binary.BigEndian.Uint16(b[i+2 : i+4]))
		if n < 2 || i+2+n > len(b) {
			return 1
		}
		if marker == 0xE1 && n >= 16 && string(b[i+4:i+10]) == "Exif\x00\x00" {
			return exifOrientation(b[i+10 : i+2+n])
		}
		i += 2 + n
	}
	return 1
}

func exifOrientation(t []byte) int {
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
	off := int(bo.Uint32(t[4:8]))
	if off < 8 || off+2 > len(t) {
		return 1
	}
	count := int(bo.Uint16(t[off : off+2]))
	for e := 0; e < count; e++ {
		p := off + 2 + e*12
		if p+12 > len(t) {
			return 1
		}
		if bo.Uint16(t[p:p+2]) == 0x0112 {
			if v := int(bo.Uint16(t[p+8 : p+10])); v >= 1 && v <= 8 {
				return v
			}
			return 1
		}
	}
	return 1
}

// orient turns the pixels the way the EXIF orientation says they should be shown.
func orient(src image.Image, o int) image.Image {
	if o <= 1 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	swap := o >= 5
	dw, dh := w, h
	if swap {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var nx, ny int
			switch o {
			case 2:
				nx, ny = w-1-x, y
			case 3:
				nx, ny = w-1-x, h-1-y
			case 4:
				nx, ny = x, h-1-y
			case 5:
				nx, ny = y, x
			case 6:
				nx, ny = h-1-y, x
			case 7:
				nx, ny = h-1-y, w-1-x
			case 8:
				nx, ny = y, w-1-x
			}
			dst.Set(nx, ny, src.At(b.Min.X+x, b.Min.Y+y))
		}
	}
	return dst
}
