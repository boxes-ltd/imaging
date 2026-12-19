package imaging

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/color/palette"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	errCreate = errors.New("failed to create file")
	errClose  = errors.New("failed to close file")
	errOpen   = errors.New("failed to open file")
)

type badFS struct{}

func (badFS) Create(name string) (io.WriteCloser, error) {
	if name == "badFile.jpg" {
		return badFile{io.Discard}, nil
	}
	return nil, errCreate
}

func (badFS) Open(name string) (io.ReadCloser, error) {
	return nil, errOpen
}

type badFile struct {
	io.Writer
}

func (badFile) Close() error {
	return errClose
}

type quantizer struct {
	palette []color.Color
}

func (q quantizer) Quantize(p color.Palette, m image.Image) color.Palette {
	pal := make([]color.Color, len(p), cap(p))
	copy(pal, p)
	n := min(cap(p)-len(p), len(q.palette))
	return append(pal, q.palette[:n]...)
}

func TestOpenSave(t *testing.T) {
	imgWithoutAlpha := image.NewNRGBA(image.Rect(0, 0, 4, 6))
	imgWithoutAlpha.Pix = []uint8{
		0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff,
		0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff,
		0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0xff, 0x88, 0x88, 0x88, 0xff, 0x88, 0x88, 0x88, 0xff,
		0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0xff, 0x88, 0x88, 0x88, 0xff, 0x88, 0x88, 0x88, 0xff,
	}
	imgWithAlpha := image.NewNRGBA(image.Rect(0, 0, 4, 6))
	imgWithAlpha.Pix = []uint8{
		0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
		0xff, 0x00, 0x00, 0x80, 0xff, 0x00, 0x00, 0x80, 0x00, 0xff, 0x00, 0x80, 0x00, 0xff, 0x00, 0x80,
		0xff, 0x00, 0x00, 0x80, 0xff, 0x00, 0x00, 0x80, 0x00, 0xff, 0x00, 0x80, 0x00, 0xff, 0x00, 0x80,
		0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0x00, 0x88, 0x88, 0x88, 0x00, 0x88, 0x88, 0x88, 0x00,
		0x00, 0x00, 0xff, 0x00, 0x00, 0x00, 0xff, 0x00, 0x88, 0x88, 0x88, 0x00, 0x88, 0x88, 0x88, 0x00,
	}

	options := [][]EncodeOption{
		{
			JPEGQuality(100),
		},
		{
			JPEGQuality(99),
			GIFDrawer(draw.FloydSteinberg),
			GIFNumColors(256),
			GIFQuantizer(quantizer{palette.Plan9}),
			PNGCompressionLevel(png.BestSpeed),
		},
	}

	dir := t.TempDir()

	for _, ext := range []string{"jpg", "jpeg", "png", "gif", "bmp", "tif", "tiff"} {
		filename := filepath.Join(dir, "test."+ext)

		img := imgWithoutAlpha
		if ext == "png" {
			img = imgWithAlpha
		}

		for _, opts := range options {
			err := Save(img, filename, opts...)
			if err != nil {
				t.Fatalf("failed to save image (%q): %v", filename, err)
			}

			img2, err := Open(filename)
			if err != nil {
				t.Fatalf("failed to open image (%q): %v", filename, err)
			}
			got := Clone(img2)

			delta := 0
			if ext == "jpg" || ext == "jpeg" || ext == "gif" {
				delta = 3
			}

			if !compareNRGBA(got, img, delta) {
				t.Fatalf("bad encode-decode result (ext=%q): got %#v want %#v", ext, got, img)
			}
		}
	}

	buf := &bytes.Buffer{}
	err := Encode(buf, imgWithAlpha, JPEG)
	if err != nil {
		t.Fatalf("failed to encode alpha to JPEG: %v", err)
	}

	buf = &bytes.Buffer{}
	err = Encode(buf, imgWithAlpha, Format(100))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("got %v want ErrUnsupportedFormat", err)
	}

	buf = bytes.NewBuffer([]byte("bad data"))
	_, err = Decode(buf)
	if err == nil {
		t.Fatalf("decoding bad data: expected error got nil")
	}

	err = Save(imgWithAlpha, filepath.Join(dir, "test.unknown"))
	if !errors.Is(err, ErrUnsupportedFormat) {
		t.Fatalf("got %v want ErrUnsupportedFormat", err)
	}

	prevFS := fs
	fs = badFS{}
	defer func() { fs = prevFS }()

	err = Save(imgWithAlpha, "test.jpg")
	if !errors.Is(err, errCreate) {
		t.Fatalf("got error %v want errCreate", err)
	}

	err = Save(imgWithAlpha, "badFile.jpg")
	if !errors.Is(err, errClose) {
		t.Fatalf("got error %v want errClose", err)
	}

	_, err = Open("test.jpg")
	if !errors.Is(err, errOpen) {
		t.Fatalf("got error %v want errOpen", err)
	}
}

