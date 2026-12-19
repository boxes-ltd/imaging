package imaging

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
	_ "golang.org/x/image/webp" // registers the WebP decoder with image.Decode
)

type fileSystem interface {
	Create(string) (io.WriteCloser, error)
	Open(string) (io.ReadCloser, error)
}

type localFS struct{}

// Create opens name without emptying it, so an image the encoder rejects before writing leaves the file as it was.
func (localFS) Create(name string) (io.WriteCloser, error) {
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE, 0o666)
	if err != nil {
		return nil, err
	}
	return &emptyOnWrite{f: f}, nil
}

func (localFS) Open(name string) (io.ReadCloser, error) { return os.Open(name) }

// emptyOnWrite empties a regular file on the first write.
type emptyOnWrite struct {
	f       *os.File
	written bool
}

func (e *emptyOnWrite) Write(p []byte) (int, error) {
	if !e.written {
		// A pipe or device can't be truncated, and O_TRUNC leaves it alone too.
		if err := e.f.Truncate(0); err != nil {
			if fi, serr := e.f.Stat(); serr != nil || fi.Mode().IsRegular() {
				return 0, err
			}
		}
		e.written = true
	}
	return e.f.Write(p)
}

func (e *emptyOnWrite) Close() error { return e.f.Close() }

var fs fileSystem = localFS{}

type decodeConfig struct {
	autoOrientation bool
}

var defaultDecodeConfig = decodeConfig{
	autoOrientation: false,
}

// DecodeOption sets an optional parameter for the Decode and Open functions.
type DecodeOption func(*decodeConfig)

// AutoOrientation returns a DecodeOption that sets the auto-orientation mode.
// If auto-orientation is enabled, the image will be transformed after decoding
// according to the EXIF orientation tag (if present). By default it's disabled.
//
// A WebP may store its EXIF after the image data, so for a WebP whose header flags EXIF,
// Decode reads on until the EXIF chunk or the end of the RIFF container. If the file is cut short
// on a stream that stays open before that boundary, Decode waits until the stream fails or ends. To bound the wait,
// pass a reader that fails on time: a response body under a context deadline, a request
// body on an http.Server with a ReadTimeout, a net.Conn with a read deadline, or a reader
// that is closed when a context ends.
func AutoOrientation(enabled bool) DecodeOption {
	return func(c *decodeConfig) {
		c.autoOrientation = enabled
	}
}

// Decode reads an image from r.
func Decode(r io.Reader, opts ...DecodeOption) (image.Image, error) {
	cfg := defaultDecodeConfig
	for _, option := range opts {
		option(&cfg)
	}

	if !cfg.autoOrientation {
		img, _, err := image.Decode(r)
		return img, err
	}

	// A seekable reader can be read for the orientation and rewound, without a pipe and a goroutine.
	if rs, ok := r.(io.ReadSeeker); ok {
		if pos, err := rs.Seek(0, io.SeekCurrent); err == nil {
			// Buffered, because readOrientation reads a few bytes at a time and a file would make a syscall each.
			orient := readOrientation(bufio.NewReader(rs))
			if _, err := rs.Seek(pos, io.SeekStart); err != nil {
				return nil, err
			}
			img, _, err := image.Decode(rs)
			if err != nil {
				return nil, err
			}
			return fixOrientation(img, orient), nil
		}
	}

	var orient orientation
	pr, pw := io.Pipe()
	// Also closed if decoding panics, with an error so the orientation reader below returns without reading on.
	defer func() { _ = pw.CloseWithError(io.ErrClosedPipe) }()
	src := r
	r = io.TeeReader(src, pw)
	rest := make(chan io.Reader, 1)
	done := make(chan struct{})
	var panicked *workerPanic
	go func() {
		// Reading on from src can panic in the caller's reader; it's re-raised below, in the caller.
		defer func() {
			if v := recover(); v != nil {
				panicked = &workerPanic{value: v, stack: debug.Stack()}
			}
			close(done)
		}()
		orient = readOrientation(io.MultiReader(pr, &pendingReader{next: rest}))
		_, _ = io.Copy(io.Discard, pr)
	}()

	img, format, err := image.Decode(r)
	if err == nil && format == "webp" {
		// A WebP keeps its EXIF after the image data, so the orientation reader goes on to read what it needs from src.
		rest <- src
	}
	close(rest)
	_ = pw.Close()
	<-done
	if panicked != nil {
		panic(panicked)
	}
	if err != nil {
		return nil, err
	}

	return fixOrientation(img, orient), nil
}

