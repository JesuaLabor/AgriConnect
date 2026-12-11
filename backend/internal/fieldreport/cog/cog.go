// Package cog reads a pixel window out of a remote Cloud Optimized GeoTIFF with
// HTTP range requests. It supports exactly what Sentinel-2 L2A files use: classic
// TIFF, tiled, 8 or 16-bit unsigned, one band, Deflate with or without the horizontal
// predictor. Anything else is refused, and every size read from the file is
// bounded, because the bytes come from outside.
package cog

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
)

const (
	headBytes     = 16 << 10
	maxTile       = 2048
	maxTiles      = 1 << 20
	maxWindowPix  = 1 << 24
	maxTileBytes  = 16 << 20
	maxBodyAnswer = 32 << 20
)

var ErrUnsupported = errors.New("unsupported GeoTIFF")

type Image struct {
	url       string
	client    *http.Client
	Width     int
	Height    int
	tileW     int
	tileH     int
	compress  int
	predictor int
	bits      int
	// Scale is how many full-resolution pixels one pixel of this level spans.
	Scale     float64
	offsets   []uint32
	counts    []uint32
	BytesRead int64 // payload bytes fetched so far (diagnostic)
}

type reader struct {
	head []byte
	img  *Image
	ctx  context.Context
}

// Open reads the header and one directory of the file: level 0 is the full
// resolution, level 1 the first overview (half the resolution), and so on.
func Open(ctx context.Context, client *http.Client, url string, level int) (*Image, error) {
	if level < 0 || level > 4 {
		return nil, fmt.Errorf("%w: level %d", ErrUnsupported, level)
	}
	img := &Image{url: url, client: client}
	head, err := img.rangeGet(ctx, 0, headBytes)
	if err != nil {
		return nil, err
	}
	if len(head) < 8 || head[0] != 'I' || head[1] != 'I' || binary.LittleEndian.Uint16(head[2:]) != 42 {
		return nil, fmt.Errorf("%w: not a little-endian classic TIFF", ErrUnsupported)
	}
	rd := &reader{head: head, img: img, ctx: ctx}
	off := int64(binary.LittleEndian.Uint32(head[4:]))
	baseWidth := 0
	for l := 0; l <= level; l++ {
		cur := &Image{url: url, client: client}
		next, err := rd.parseIFD(cur, off)
		if err != nil {
			return nil, err
		}
		if l == 0 {
			baseWidth = cur.Width
		}
		if l == level {
			cur.BytesRead = int64(len(head))
			cur.Scale = float64(baseWidth) / float64(cur.Width)
			return cur, nil
		}
		if next == 0 {
			return nil, fmt.Errorf("%w: the file has no level %d", ErrUnsupported, level)
		}
		off = next
	}
	return nil, errors.New("unreachable")
}

// parseIFD fills img from the directory at off and returns the next directory's offset.
func (rd *reader) parseIFD(img *Image, ifd int64) (int64, error) {
	le := binary.LittleEndian
	n, err := rd.at(ifd, 2)
	if err != nil {
		return 0, err
	}
	count := int(le.Uint16(n))
	if count < 1 || count > 200 {
		return 0, fmt.Errorf("%w: %d directory entries", ErrUnsupported, count)
	}
	ents, err := rd.at(ifd+2, count*12+4)
	if err != nil {
		return 0, err
	}
	next := int64(le.Uint32(ents[count*12:]))
	var bits, spp, fmtv, planar = 16, 1, 1, 1
	img.compress, img.predictor = 1, 1
	for i := 0; i < count; i++ {
		e := ents[i*12 : i*12+12]
		tag, typ, cnt := le.Uint16(e), le.Uint16(e[2:]), int(le.Uint32(e[4:]))
		val := e[8:12]
		short := func() (int, error) {
			if typ == 3 && cnt == 1 {
				return int(le.Uint16(val)), nil
			}
			if typ == 4 && cnt == 1 {
				return int(le.Uint32(val)), nil
			}
			return 0, fmt.Errorf("%w: tag %d has an unexpected shape", ErrUnsupported, tag)
		}
		var err error
		switch tag {
		case 256:
			img.Width, err = short()
		case 257:
			img.Height, err = short()
		case 258:
			bits, err = short()
		case 259:
			img.compress, err = short()
		case 277:
			spp, err = short()
		case 284:
			planar, err = short()
		case 317:
			img.predictor, err = short()
		case 322:
			img.tileW, err = short()
		case 323:
			img.tileH, err = short()
		case 339:
			fmtv, err = short()
		case 324, 325:
			if typ != 4 || cnt < 1 || cnt > maxTiles {
				return 0, fmt.Errorf("%w: tile table", ErrUnsupported)
			}
			var raw []byte
			if cnt == 1 {
				raw = val
			} else {
				raw, err = rd.at(int64(le.Uint32(val)), cnt*4)
				if err != nil {
					return 0, err
				}
			}
			arr := make([]uint32, cnt)
			for j := range arr {
				arr[j] = le.Uint32(raw[j*4:])
			}
			if tag == 324 {
				img.offsets = arr
			} else {
				img.counts = arr
			}
		}
		if err != nil {
			return 0, err
		}
	}
	switch {
	case (bits != 16 && bits != 8) || spp != 1 || fmtv != 1 || planar != 1:
		return 0, fmt.Errorf("%w: need one 8 or 16-bit unsigned band (bits %d, samples %d, format %d, planar %d)", ErrUnsupported, bits, spp, fmtv, planar)
	case img.compress != 8 && img.compress != 32946:
		return 0, fmt.Errorf("%w: compression %d", ErrUnsupported, img.compress)
	case img.predictor != 1 && img.predictor != 2:
		return 0, fmt.Errorf("%w: predictor %d", ErrUnsupported, img.predictor)
	case img.tileW < 16 || img.tileH < 16 || img.tileW > maxTile || img.tileH > maxTile:
		return 0, fmt.Errorf("%w: tile size %dx%d", ErrUnsupported, img.tileW, img.tileH)
	case img.Width < 1 || img.Height < 1 || img.Width > 1<<17 || img.Height > 1<<17:
		return 0, fmt.Errorf("%w: image size", ErrUnsupported)
	}
	across := (img.Width + img.tileW - 1) / img.tileW
	down := (img.Height + img.tileH - 1) / img.tileH
	if len(img.offsets) != across*down || len(img.counts) != across*down {
		return 0, fmt.Errorf("%w: tile table does not match the image", ErrUnsupported)
	}
	img.bits = bits
	return next, nil
}

