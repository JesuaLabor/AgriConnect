package cog

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"github.com/agriconnect/backend/internal/fieldreport/cog/cogtest"
)

func pixel(level, x, y int) uint16 { return uint16((level*7919 + x*31 + y*17) % 4000) }

func TestWindowsMatchWhatWasWritten(t *testing.T) {
	for _, bits := range []int{8, 16} {
		for _, pred := range []bool{false, true} {
			spec := cogtest.Spec{Width: 300, Height: 200, Tile: 64, Bits: bits, Predictor: pred, Levels: 3, Pixel: func(l, x, y int) uint16 {
				v := pixel(l, x, y)
				if bits == 8 {
					return v & 0xff
				}
				return v
			}}
			c := cogtest.Client(cogtest.Build(spec))
			for level, size := range [][2]int{{300, 200}, {150, 100}, {75, 50}} {
				img, err := Open(context.Background(), c, "http://x/f.tif", level)
				if err != nil {
					t.Fatalf("bits %d pred %v level %d: %v", bits, pred, level, err)
				}
				if img.Width != size[0] || img.Height != size[1] {
					t.Errorf("level %d is %dx%d, want %v", level, img.Width, img.Height, size)
				}
				// a window over four tile corners, and one clipped by the image edge
				for _, win := range [][4]int{{50, 40, 140, 90}, {size[0] - 10, size[1] - 5, size[0] + 20, size[1] + 20}} {
					px, w, h, err := img.Window(context.Background(), win[0], win[1], win[2], win[3])
					if err != nil {
						t.Fatal(err)
					}
					for y := 0; y < h; y++ {
						for x := 0; x < w; x++ {
							want := spec.Pixel(level, win[0]+x, win[1]+y)
							if px[y*w+x] != want {
								t.Fatalf("bits %d pred %v level %d (%d,%d): %d, want %d", bits, pred, level, win[0]+x, win[1]+y, px[y*w+x], want)
							}
						}
					}
				}
			}
		}
	}
}

func TestAScaleOfEachLevelIsReported(t *testing.T) {
	c := cogtest.Client(cogtest.Build(cogtest.Spec{Width: 256, Height: 256, Tile: 64, Bits: 16, Levels: 3, Pixel: pixel}))
	for level, want := range []float64{1, 2, 4} {
		img, err := Open(context.Background(), c, "http://x/f.tif", level)
		if err != nil || img.Scale != want {
			t.Errorf("level %d: scale %v err %v, want %v", level, img.Scale, err, want)
		}
	}
	if _, err := Open(context.Background(), c, "http://x/f.tif", 3); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a level the file does not have: %v", err)
	}
}