// pendingReader reads from the reader sent on next, or reports EOF if next is closed without one.
type pendingReader struct {
	next <-chan io.Reader
	r    io.Reader
}

func (p *pendingReader) Read(b []byte) (int, error) {
	if p.r == nil {
		r, ok := <-p.next
		if !ok {
			return 0, io.EOF
		}
		p.r = r
	}
	return p.r.Read(b)
}

// Open loads an image from file.
//
// Examples:
//
//	// Load an image from file.
//	img, err := imaging.Open("test.jpg")
//
//	// Load an image and transform it depending on the EXIF orientation tag (if present).
//	img, err := imaging.Open("test.jpg", imaging.AutoOrientation(true))
func Open(filename string, opts ...DecodeOption) (image.Image, error) {
	file, err := fs.Open(filename)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return Decode(file, opts...)
}

// Format is an image file format.
type Format int

// Image file formats.
const (
	JPEG Format = iota
	PNG
	GIF
	TIFF
	BMP
)

var formatExts = map[string]Format{
	"jpg":  JPEG,
	"jpeg": JPEG,
	"png":  PNG,
	"gif":  GIF,
	"tif":  TIFF,
	"tiff": TIFF,
	"bmp":  BMP,
}

var formatNames = map[Format]string{
	JPEG: "JPEG",
	PNG:  "PNG",
	GIF:  "GIF",
	TIFF: "TIFF",
	BMP:  "BMP",
}

func (f Format) String() string {
	return formatNames[f]
}

// ErrUnsupportedFormat means the given image format is not supported.
var ErrUnsupportedFormat = errors.New("imaging: unsupported image format")

// FormatFromExtension parses image format from filename extension:
// "jpg" (or "jpeg"), "png", "gif", "tif" (or "tiff") and "bmp" are supported.
func FormatFromExtension(ext string) (Format, error) {
	if f, ok := formatExts[strings.ToLower(strings.TrimPrefix(ext, "."))]; ok {
		return f, nil
	}
	return -1, ErrUnsupportedFormat
}

// FormatFromFilename parses image format from filename:
// "jpg" (or "jpeg"), "png", "gif", "tif" (or "tiff") and "bmp" are supported.
func FormatFromFilename(filename string) (Format, error) {
	ext := filepath.Ext(filename)
	return FormatFromExtension(ext)
}

type encodeConfig struct {
	jpegQuality         int
	gifNumColors        int
	gifQuantizer        draw.Quantizer
	gifDrawer           draw.Drawer
	pngCompressionLevel png.CompressionLevel
}

var defaultEncodeConfig = encodeConfig{
	jpegQuality:         95,
	gifNumColors:        256,
	gifQuantizer:        nil,
	gifDrawer:           nil,
	pngCompressionLevel: png.DefaultCompression,
}

// EncodeOption sets an optional parameter for the Encode and Save functions.
type EncodeOption func(*encodeConfig)

// JPEGQuality returns an EncodeOption that sets the output JPEG quality.
// Quality ranges from 1 to 100 inclusive, higher is better. Default is 95.
func JPEGQuality(quality int) EncodeOption {
	return func(c *encodeConfig) {
		c.jpegQuality = quality
	}
}

// GIFNumColors returns an EncodeOption that sets the maximum number of colors
// used in the GIF-encoded image. It ranges from 1 to 256.  Default is 256.
func GIFNumColors(numColors int) EncodeOption {
	return func(c *encodeConfig) {
		c.gifNumColors = numColors
	}
}

