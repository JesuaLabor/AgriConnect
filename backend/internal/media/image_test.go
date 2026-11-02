package media

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
)

func solid(w, h int, c color.Color) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

// withExif inserts an APP1 Exif segment (orientation, and a recognisable GPS-like payload) right after the JPEG's SOI marker.
func withExif(t *testing.T, jpg []byte, orientation uint16, secret string) []byte {
	t.Helper()
	tiff := new(bytes.Buffer)
	tiff.WriteString("MM")
	binary.Write(tiff, binary.BigEndian, uint16(42))
	binary.Write(tiff, binary.BigEndian, uint32(8))
	binary.Write(tiff, binary.BigEndian, uint16(1)) // one entry: orientation
	binary.Write(tiff, binary.BigEndian, uint16(0x0112))
	binary.Write(tiff, binary.BigEndian, uint16(3))
	binary.Write(tiff, binary.BigEndian, uint32(1))
	binary.Write(tiff, binary.BigEndian, orientation)
	binary.Write(tiff, binary.BigEndian, uint16(0))
	binary.Write(tiff, binary.BigEndian, uint32(0))
	tiff.WriteString(secret)
	seg := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, 0xFF, 0xE1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(seg)+2))
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func TestJPEGLosesMetadataAndTrailingDataAndKeepsOrientation(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, solid(40, 20, color.RGBA{200, 30, 30, 255}), nil); err != nil {
		t.Fatal(err)
	}
	const secret = "GPS 8.1234N 125.1234E my-private-farm"
	dirty := append(withExif(t, buf.Bytes(), 6, secret), []byte("<script>trailing payload</script>")...)
	if !bytes.Contains(dirty, []byte("Exif")) || !bytes.Contains(dirty, []byte(secret)) {
		t.Fatal("the fixture has no metadata")
	}

	res, err := Clean(".jpeg", bytes.NewReader(dirty))
	if err != nil {
		t.Fatal(err)
	}
	for _, leaked := range []string{"Exif", "GPS", "my-private-farm", "<script>", "trailing payload"} {
		if bytes.Contains(res.Data, []byte(leaked)) {
			t.Errorf("the output still contains %q", leaked)
		}
	}
	if res.Ext != ".jpg" || res.ContentType != "image/jpeg" {
		t.Errorf("type %s %s", res.Ext, res.ContentType)
	}
	got, err := jpeg.Decode(bytes.NewReader(res.Data))
	if err != nil {
		t.Fatal(err)
	}
	if b := got.Bounds(); b.Dx() != 20 || b.Dy() != 40 { // orientation 6 turns a 40x20 picture upright as 20x40
		t.Errorf("size after applying the orientation: %v", b)
	}
}

func TestPNGAndGIFAreRewritten(t *testing.T) {
	var p bytes.Buffer
	if err := png.Encode(&p, solid(8, 8, color.RGBA{0, 200, 0, 255})); err != nil {
		t.Fatal(err)
	}
	// a tEXt chunk with a secret, inserted before IEND
	chunk := func(typ string, data []byte) []byte {
		b := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		b = append(b, typ...)
		b = append(b, data...)
		return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(append([]byte(typ), data...)))
	}
	raw := p.Bytes()
	iend := len(raw) - 12
	dirty := append(append(append([]byte{}, raw[:iend]...), chunk("tEXt", []byte("Comment\x00secret-note"))...), raw[iend:]...)
	res, err := Clean(".png", bytes.NewReader(dirty))
	if err != nil || bytes.Contains(res.Data, []byte("secret-note")) || res.ContentType != "image/png" {
		t.Fatalf("png: %v", err)
	}

	pal := []color.Color{color.Black, color.White}
	var g bytes.Buffer
	frame := image.NewPaletted(image.Rect(0, 0, 4, 4), pal)
	if err := gif.EncodeAll(&g, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}}); err != nil {
		t.Fatal(err)
	}
	dirtyGIF := append(g.Bytes()[:len(g.Bytes())-1], append([]byte{0x21, 0xFE, 12}, append([]byte("secret-gifs!"), 0, 0x3B)...)...)
	gres, err := Clean(".gif", bytes.NewReader(dirtyGIF))
	if err != nil {
		t.Fatal(err)
	}
	if anim, err := gif.DecodeAll(bytes.NewReader(gres.Data)); err != nil || len(anim.Image) != 2 {
		t.Errorf("the animation was lost: %v", err)
	}
	if bytes.Contains(gres.Data, []byte("secret-gifs")) {
		t.Error("a gif comment survived")
	}
}

func TestWebPIsWrittenAsPNG(t *testing.T) {
	webp, _ := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	res, err := Clean(".webp", bytes.NewReader(webp))
	if err != nil || res.Ext != ".png" || res.ContentType != "image/png" {
		t.Fatalf("webp: %v %+v", err, res)
	}
	if _, err := png.Decode(bytes.NewReader(res.Data)); err != nil {
		t.Errorf("the output is not a png: %v", err)
	}
}

func TestBombsAndImpostorsAreRefused(t *testing.T) {
	// a PNG header that claims 60000 x 60000 pixels, with no pixel data
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 60000)
	binary.BigEndian.PutUint32(ihdr[4:], 60000)
	ihdr[8], ihdr[9] = 8, 6
	b := []byte("\x89PNG\r\n\x1a\n")
	b = binary.BigEndian.AppendUint32(b, 13)
	b = append(b, "IHDR"...)
	b = append(b, ihdr...)
	b = binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(append([]byte("IHDR"), ihdr...)))
	if _, err := Clean(".png", bytes.NewReader(b)); !errors.Is(err, ErrNotPicture) {
		t.Errorf("a decompression bomb: %v", err)
	}
	for name, c := range map[string]struct{ ext, body string }{
		"html as png":  {".png", "<html><script>alert(1)</script></html>"},
		"text as jpeg": {".jpg", strings.Repeat("hello ", 50)},
		"png as gif":   {".gif", "\x89PNG\r\n\x1a\n"},
		"svg":          {".svg", `<svg xmlns="http://www.w3.org/2000/svg"/>`},
		"empty":        {".png", ""},
	} {
		if _, err := Clean(c.ext, strings.NewReader(c.body)); !errors.Is(err, ErrNotPicture) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