func TestEncodeJPEGMatchesStdlib(t *testing.T) {
	translucent := pinOverlay()
	opaque := Clone(translucent)
	for i := 3; i < len(opaque.Pix); i += 4 {
		opaque.Pix[i] = 0xff
	}
	big := Clone(testdataFlowersSmallPNG)
	for i := 3; i < len(big.Pix); i += 4 {
		big.Pix[i] = uint8(i * 7)
	}
	sub := big.SubImage(image.Rect(17, 9, 130, 101)).(*image.NRGBA)

	for name, img := range map[string]*image.NRGBA{"translucent": translucent, "opaque": opaque, "big": big, "sub": sub} {
		for _, quality := range []int{75, 93} {
			var got, want bytes.Buffer
			if err := Encode(&got, img, JPEG, JPEGQuality(quality)); err != nil {
				t.Fatalf("%s q%d: Encode: %v", name, quality, err)
			}
			if err := jpeg.Encode(&want, img, &jpeg.Options{Quality: quality}); err != nil {
				t.Fatalf("%s q%d: jpeg.Encode: %v", name, quality, err)
			}
			if !bytes.Equal(got.Bytes(), want.Bytes()) {
				t.Errorf("%s q%d: Encode output differs from jpeg.Encode", name, quality)
			}
		}
	}
}

func TestFormats(t *testing.T) {
	formatNames := map[Format]string{
		JPEG:       "JPEG",
		PNG:        "PNG",
		GIF:        "GIF",
		BMP:        "BMP",
		TIFF:       "TIFF",
		Format(-1): "",
	}
	for format, name := range formatNames {
		got := format.String()
		if got != name {
			t.Fatalf("got format name %q want %q", got, name)
		}
	}
}