// GIFQuantizer returns an EncodeOption that sets the quantizer that is used to produce
// a palette of the GIF-encoded image.
func GIFQuantizer(quantizer draw.Quantizer) EncodeOption {
	return func(c *encodeConfig) {
		c.gifQuantizer = quantizer
	}
}

// GIFDrawer returns an EncodeOption that sets the drawer that is used to convert
// the source image to the desired palette of the GIF-encoded image.
func GIFDrawer(drawer draw.Drawer) EncodeOption {
	return func(c *encodeConfig) {
		c.gifDrawer = drawer
	}
}

// PNGCompressionLevel returns an EncodeOption that sets the compression level
// of the PNG-encoded image. Default is png.DefaultCompression.
func PNGCompressionLevel(level png.CompressionLevel) EncodeOption {
	return func(c *encodeConfig) {
		c.pngCompressionLevel = level
	}
}

// Encode writes the image img to w in the specified format (JPEG, PNG, GIF, TIFF or BMP).
func Encode(w io.Writer, img image.Image, format Format, opts ...EncodeOption) error {
	cfg := defaultEncodeConfig
	for _, option := range opts {
		option(&cfg)
	}

	switch format {
	case JPEG:
		if nrgba, ok := img.(*image.NRGBA); ok {
			b := nrgba.Rect
			switch {
			case nrgba.Opaque():
				img = &image.RGBA{Pix: nrgba.Pix, Stride: nrgba.Stride, Rect: b}
			case b.Dx()*b.Dy() <= premultiplyMaxPixels && max(b.Dx(), b.Dy()) < 1<<16:
				// Bigger images stream through At instead of holding a full copy; jpeg rejects sides of 1<<16+.
				img = premultiplied(nrgba)
			}
		}
		return jpeg.Encode(w, img, &jpeg.Options{Quality: cfg.jpegQuality})

	case PNG:
		encoder := png.Encoder{CompressionLevel: cfg.pngCompressionLevel}
		return encoder.Encode(w, img)

	case GIF:
		return gif.Encode(w, img, &gif.Options{
			NumColors: cfg.gifNumColors,
			Quantizer: cfg.gifQuantizer,
			Drawer:    cfg.gifDrawer,
		})

	case TIFF:
		return tiff.Encode(w, img, &tiff.Options{Compression: tiff.Deflate, Predictor: true})

	case BMP:
		return bmp.Encode(w, img)
	}

	return ErrUnsupportedFormat
}

// Save saves the image to file with the specified filename.
// The format is determined from the filename extension:
// "jpg" (or "jpeg"), "png", "gif", "tif" (or "tiff") and "bmp" are supported.
//
// Examples:
//
//	// Save the image as PNG.
//	err := imaging.Save(img, "out.png")
//
//	// Save the image as JPEG with optional quality parameter set to 80.
//	err := imaging.Save(img, "out.jpg", imaging.JPEGQuality(80))
func Save(img image.Image, filename string, opts ...EncodeOption) (err error) {
	f, err := FormatFromFilename(filename)
	if err != nil {
		return err
	}
	file, err := fs.Create(filename)
	if err != nil {
		return err
	}
	err = Encode(file, img, f, opts...)
	errc := file.Close()
	if err == nil {
		err = errc
	}
	return err
}

// orientation is an EXIF flag that specifies the transformation
// that should be applied to image to display it correctly.
type orientation int

const (
	orientationUnspecified = 0
	orientationNormal      = 1
	orientationFlipH       = 2
	orientationRotate180   = 3
	orientationFlipV       = 4
	orientationTranspose   = 5
	orientationRotate270   = 6
	orientationTransverse  = 7
	orientationRotate90    = 8
)