// at returns n bytes at an offset, from the head when they are inside it.
func (r *reader) at(off int64, n int) ([]byte, error) {
	if off < 0 || n < 0 || n > 1<<20 {
		return nil, fmt.Errorf("%w: bad offset", ErrUnsupported)
	}
	if off+int64(n) <= int64(len(r.head)) {
		return r.head[off : off+int64(n)], nil
	}
	b, err := r.img.rangeGet(r.ctx, off, n)
	if err != nil {
		return nil, err
	}
	if len(b) != n {
		return nil, fmt.Errorf("%w: the file ends before its directory does", ErrUnsupported)
	}
	return b, nil
}

func (im *Image) rangeGet(ctx context.Context, off int64, n int) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, im.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(n)-1))
	resp, err := im.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent && !(resp.StatusCode == http.StatusOK && off == 0) {
		return nil, fmt.Errorf("imagery host answered %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, int64(n)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > n {
		b = b[:n] // a server that ignored Range
	}
	return b, nil
}

// Window reads pixels [x0,x1) x [y0,y1), clipped to the image, as a row-major slice.
func (im *Image) Window(ctx context.Context, x0, y0, x1, y1 int) (px []uint16, w, h int, err error) {
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, im.Width), min(y1, im.Height)
	w, h = x1-x0, y1-y0
	if w <= 0 || h <= 0 || w*h > maxWindowPix {
		return nil, 0, 0, fmt.Errorf("window %dx%d is empty or too large", w, h)
	}
	px = make([]uint16, w*h)
	across := (im.Width + im.tileW - 1) / im.tileW
	for ty := y0 / im.tileH; ty <= (y1-1)/im.tileH; ty++ {
		for tx := x0 / im.tileW; tx <= (x1-1)/im.tileW; tx++ {
			tile, err := im.tile(ctx, ty*across+tx)
			if err != nil {
				return nil, 0, 0, err
			}
			ox, oy := tx*im.tileW, ty*im.tileH
			for y := max(y0, oy); y < min(y1, oy+im.tileH); y++ {
				for x := max(x0, ox); x < min(x1, ox+im.tileW); x++ {
					px[(y-y0)*w+(x-x0)] = tile[(y-oy)*im.tileW+(x-ox)]
				}
			}
		}
	}
	return px, w, h, nil
}

func (im *Image) tile(ctx context.Context, i int) ([]uint16, error) {
	n := int(im.counts[i])
	if n <= 0 || n > maxTileBytes {
		return nil, fmt.Errorf("%w: tile %d size", ErrUnsupported, i)
	}
	raw, err := im.rangeGet(ctx, int64(im.offsets[i]), n)
	if err != nil {
		return nil, err
	}
	im.BytesRead += int64(len(raw))
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	want := im.tileW * im.tileH * im.bits / 8
	buf, err := io.ReadAll(io.LimitReader(zr, int64(want)+1))
	if err != nil {
		return nil, err
	}
	if len(buf) != want {
		return nil, fmt.Errorf("%w: tile %d inflated to %d bytes, want %d", ErrUnsupported, i, len(buf), want)
	}
	out := make([]uint16, im.tileW*im.tileH)
	for k := range out {
		if im.bits == 8 {
			out[k] = uint16(buf[k])
		} else {
			out[k] = binary.LittleEndian.Uint16(buf[k*2:])
		}
	}
	if im.predictor == 2 {
		for y := 0; y < im.tileH; y++ {
			row := out[y*im.tileW : (y+1)*im.tileW]
			for x := 1; x < len(row); x++ {
				row[x] += row[x-1]
				if im.bits == 8 {
					row[x] &= 0xff
				}
			}
		}
	}
	return out, nil
}