func TestFormatFromExtension(t *testing.T) {
	testCases := []struct {
		name string
		ext  string
		want Format
		err  error
	}{
		{
			name: "jpg without leading dot",
			ext:  "jpg",
			want: JPEG,
		},
		{
			name: "jpg with leading dot",
			ext:  ".jpg",
			want: JPEG,
		},
		{
			name: "jpg uppercase",
			ext:  ".JPG",
			want: JPEG,
		},
		{
			name: "unsupported",
			ext:  ".unsupportedextension",
			want: -1,
			err:  ErrUnsupportedFormat,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FormatFromExtension(tc.ext)
			if !errors.Is(err, tc.err) {
				t.Errorf("got error %#v want %#v", err, tc.err)
			}
			if got != tc.want {
				t.Errorf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestReadOrientation(t *testing.T) {
	testCases := []struct {
		path   string
		orient orientation
	}{
		{"testdata/orientation_0.jpg", 0},
		{"testdata/orientation_1.jpg", 1},
		{"testdata/orientation_2.jpg", 2},
		{"testdata/orientation_3.jpg", 3},
		{"testdata/orientation_4.jpg", 4},
		{"testdata/orientation_5.jpg", 5},
		{"testdata/orientation_6.jpg", 6},
		{"testdata/orientation_7.jpg", 7},
		{"testdata/orientation_8.jpg", 8},
		{"testdata/orientation_6.webp", 6},
		{"testdata/flowers_small.lossless.webp", 0},
	}
	for _, tc := range testCases {
		f, err := os.Open(tc.path)
		if err != nil {
			t.Fatalf("%q: failed to open: %v", tc.path, err)
		}
		t.Cleanup(func() { _ = f.Close() })
		orient := readOrientation(f)
		if orient != tc.orient {
			t.Fatalf("%q: got orientation %d want %d", tc.path, orient, tc.orient)
		}
	}
}

func TestAutoOrientationJPEGSegments(t *testing.T) {
	data, err := os.ReadFile("testdata/orientation_6.jpg")
	if err != nil {
		t.Fatal(err)
	}
	xmp := []byte("http://ns.adobe.com/xap/1.0/\x00<x/>")
	app1 := binary.BigEndian.AppendUint16([]byte{0xff, 0xe1}, uint16(len(xmp)+2))
	for _, tc := range []struct {
		name   string
		prefix []byte
	}{
		{"XMP before EXIF", slices.Concat(app1, xmp)},
		{"short APP1 before EXIF", []byte{0xff, 0xe1, 0, 3, 0}},
		{"marker fill", []byte{0xff, 0xff, 0xff}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := slices.Concat(data[:2], tc.prefix, data[2:])
			for _, r := range []io.Reader{bytes.NewReader(src), struct{ io.Reader }{bytes.NewReader(src)}} {
				img, err := Decode(r, AutoOrientation(true))
				if err != nil {
					t.Fatal(err)
				}
				if got := img.Bounds(); got != image.Rect(0, 0, 50, 70) {
					t.Errorf("%T: bounds = %v, want 50x70", r, got)
				}
			}
		})
	}
}

func TestReadTIFFOrientationType(t *testing.T) {
	for _, order := range []binary.ByteOrder{binary.BigEndian, binary.LittleEndian} {
		for _, tc := range []struct {
			typ   uint16
			count uint32
			value uint32
			want  orientation
		}{
			{3, 1, 6, 6}, // SHORT
			{4, 1, 6, 6}, // LONG
			{2, 1, 6, 0}, // ASCII
			{3, 0, 6, 0},
			{3, 2, 6, 0},
			{4, 1, 1<<16 + 6, 0},
		} {
			var data [22]byte
			copy(data[:], "MM")
			if order == binary.LittleEndian {
				copy(data[:], "II")
			}
			order.PutUint16(data[2:], 42)
			order.PutUint32(data[4:], 8)
			order.PutUint16(data[8:], 1)
			order.PutUint16(data[10:], 0x0112)
			order.PutUint16(data[12:], tc.typ)
			order.PutUint32(data[14:], tc.count)
			if tc.typ == 4 {
				order.PutUint32(data[18:], tc.value)
			} else {
				order.PutUint16(data[18:], uint16(tc.value))
			}
			if got := readTIFFOrientation(bytes.NewReader(data[:])); got != tc.want {
				t.Errorf("%v type %d count %d value %d: got %d, want %d", order, tc.typ, tc.count, tc.value, got, tc.want)
			}
		}
	}
}

func TestReadOrientationStaysInAPP1(t *testing.T) {
	head := []byte{
		0xff, 0xd8, // SOI
		0xff, 0xe1, 0x00, 0x10, // APP1, 16 bytes including the size
		'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 0x2a, 0x00, // little-endian TIFF header
		0xf0, 0xff, 0xff, 0xff, // an IFD offset of nearly 4 GB, far past the block
	}
	r := &countingReader{r: io.MultiReader(bytes.NewReader(head), zeroReader{})}
	if got := readOrientation(r); got != orientationUnspecified {
		t.Fatalf("got orientation %d want unspecified", got)
	}
	if r.n > 1<<16 {
		t.Fatalf("read %d bytes for an APP1 block of 16", r.n)
	}
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

func TestReadOrientationFails(t *testing.T) {
	testCases := []struct {
		name string
		data string
	}{
		{
			"empty",
			"",
		},
		{
			"missing SOI marker",
			"\xff\xe1",
		},
		{
			"missing APP1 marker",
			"\xff\xd8",
		},
		{
			"short read marker",
			"\xff\xd8\xff",
		},
		{
			"short read block size",
			"\xff\xd8\xff\xe1\x00",
		},
		{
			"invalid marker",
			"\xff\xd8\x00\xe1\x00\x00",
		},
		{
			"block size too small",
			"\xff\xd8\xff\xe0\x00\x01",
		},
		{
			"short read block",
			"\xff\xd8\xff\xe0\x00\x08\x00",
		},
		{
			"missing EXIF header",
			"\xff\xd8\xff\xe1\x00\xff",
		},
		{
			"invalid EXIF header",
			"\xff\xd8\xff\xe1\x00\xff\x00\x00\x00\x00",
		},
		{
			"missing EXIF header tail",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66",
		},
		{
			"missing byte order tag",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00",
		},
		{
			"invalid byte order tag",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x00\x00",
		},
		{
			"missing byte order tail",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x49\x49",
		},
		{
			"missing exif offset",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x49\x49\x00\x2a",
		},
		{
			"invalid exif offset",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x07",
		},
		{
			"read exif offset error",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x09",
		},
		{
			"missing number of tags",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08",
		},
		{
			"zero number of tags",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x00",
		},
		{
			"missing tag",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01",
		},
		{
			"missing tag offset",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01\x00\x00",
		},
		{
			"missing orientation tag",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00",
		},
		{
			"missing orientation tag value offset",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12",
		},
		{
			"missing orientation value",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01",
		},
		{
			"invalid orientation value",
			"\xff\xd8\xff\xe1\x00\xff\x45\x78\x69\x66\x00\x00\x4d\x4d\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00\x09",
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			if o := readOrientation(strings.NewReader(tc.data)); o != orientationUnspecified {
				t.Fatalf("got orientation %d want %d", o, orientationUnspecified)
			}
		})
	}
}

// panicReader passes through n bytes of r, then panics.
type panicReader struct {
	r io.Reader
	n int
}

func (p *panicReader) Read(b []byte) (int, error) {
	if p.n <= 0 {
		panic("read failed")
	}
	n, err := p.r.Read(b[:min(len(b), p.n)])
	p.n -= n
	return n, err
}

func TestDecodePanicStopsOrientationReader(t *testing.T) {
	data, err := os.ReadFile("testdata/orientation_6.jpg")
	if err != nil {
		t.Fatal(err)
	}
	// 10 bytes in, the orientation reader is still inside the EXIF header, waiting for more.
	v := recovered(func() { _, _ = Decode(&panicReader{r: bytes.NewReader(data), n: 10}, AutoOrientation(true)) })
	if v != "read failed" {
		t.Fatalf("recovered %v, want the reader's panic", v)
	}
	stacks := make([]byte, 1<<20)
	for range 100 {
		if !bytes.Contains(stacks[:runtime.Stack(stacks, true)], []byte("imaging.Decode")) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a goroutine started by Decode is still running")
}

func TestReadOrientationWebP(t *testing.T) {
	data, err := os.ReadFile("testdata/orientation_6.webp")
	if err != nil {
		t.Fatal(err)
	}
	exif := bytes.Index(data, []byte("EXIF"))
	if exif < 0 || data[15] != 'X' {
		t.Fatal("fixture is not an extended WebP with an EXIF chunk")
	}
	edit := func(f func(b []byte) []byte) []byte { return f(bytes.Clone(data)) }
	prefixed := edit(func(b []byte) []byte {
		b = slices.Insert(b, exif+8, []byte("Exif\x00\x00")...)
		binary.LittleEndian.PutUint32(b[exif+4:], binary.LittleEndian.Uint32(b[exif+4:])+6)
		binary.LittleEndian.PutUint32(b[4:], binary.LittleEndian.Uint32(b[4:])+6)
		return b
	})
	for _, c := range []struct {
		name string
		data []byte
		want orientation
	}{
		{"raw TIFF", data, 6},
		{"Exif prefix", prefixed, 6},
		{"odd chunk before EXIF", edit(func(b []byte) []byte {
			b = slices.Insert(b, exif, []byte("JUNK\x03\x00\x00\x00abc\x00")...)
			binary.LittleEndian.PutUint32(b[4:], binary.LittleEndian.Uint32(b[4:])+12)
			return b
		}), 6},
		{"EXIF flag clear", edit(func(b []byte) []byte { b[20] &^= 0x08; return b }), 0},
		{"cut before EXIF", data[:exif], 0},
		{"not WebP", edit(func(b []byte) []byte { copy(b[8:], "AVI "); return b }), 0},
		{"EXIF past the RIFF end", edit(func(b []byte) []byte {
			binary.LittleEndian.PutUint32(b[4:], uint32(exif-8))
			return b
		}), 0},
	} {
		if got := readOrientation(bytes.NewReader(c.data)); got != c.want {
			t.Errorf("%s: got orientation %d, want %d", c.name, got, c.want)
		}
	}
}

// webpWithEXIF wraps an image chunk, header included, in an extended w-by-h WebP ending with an EXIF chunk.
func webpWithEXIF(img []byte, w, h int, exif []byte) []byte {
	chunk := func(b []byte, fourcc string, data []byte) []byte {
		b = binary.LittleEndian.AppendUint32(append(b, fourcc...), uint32(len(data)))
		b = append(b, data...)
		if len(data)%2 == 1 {
			b = append(b, 0)
		}
		return b
	}
	vp8x := []byte{0x08, 0, 0, 0, byte(w - 1), byte((w - 1) >> 8), 0, byte(h - 1), byte((h - 1) >> 8), 0}
	body := chunk([]byte("WEBP"), "VP8X", vp8x)
	body = chunk(append(body, img...), "EXIF", exif)
	return append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...)
}

// trailingEXIFWebP returns a 600x400 lossy WebP whose EXIF, with orientation 6, comes after more image data than the
// decoder reads ahead, and the offset just past its orientation value.
func trailingEXIFWebP(t *testing.T) (data []byte, end int) {
	t.Helper()
	lossy, err := os.ReadFile("testdata/branches.lossy.webp")
	if err != nil {
		t.Fatal(err)
	}
	oriented, err := os.ReadFile("testdata/orientation_6.webp")
	if err != nil {
		t.Fatal(err)
	}
	exif := bytes.Index(oriented, []byte("EXIF"))
	size := int(binary.LittleEndian.Uint32(oriented[exif+4:]))
	data = webpWithEXIF(lossy[12:], 600, 400, oriented[exif+8:exif+8+size])
	// Tag 0x0112, type, count, then the 2-byte value.
	tag := bytes.Index(data[len(data)-size:], []byte{0x01, 0x12}) + len(data) - size
	return data, tag + 10
}

// TestAutoOrientationWebPStream checks a reader that can't seek still gets the orientation from an EXIF chunk that
// comes after more image data than the decoder reads ahead.
func TestAutoOrientationWebPStream(t *testing.T) {
	data, _ := trailingEXIFWebP(t)
	for name, r := range map[string]io.Reader{
		"seekable":  bytes.NewReader(data),
		"streaming": struct{ io.Reader }{bytes.NewReader(data)},
	} {
		img, err := Decode(r, AutoOrientation(true))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := img.Bounds(); got != image.Rect(0, 0, 400, 600) {
			t.Errorf("%s: bounds %v, want the 600x400 image turned to 400x600", name, got)
		}
	}
}

// stallingReader returns data, then blocks like an open stream with nothing more to send, until unblock is closed.
type stallingReader struct {
	data    []byte
	unblock chan struct{}
}

func (s *stallingReader) Read(b []byte) (int, error) {
	if len(s.data) == 0 {
		<-s.unblock
		return 0, io.EOF
	}
	n := copy(b, s.data)
	s.data = s.data[n:]
	return n, nil
}

// TestAutoOrientationWebPOpenStream checks Decode returns once it has the orientation, even when the stream stays
// open and its last bytes end exactly at the orientation tag.
func TestAutoOrientationWebPOpenStream(t *testing.T) {
	data, end := trailingEXIFWebP(t)
	if got := decodeStalled(t, data[:end]).Bounds(); got != image.Rect(0, 0, 400, 600) {
		t.Fatalf("bounds %v, want the 600x400 image turned to 400x600", got)
	}
}

// TestAutoOrientationWebPReaderPanic checks a reader that panics once the WebP is decoded, while the orientation
// reader still reads on, panics in the caller of Decode, where it can be recovered.
func TestAutoOrientationWebPReaderPanic(t *testing.T) {
	data, end := trailingEXIFWebP(t)
	v := recovered(func() { _, _ = Decode(&panicReader{r: bytes.NewReader(data), n: end - 2}, AutoOrientation(true)) })
	if p, ok := v.(*workerPanic); !ok || p.value != "read failed" {
		t.Fatalf("recovered %v, want the reader's panic", v)
	}
}

// TestAutoOrientationJPEGOpenStream checks the orientation reader of a JPEG on an open stream stops where the image
// ends, even when its marker walk would run on past it.
func TestAutoOrientationJPEGOpenStream(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 4)), nil); err != nil {
		t.Fatal(err)
	}
	// A fill byte before the first marker must not turn it into a 56 KB segment.
	data := slices.Insert(buf.Bytes(), 2, 0xff)
	if got := decodeStalled(t, data).Bounds(); got != image.Rect(0, 0, 8, 4) {
		t.Fatalf("bounds %v, want 8x4", got)
	}
}