// readOrientation tries to read the orientation EXIF flag from image data in r.
// If the EXIF data block is not found or the orientation flag is not found
// or any other error occures while reading the data, it returns the
// orientationUnspecified (0) value.
func readOrientation(r io.Reader) orientation {
	const (
		markerSOI  = 0xffd8
		markerAPP1 = 0xe1
		markerSOS  = 0xda
		markerEOI  = 0xd9
		exifHeader = "Exif\x00\x00"
		riffStart  = 0x5249 // "RI", the start of a WebP file's RIFF header
	)

	// Check if JPEG SOI marker is present.
	var soi uint16
	if err := binary.Read(r, binary.BigEndian, &soi); err != nil {
		return orientationUnspecified
	}
	if soi == riffStart {
		return readWebPOrientation(r)
	}
	if soi != markerSOI {
		return orientationUnspecified // Missing JPEG SOI marker.
	}

	// Find the EXIF APP1 segment before the first scan.
	var marker [2]byte
	for {
		if _, err := io.ReadFull(r, marker[:]); err != nil || marker[0] != 0xff {
			return orientationUnspecified
		}
		for marker[1] == 0xff { // Skip fill bytes.
			if _, err := io.ReadFull(r, marker[1:]); err != nil {
				return orientationUnspecified
			}
		}
		if marker[1] == markerSOS || marker[1] == markerEOI {
			return orientationUnspecified
		}
		var size uint16
		if err := binary.Read(r, binary.BigEndian, &size); err != nil || size < 2 {
			return orientationUnspecified // Invalid block size.
		}
		remaining := int64(size - 2)
		if marker[1] == markerAPP1 && remaining >= int64(len(exifHeader)) {
			var header [len(exifHeader)]byte
			if _, err := io.ReadFull(r, header[:]); err != nil {
				return orientationUnspecified
			}
			remaining -= int64(len(header))
			if string(header[:]) == exifHeader {
				return readTIFFOrientation(io.LimitReader(r, remaining))
			}
		}
		if _, err := io.CopyN(io.Discard, r, remaining); err != nil {
			return orientationUnspecified
		}
	}
}

// readWebPOrientation reads the orientation from the EXIF chunk of a WebP file whose first two bytes are already read.
func readWebPOrientation(r io.Reader) orientation {
	const exifFlag = 0x08 // VP8X flag: the file has an EXIF chunk.

	var head [10]byte
	if _, err := io.ReadFull(r, head[:]); err != nil || string(head[:2]) != "FF" || string(head[6:]) != "WEBP" {
		return orientationUnspecified
	}
	// Never read past the RIFF container, whatever its chunks claim.
	r = io.LimitReader(r, int64(binary.LittleEndian.Uint32(head[2:6]))-4)
	for first := true; ; first = false {
		var chunk [8]byte
		if _, err := io.ReadFull(r, chunk[:]); err != nil {
			return orientationUnspecified
		}
		size := int64(binary.LittleEndian.Uint32(chunk[4:]))
		switch {
		case first:
			// Only the extended format, which starts with VP8X, can carry EXIF, and it flags whether it does.
			var flags [1]byte
			if string(chunk[:4]) != "VP8X" || size < 1 {
				return orientationUnspecified
			}
			if _, err := io.ReadFull(r, flags[:]); err != nil || flags[0]&exifFlag == 0 {
				return orientationUnspecified
			}
			if _, err := io.CopyN(io.Discard, r, size+size&1-1); err != nil {
				return orientationUnspecified
			}
		case string(chunk[:4]) == "EXIF":
			// The chunk holds TIFF data, which some writers prefix with the JPEG APP1 "Exif\x00\x00" header.
			exif := io.LimitReader(r, size)
			var prefix [6]byte
			if _, err := io.ReadFull(exif, prefix[:]); err != nil {
				return orientationUnspecified
			}
			if string(prefix[:]) != "Exif\x00\x00" {
				exif = io.MultiReader(bytes.NewReader(prefix[:]), exif)
			}
			return readTIFFOrientation(exif)
		default:
			if _, err := io.CopyN(io.Discard, r, size+size&1); err != nil {
				return orientationUnspecified
			}
		}
	}
}