// Only the tiles a window touches are fetched: that is the whole point of a COG.
func TestOnlyTheTilesOfAWindowAreFetched(t *testing.T) {
	data := cogtest.Build(cogtest.Spec{Width: 1024, Height: 1024, Tile: 128, Bits: 16, Levels: 1, Pixel: pixel})
	var served int64
	c := cogtest.Client(data)
	rt := c.Transport
	c.Transport = countingTransport{rt, &served}
	img, err := Open(context.Background(), c, "http://x/f.tif", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := img.Window(context.Background(), 130, 130, 200, 200); err != nil {
		t.Fatal(err)
	}
	if served >= int64(len(data))/4 {
		t.Errorf("fetched %d of %d bytes for a window inside one tile", served, len(data))
	}
}

func TestRefusedWindows(t *testing.T) {
	c := cogtest.Client(cogtest.Build(cogtest.Spec{Width: 128, Height: 128, Tile: 64, Bits: 16, Levels: 1, Pixel: pixel}))
	img, err := Open(context.Background(), c, "http://x/f.tif", 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range [][4]int{{200, 200, 300, 300}, {10, 10, 10, 20}, {-50, -50, -1, -1}} {
		if _, _, _, err := img.Window(context.Background(), w[0], w[1], w[2], w[3]); err == nil {
			t.Errorf("window %v accepted", w)
		}
	}
}

func TestFilesTheReaderDoesNotSupportAreRefused(t *testing.T) {
	good := cogtest.Build(cogtest.Spec{Width: 64, Height: 64, Tile: 64, Bits: 16, Levels: 1, Pixel: pixel})
	mutate := func(f func(b []byte)) []byte { b := append([]byte(nil), good...); f(b); return b }
	for name, b := range map[string][]byte{
		"not a tiff":       []byte("this is not a tiff file at all"),
		"big-endian":       mutate(func(b []byte) { b[0], b[1] = 'M', 'M' }),
		"bigtiff":          mutate(func(b []byte) { b[2] = 43 }),
		"empty":            {},
		"truncated header": good[:6],
	} {
		if _, err := Open(context.Background(), cogtest.Client(b), "http://x/f.tif", 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// the tag values: find the entry for a tag and change it
	set := func(tagID uint16, val uint16) []byte {
		return mutate(func(b []byte) {
			for i := 0; i < 12; i++ {
				e := 10 + i*12
				if uint16(b[e])|uint16(b[e+1])<<8 == tagID {
					b[e+8], b[e+9] = byte(val), byte(val>>8)
					return
				}
			}
			t.Fatalf("tag %d not found", tagID)
		})
	}
	for name, b := range map[string][]byte{
		"lzw compression": set(259, 5),
		"32 bits":         set(258, 32),
		"three bands":     set(277, 3),
		"float samples":   set(339, 3),
		"odd predictor":   set(317, 3),
		"zero tile size":  set(322, 0),
		"planar bands":    set(284, 2),
		"huge tile":       set(322, 8000),
	} {
		if _, err := Open(context.Background(), cogtest.Client(b), "http://x/f.tif", 0); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A tile that inflates to more than a tile holds (a decompression bomb) or to less is refused, not read into memory.
func TestACorruptTileIsRefused(t *testing.T) {
	good := cogtest.Build(cogtest.Spec{Width: 64, Height: 64, Tile: 64, Bits: 16, Levels: 1, Pixel: pixel})
	bad := append([]byte(nil), good...)
	for i := len(bad) - 20; i < len(bad); i++ {
		bad[i] ^= 0xff
	}
	img, err := Open(context.Background(), cogtest.Client(bad), "http://x/f.tif", 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := img.Window(context.Background(), 0, 0, 64, 64); err == nil {
		t.Error("a corrupt tile was read")
	}
}

func FuzzOpenAndRead(f *testing.F) {
	f.Add(cogtest.Build(cogtest.Spec{Width: 64, Height: 64, Tile: 32, Bits: 16, Predictor: true, Levels: 2, Pixel: pixel}))
	f.Add(cogtest.Build(cogtest.Spec{Width: 40, Height: 40, Tile: 16, Bits: 8, Levels: 1, Pixel: pixel}))
	f.Add([]byte("II*\x00\x08\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, data []byte) {
		c := cogtest.Client(data)
		for level := 0; level < 2; level++ {
			img, err := Open(context.Background(), c, "http://x/f.tif", level)
			if err != nil {
				continue
			}
			img.Window(context.Background(), 0, 0, 40, 40)
		}
	})
}

type countingTransport struct {
	next interface {
		RoundTrip(*http.Request) (*http.Response, error)
	}
	served *int64
}

func (c countingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := c.next.RoundTrip(r)
	if err == nil {
		b, _ := io.ReadAll(resp.Body)
		*c.served += int64(len(b))
		resp.Body = io.NopCloser(bytes.NewReader(b))
	}
	return resp, err
}

// A tile table longer than the first read (many small tiles) is fetched on its own.
func TestATileTableBeyondTheFirstReadIsFetched(t *testing.T) {
	spec := cogtest.Spec{Width: 1600, Height: 1600, Tile: 16, Bits: 16, Levels: 1, Pixel: pixel}
	img, err := Open(context.Background(), cogtest.Client(cogtest.Build(spec)), "http://x/f.tif", 0)
	if err != nil {
		t.Fatal(err)
	}
	px, w, _, err := img.Window(context.Background(), 1590, 1590, 1600, 1600)
	if err != nil || px[3*w+4] != pixel(0, 1594, 1593) {
		t.Fatalf("err %v value %d want %d", err, px[3*w+4], pixel(0, 1594, 1593))
	}
}

// A window is capped at 16 million pixels before anything is fetched or allocated.
func TestAHugeWindowIsRefusedBeforeAnythingIsRead(t *testing.T) {
	data := cogtest.Build(cogtest.Spec{Width: 5000, Height: 5000, Tile: 2048, Bits: 16, Levels: 1, Pixel: func(int, int, int) uint16 { return 0 }})
	var served int64
	c := cogtest.Client(data)
	c.Transport = countingTransport{c.Transport, &served}
	img, err := Open(context.Background(), c, "http://x/f.tif", 0)
	if err != nil {
		t.Fatal(err)
	}
	before := served
	if _, _, _, err := img.Window(context.Background(), 0, 0, 5000, 5000); err == nil {
		t.Fatal("a 25 million pixel window was read")
	}
	if served != before {
		t.Errorf("%d bytes were fetched for a refused window", served-before)
	}
}
