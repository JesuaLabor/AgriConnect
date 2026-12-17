// Package cogtest builds small tiled GeoTIFFs in memory and serves them with HTTP range support, for tests of the
// reader and of everything that reads imagery. It is test support: nothing in the product imports it.
package cogtest

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// Spec describes a file: Levels directories, each half the size of the one before. Pixel gives the value at x, y of a level.
type Spec struct {
	Width, Height int
	Tile          int
	Bits          int // 8 or 16
	Predictor     bool
	Levels        int // at least 1
	Pixel         func(level, x, y int) uint16
}

type tag struct {
	id  uint16
	typ uint16 // 3 short, 4 long
	val uint32
}

// Build returns a classic little-endian TIFF in the layout the reader supports.
func Build(s Spec) []byte {
	if s.Levels < 1 {
		s.Levels = 1
	}
	type lvl struct {
		w, h       int
		tiles      [][]byte
		offsets    []uint32
		tw, th, nt int
	}
	levels := make([]lvl, s.Levels)
	for l := range levels {
		w, h := (s.Width+(1<<l)-1)>>l, (s.Height+(1<<l)-1)>>l
		across, down := (w+s.Tile-1)/s.Tile, (h+s.Tile-1)/s.Tile
		lv := lvl{w: w, h: h, tw: across, th: down, nt: across * down}
		for ty := 0; ty < down; ty++ {
			for tx := 0; tx < across; tx++ {
				vals := make([]uint16, s.Tile*s.Tile)
				for y := 0; y < s.Tile; y++ {
					for x := 0; x < s.Tile; x++ {
						gx, gy := tx*s.Tile+x, ty*s.Tile+y
						if gx < w && gy < h && s.Pixel != nil {
							vals[y*s.Tile+x] = s.Pixel(l, gx, gy)
						}
					}
				}
				if s.Predictor {
					for y := 0; y < s.Tile; y++ {
						row := vals[y*s.Tile : (y+1)*s.Tile]
						for x := len(row) - 1; x > 0; x-- {
							row[x] -= row[x-1]
						}
					}
				}
				var raw []byte
				for _, v := range vals {
					if s.Bits == 8 {
						raw = append(raw, byte(v&0xff))
					} else {
						raw = binary.LittleEndian.AppendUint16(raw, v)
					}
				}
				var z bytes.Buffer
				zw := zlib.NewWriter(&z)
				if _, err := zw.Write(raw); err != nil {
					panic(err)
				}
				if err := zw.Close(); err != nil {
					panic(err)
				}
				lv.tiles = append(lv.tiles, z.Bytes())
			}
		}
		levels[l] = lv
	}
	const entries = 12
	ifdSize := 2 + entries*12 + 4
	arrays := 8 + s.Levels*ifdSize
	for _, lv := range levels {
		if lv.nt > 1 {
			arrays += 8 * lv.nt
		}
	}
	data := arrays
	arrOff := 8 + s.Levels*ifdSize
	for l := range levels {
		for _, t := range levels[l].tiles {
			levels[l].offsets = append(levels[l].offsets, u32(data))
			data += len(t)
		}
	}
	out := make([]byte, 0, data)
	out = append(out, 'I', 'I', 42, 0)
	out = binary.LittleEndian.AppendUint32(out, 8)
	arr := make([]byte, 0)
	for l, lv := range levels {
		var offVal, cntVal uint32
		if lv.nt == 1 {
			offVal, cntVal = lv.offsets[0], u32(len(lv.tiles[0]))
		} else {
			offVal = u32(arrOff + len(arr))
			for _, o := range lv.offsets {
				arr = binary.LittleEndian.AppendUint32(arr, o)
			}
			cntVal = u32(arrOff + len(arr))
			for _, t := range lv.tiles {
				arr = binary.LittleEndian.AppendUint32(arr, u32(len(t)))
			}
		}
		pred := uint32(1)
		if s.Predictor {
			pred = 2
		}
		tags := []tag{
			{256, 4, u32(lv.w)}, {257, 4, u32(lv.h)}, {258, 3, u32(s.Bits)}, {259, 3, 8}, {277, 3, 1}, {284, 3, 1},
			{317, 3, pred}, {322, 3, u32(s.Tile)}, {323, 3, u32(s.Tile)}, {324, 4, offVal}, {325, 4, cntVal}, {339, 3, 1},
		}
		out = binary.LittleEndian.AppendUint16(out, u16(len(tags)))
		for _, t := range tags {
			out = binary.LittleEndian.AppendUint16(out, t.id)
			out = binary.LittleEndian.AppendUint16(out, t.typ)
			count := uint32(1)
			if t.id == 324 || t.id == 325 {
				count = u32(lv.nt)
			}
			out = binary.LittleEndian.AppendUint32(out, count)
			out = binary.LittleEndian.AppendUint32(out, t.val)
		}
		next := uint32(0)
		if l+1 < len(levels) {
			next = u32(8 + (l+1)*ifdSize)
		}
		out = binary.LittleEndian.AppendUint32(out, next)
	}
	out = append(out, arr...)
	for _, lv := range levels {
		for _, t := range lv.tiles {
			out = append(out, t...)
		}
	}
	return out
}

// Files serves named files (by URL path) with Range support, counting the bytes it sends.
type Files struct {
	Data  map[string][]byte
	Bytes int64
	Hits  int
}

func (f *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, ok := f.Data[strings.TrimPrefix(r.URL.Path, "/")]
	if !ok {
		http.NotFound(w, r)
		return
	}
	f.Hits++
	cw := &countWriter{ResponseWriter: w, n: &f.Bytes}
	http.ServeContent(cw, r, "", time.Time{}, bytes.NewReader(b))
}

type countWriter struct {
	http.ResponseWriter
	n *int64
}

func (c *countWriter) Write(p []byte) (int, error) {
	*c.n += int64(len(p))
	return c.ResponseWriter.Write(p)
}

// Client returns an HTTP client that serves one file from memory, honouring Range, with no network.
func Client(data []byte) *http.Client {
	return &http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
		rec := &recorder{header: http.Header{}}
		http.ServeContent(rec, r, "", time.Time{}, bytes.NewReader(data))
		return &http.Response{StatusCode: rec.code(), Header: rec.header, Body: io.NopCloser(bytes.NewReader(rec.body.Bytes())), Request: r}, nil
	})}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type recorder struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func (r *recorder) Header() http.Header         { return r.header }
func (r *recorder) Write(p []byte) (int, error) { return r.body.Write(p) }
func (r *recorder) WriteHeader(c int)           { r.status = c }
func (r *recorder) code() int {
	if r.status == 0 {
		return 200
	}
	return r.status
}

// ServeBytes answers one request for data with Range support.
func ServeBytes(w http.ResponseWriter, r *http.Request, data []byte) {
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}

// u32 and u16 narrow a size the builder computed; a test file this large would be a mistake, so they panic rather than wrap.
func u32(n int) uint32 {
	if n < 0 || n > math.MaxUint32 {
		panic("cogtest: value does not fit 32 bits")
	}
	return uint32(n) // #nosec G115 -- checked above
}

func u16(n int) uint16 {
	if n < 0 || n > math.MaxUint16 {
		panic("cogtest: value does not fit 16 bits")
	}
	return uint16(n) // #nosec G115 -- checked above
}