// readTIFFOrientation reads the orientation tag from EXIF data in TIFF form, starting at its byte order mark.
func readTIFFOrientation(r io.Reader) orientation {
	const (
		byteOrderBE    = 0x4d4d
		byteOrderLE    = 0x4949
		orientationTag = 0x0112
	)

	// Read byte order information.
	var (
		byteOrderTag uint16
		byteOrder    binary.ByteOrder
	)
	if err := binary.Read(r, binary.BigEndian, &byteOrderTag); err != nil {
		return orientationUnspecified
	}
	switch byteOrderTag {
	case byteOrderBE:
		byteOrder = binary.BigEndian
	case byteOrderLE:
		byteOrder = binary.LittleEndian
	default:
		return orientationUnspecified // Invalid byte order flag.
	}
	if _, err := io.CopyN(io.Discard, r, 2); err != nil {
		return orientationUnspecified
	}

	// Skip the EXIF offset.
	var offset uint32
	if err := binary.Read(r, byteOrder, &offset); err != nil {
		return orientationUnspecified
	}
	if offset < 8 {
		return orientationUnspecified // Invalid offset value.
	}
	if _, err := io.CopyN(io.Discard, r, int64(offset-8)); err != nil {
		return orientationUnspecified
	}

	// Read the number of tags.
	var numTags uint16
	if err := binary.Read(r, byteOrder, &numTags); err != nil {
		return orientationUnspecified
	}

	// Find the orientation tag.
	for range numTags {
		var tag uint16
		if err := binary.Read(r, byteOrder, &tag); err != nil {
			return orientationUnspecified
		}
		if tag != orientationTag {
			if _, err := io.CopyN(io.Discard, r, 10); err != nil {
				return orientationUnspecified
			}
			continue
		}
		var entry [6]byte
		if _, err := io.ReadFull(r, entry[:]); err != nil || byteOrder.Uint32(entry[2:]) != 1 {
			return orientationUnspecified
		}
		var val uint32
		switch byteOrder.Uint16(entry[:2]) {
		case 3: // SHORT
			var short uint16
			if err := binary.Read(r, byteOrder, &short); err != nil {
				return orientationUnspecified
			}
			val = uint32(short)
		case 4: // LONG
			if err := binary.Read(r, byteOrder, &val); err != nil {
				return orientationUnspecified
			}
		default:
			return orientationUnspecified
		}
		if val < 1 || val > 8 {
			return orientationUnspecified // Invalid tag value.
		}
		return orientation(val)
	}
	return orientationUnspecified // Missing orientation tag.
}

// fixOrientation applies a transform to img corresponding to the given orientation flag.
func fixOrientation(img image.Image, o orientation) image.Image {
	switch o {
	case orientationNormal:
	case orientationFlipH:
		img = FlipH(img)
	case orientationFlipV:
		img = FlipV(img)
	case orientationRotate90:
		img = Rotate90(img)
	case orientationRotate180:
		img = Rotate180(img)
	case orientationRotate270:
		img = Rotate270(img)
	case orientationTranspose:
		img = Transpose(img)
	case orientationTransverse:
		img = Transverse(img)
	}
	return img
}

// premultiplyMaxPixels caps the full RGBA copy JPEG encoding makes of a translucent NRGBA (64 MiB).
const premultiplyMaxPixels = 1 << 24

// premultiplied converts img with color.NRGBA's own RGBA arithmetic, so jpeg.Encode takes its RGBA fast path
// instead of calling At per pixel, and encodes the same bytes.
func premultiplied(img *image.NRGBA) *image.RGBA {
	dst := image.NewRGBA(img.Rect)
	w4 := img.Rect.Dx() * 4
	parallel(0, img.Rect.Dy(), func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			s := img.Pix[y*img.Stride : y*img.Stride+w4]
			d := dst.Pix[y*dst.Stride : y*dst.Stride+w4]
			for i := 0; i < w4; i += 4 {
				a := uint32(s[i+3])
				for c := i; c < i+3; c++ {
					v := uint32(s[c])
					v |= v << 8
					d[c] = uint8(v * a / 0xff >> 8)
				}
				d[i+3] = s[i+3]
			}
		}
	})
	return dst
}