// decodeStalled decodes data with AutoOrientation from a stream that then stays open, failing if Decode waits on it.
func decodeStalled(t *testing.T, data []byte) image.Image {
	t.Helper()
	r := &stallingReader{data: data, unblock: make(chan struct{})}
	t.Cleanup(func() { close(r.unblock) })

	type result struct {
		img image.Image
		err error
	}
	done := make(chan result, 1)
	go func() {
		img, err := Decode(r, AutoOrientation(true))
		done <- result{img, err}
	}()
	select {
	case res := <-done:
		if res.err != nil {
			t.Fatal(res.err)
		}
		return res.img
	case <-time.After(5 * time.Second):
		t.Fatal("Decode still waiting on the open stream")
		return nil
	}
}

// TestReadOrientationStaysInRIFF checks a WebP chunk can't make readOrientation read past the RIFF container.
func TestReadOrientationStaysInRIFF(t *testing.T) {
	head := []byte("RIFF\x26\x00\x00\x00WEBP" +
		"VP8X\x0a\x00\x00\x00\x08\x00\x00\x00\x00\x00\x00\x00\x00\x00" +
		"EXIF\xff\xff\xff\xff" + // a chunk of nearly 4 GB, far past the container
		"II\x2a\x00\xf0\xff\xff\xff") // and an IFD offset to match
	r := &countingReader{r: io.MultiReader(bytes.NewReader(head), zeroReader{})}
	if got := readOrientation(r); got != orientationUnspecified {
		t.Fatalf("got orientation %d want unspecified", got)
	}
	if r.n > 1<<16 {
		t.Fatalf("read %d bytes for a RIFF container of %d", r.n, len(head))
	}
}

func TestAutoOrientationWebP(t *testing.T) {
	jpg, err := Open("testdata/orientation_6.jpg", AutoOrientation(true))
	if err != nil {
		t.Fatal(err)
	}
	webp, err := Open("testdata/orientation_6.webp", AutoOrientation(true))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := webp.Bounds(), jpg.Bounds(); got != want {
		t.Fatalf("bounds %v, want the JPEG's %v", got, want)
	}
}

func TestDecodeWebP(t *testing.T) {
	want := Clone(testdataFlowersSmallPNG)
	for _, c := range []struct {
		file     string
		lossless bool
	}{
		{"testdata/flowers_small.lossless.webp", true},
		{"testdata/flowers_small.lossy.webp", false},
	} {
		img, err := Open(c.file, AutoOrientation(true))
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		got := Clone(img)
		if got.Rect != want.Rect {
			t.Fatalf("%s: bounds %v, want %v", c.file, got.Rect, want.Rect)
		}
		if c.lossless {
			if !bytes.Equal(got.Pix, want.Pix) {
				t.Fatalf("%s: pixels differ from the PNG it was encoded from", c.file)
			}
			continue
		}
		var diff int
		for i := range got.Pix {
			diff += absint(int(got.Pix[i]) - int(want.Pix[i]))
		}
		if mean := float64(diff) / float64(len(got.Pix)); mean > 8 {
			t.Fatalf("%s: mean difference %.1f from the PNG, want at most 8", c.file, mean)
		}
	}
}

func TestAutoOrientation(t *testing.T) {
	toBW := func(img image.Image) []byte {
		b := img.Bounds()
		data := make([]byte, 0, b.Dx()*b.Dy())
		for x := b.Min.X; x < b.Max.X; x++ {
			for y := b.Min.Y; y < b.Max.Y; y++ {
				c := color.GrayModel.Convert(img.At(x, y)).(color.Gray)
				if c.Y < 128 {
					data = append(data, 1)
				} else {
					data = append(data, 0)
				}
			}
		}
		return data
	}

	f, err := os.Open("testdata/orientation_0.jpg")
	if err != nil {
		t.Fatalf("os.Open(%q): %v", "testdata/orientation_0.jpg", err)
	}
	t.Cleanup(func() { _ = f.Close() })
	orig, _, err := image.Decode(f)
	if err != nil {
		t.Fatalf("image.Decode(%q): %v", "testdata/orientation_0.jpg", err)
	}
	origBW := toBW(orig)

	testCases := []struct {
		path string
	}{
		{"testdata/orientation_0.jpg"},
		{"testdata/orientation_1.jpg"},
		{"testdata/orientation_2.jpg"},
		{"testdata/orientation_3.jpg"},
		{"testdata/orientation_4.jpg"},
		{"testdata/orientation_5.jpg"},
		{"testdata/orientation_6.jpg"},
		{"testdata/orientation_7.jpg"},
		{"testdata/orientation_8.jpg"},
	}
	for _, tc := range testCases {
		img, err := Open(tc.path, AutoOrientation(true))
		if err != nil {
			t.Fatal(err)
		}
		if img.Bounds() != orig.Bounds() {
			t.Fatalf("%s: got bounds %v want %v", tc.path, img.Bounds(), orig.Bounds())
		}
		imgBW := toBW(img)
		if !bytes.Equal(imgBW, origBW) {
			t.Fatalf("%s: got bw data %v want %v", tc.path, imgBW, origBW)
		}

		// A reader that can't seek takes the streaming path, which must decode the same image.
		data, err := os.ReadFile(tc.path)
		if err != nil {
			t.Fatal(err)
		}
		streamed, err := Decode(struct{ io.Reader }{bytes.NewReader(data)}, AutoOrientation(true))
		if err != nil {
			t.Fatalf("%s: streamed decode: %v", tc.path, err)
		}
		if !compareNRGBA(Clone(streamed), Clone(img), 0) {
			t.Fatalf("%s: streamed decode differs from seekable decode", tc.path)
		}
	}

	if _, err := Decode(strings.NewReader("invalid data"), AutoOrientation(true)); err == nil {
		t.Fatal("expected error got nil")
	}
	if _, err := Decode(struct{ io.Reader }{strings.NewReader("invalid data")}, AutoOrientation(true)); err == nil {
		t.Fatal("streamed: expected error got nil")
	}

	data, err := os.ReadFile("testdata/orientation_6.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Decode(&failingSeeker{bytes.NewReader(data), 0}, AutoOrientation(true)); err != nil {
		t.Fatalf("a reader that can't report its position should stream instead: %v", err)
	}
	if _, err := Decode(&failingSeeker{bytes.NewReader(data), 1}, AutoOrientation(true)); !errors.Is(err, errSeek) {
		t.Fatalf("got error %v want errSeek when rewinding fails", err)
	}
}

var errSeek = errors.New("seek failed")

// failingSeeker fails every Seek after the first okSeeks.
type failingSeeker struct {
	*bytes.Reader
	okSeeks int
}

func (s *failingSeeker) Seek(offset int64, whence int) (int64, error) {
	if s.okSeeks == 0 {
		return 0, errSeek
	}
	s.okSeeks--
	return s.Reader.Seek(offset, whence)
}

func TestSaveLeavesFileAloneWhenEncodeRejects(t *testing.T) {
	images := map[string]image.Image{
		"0x0":     image.NewNRGBA(image.Rect(0, 0, 0, 0)),
		"0x5":     image.NewNRGBA(image.Rect(0, 0, 0, 5)),
		"65536x1": image.NewNRGBA(image.Rect(0, 0, 1<<16, 1)),
		"3x2":     image.NewNRGBA(image.Rect(0, 0, 3, 2)),
	}
	old := bytes.Repeat([]byte("old"), 100)
	for name, img := range images {
		for _, ext := range []string{"jpg", "png", "gif", "tif", "bmp"} {
			format, err := FormatFromExtension(ext)
			if err != nil {
				t.Fatal(err)
			}
			var want bytes.Buffer
			wantErr := Encode(&want, img, format)

			path := filepath.Join(t.TempDir(), "out."+ext)
			if err := os.WriteFile(path, old, 0o600); err != nil {
				t.Fatal(err)
			}
			err = Save(img, path)
			got, rerr := os.ReadFile(path)
			if rerr != nil {
				t.Fatal(rerr)
			}
			if wantErr != nil {
				if err == nil || err.Error() != wantErr.Error() {
					t.Errorf("%s %s: got error %v, want %v", name, ext, err, wantErr)
				}
				if !bytes.Equal(got, old) {
					t.Errorf("%s %s: the existing file was changed to %d bytes", name, ext, len(got))
				}
				continue
			}
			if err != nil || !bytes.Equal(got, want.Bytes()) {
				t.Errorf("%s %s: got %d bytes and error %v, want %d bytes", name, ext, len(got), err, want.Len())
			}
		}
	}
}

// pixelReads counts reads of an image's pixels, to tell whether an encoder ran.
type pixelReads struct {
	image.Image
	n int
}

func (p *pixelReads) At(x, y int) color.Color {
	p.n++
	return p.Image.At(x, y)
}

func TestSaveReturnsCreateErrorBeforeEncoding(t *testing.T) {
	prevFS := fs
	fs = badFS{}
	defer func() { fs = prevFS }()
	for _, ext := range []string{"jpg", "png", "gif", "tif", "bmp"} {
		img := &pixelReads{Image: image.NewNRGBA(image.Rect(0, 0, 64, 64))}
		if err := Save(img, "test."+ext); !errors.Is(err, errCreate) || img.n != 0 {
			t.Errorf("%s: got error %v after %d pixel reads, want errCreate before any", ext, err, img.n)
		}
	}
}

func TestSaveReturnsCreateErrorForEveryFormat(t *testing.T) {
	prevFS := fs
	fs = badFS{}
	defer func() { fs = prevFS }()
	img := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	for _, ext := range []string{"jpg", "png", "gif", "tif", "bmp"} {
		if err := Save(img, "test."+ext); !errors.Is(err, errCreate) {
			t.Errorf("%s: got error %v, want errCreate", ext, err)
		}
	}
}

func TestCreateWritesToAPipe(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	e := &emptyOnWrite{f: w}
	errs := make(chan error, 1)
	go func() {
		_, err := e.Write([]byte("abc"))
		if errc := e.Close(); err == nil {
			err = errc
		}
		errs <- err
	}()
	got, rerr := io.ReadAll(r)
	if err := <-errs; err != nil || rerr != nil || string(got) != "abc" {
		t.Fatalf("got %q with errors %v and %v, want abc", got, err, rerr)
	}
}

func TestCreateReportsTruncateFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "out.png")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	e := &emptyOnWrite{f: f}
	defer func() { _ = e.Close() }()
	for i := range 2 {
		if _, err := e.Write([]byte("new")); err == nil {
			t.Fatalf("write %d: got no error, want the truncate error", i)
		}
	}
}
