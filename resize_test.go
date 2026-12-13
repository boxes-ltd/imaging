package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/color/palette"
	"math"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"sync/atomic"
	"testing"
)

func TestResize(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"Resize 2x2 1x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			1, 1,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x55, 0x55, 0x55, 0xc0},
			},
		},
		{
			"Resize 2x2 1x2 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			1, 2,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 2),
				Stride: 1 * 4,
				Pix: []uint8{
					0xff, 0x00, 0x00, 0x80,
					0x00, 0x80, 0x80, 0xff,
				},
			},
		},
		{
			"Resize 2x2 2x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			2, 1,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0xff, 0x00, 0x80, 0x80, 0x00, 0x80, 0xff,
				},
			},
		},
		{
			"Resize 2x2 2x2 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			2, 2,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 2),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
		},
		{
			"Resize 3x1 1x1 nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 2, 0),
				Stride: 3 * 4,
				Pix: []uint8{
					0xff, 0x00, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			1, 1,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x00, 0xff, 0x00, 0xff},
			},
		},
		{
			"Resize 2x2 0x4 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			0, 4,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 4, 4),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff,
					0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
		},
		{
			"Resize 2x2 4x0 linear",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			4, 0,
			Linear,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 4, 4),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0x40, 0xff, 0x00, 0x00, 0xbf, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0x40, 0x6e, 0x6d, 0x25, 0x70, 0xb0, 0x14, 0x3b, 0xcf, 0xbf, 0x00, 0x40, 0xff,
					0x00, 0xff, 0x00, 0xbf, 0x14, 0xb0, 0x3b, 0xcf, 0x33, 0x33, 0x99, 0xef, 0x40, 0x00, 0xbf, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0xbf, 0x40, 0xff, 0x00, 0x40, 0xbf, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
		},
		{
			"Resize 0x0 1x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, -1, -1),
				Stride: 0,
				Pix:    []uint8{},
			},
			1, 1,
			Box,
			&image.NRGBA{},
		},
		{
			"Resize 2x2 0x0 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			0, 0,
			Box,
			&image.NRGBA{},
		},
		{
			"Resize 2x2 -1x0 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			-1, 0,
			Box,
			&image.NRGBA{},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Resize(tc.src, tc.w, tc.h, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

// TestResizeNearestSamples checks every output pixel is the source pixel under its centre, on each path.
func TestResizeNearestSamples(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(4))
	r := image.Rect(-2, 3, 11, 9)
	nrgba := image.NewNRGBA(r)
	opaque := image.NewRGBA(r)
	for i := range nrgba.Pix {
		nrgba.Pix[i] = uint8(i*7 + 1)
		opaque.Pix[i] = uint8(i*5 + 3)
		if i%4 == 3 {
			opaque.Pix[i] = 255
		}
	}
	ycc := image.NewYCbCr(r, image.YCbCrSubsampleRatio420)
	for i := range ycc.Y {
		ycc.Y[i] = uint8(i * 11)
	}
	for i := range ycc.Cb {
		ycc.Cb[i] = uint8(i*13 + 40)
		ycc.Cr[i] = uint8(255 - i*9)
	}
	sub := image.Rect(0, 4, 9, 8)
	sizes := [][2]int{{5, 3}, {4, 600}, {40, 2}, {29, 611}}
	for _, img := range []image.Image{nrgba, opaque, ycc, nrgba.SubImage(sub), opaque.SubImage(sub)} {
		want := Clone(img)
		b := img.Bounds()
		for _, size := range sizes {
			w, h := size[0], size[1]
			got := Resize(img, w, h, NearestNeighbor)
			dx := float64(b.Dx()) / float64(w)
			dy := float64(b.Dy()) / float64(h)
			for y := range h {
				for x := range w {
					sx, sy := int((float64(x)+0.5)*dx), int((float64(y)+0.5)*dy)
					g, wp := got.Pix[got.PixOffset(x, y):][:4], want.Pix[want.PixOffset(sx, sy):][:4]
					if !bytes.Equal(g, wp) {
						t.Fatalf("%T to %dx%d: (%d, %d) = %v, want (%d, %d) = %v", img, w, h, x, y, g, sx, sy, wp)
					}
				}
			}
		}
	}
}

func TestResizeVerticalRGBA(t *testing.T) {
	img := image.NewRGBA(image.Rect(-3, -1, 14, 22))
	for i := 0; i < len(img.Pix); i += 4 {
		a := uint8(i * 37)
		for c := range 3 {
			img.Pix[i+c] = uint8(int(a) * ((i + c*85) % 256) / 255)
		}
		img.Pix[i+3] = a
	}
	sub := img.SubImage(image.Rect(2, 1, 11, 20))
	want := Clone(sub)
	for _, f := range []ResampleFilter{Box, Linear, CatmullRom, Lanczos} {
		for _, h := range []int{7, 19 * 3} {
			if got, w := Resize(sub, 9, h, f), Resize(want, 9, h, f); !bytes.Equal(got.Pix, w.Pix) {
				t.Fatalf("height %d: RGBA SubImage differs from its NRGBA clone", h)
			}
		}
	}
}

func TestUnpremultiply(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 256, 256))
	for a := range 256 {
		for c := range 256 {
			copy(img.Pix[img.PixOffset(c, a):], []uint8{uint8(c), uint8(c), uint8(c), uint8(a)})
		}
	}
	s := newScanner(img)
	row := make([]uint8, 256*4)
	for a := range 256 {
		s.scan(0, a, 256, a+1, row)
		for c := range 256 {
			if got := uint8(uint64(c) * unpremultiply[a] >> 32); got != row[c*4] {
				t.Fatalf("c=%d a=%d: got %d, scanner %d", c, a, got, row[c*4])
			}
		}
	}
}

func TestResampleFilters(t *testing.T) {
	for _, filter := range []ResampleFilter{
		NearestNeighbor,
		Box,
		Linear,
		Hermite,
		MitchellNetravali,
		CatmullRom,
		BSpline,
		Gaussian,
		Lanczos,
		Hann,
		Hamming,
		Blackman,
		Bartlett,
		Welch,
		Cosine,
	} {
		t.Run("", func(t *testing.T) {
			src := image.NewNRGBA(image.Rect(-1, -1, 2, 3))
			got := Resize(src, 5, 6, filter)
			want := image.NewNRGBA(image.Rect(0, 0, 5, 6))
			if !compareNRGBA(got, want, 0) {
				t.Fatalf("got result %#v want %#v", got, want)
			}
			if filter.Kernel != nil {
				if x := filter.Kernel(filter.Support + 0.0001); x != 0 {
					t.Fatalf("got kernel value %f want 0", x)
				}
			}
		})
	}
}

func TestResizeGolden(t *testing.T) {
	for name, filter := range map[string]ResampleFilter{
		"out_resize_nearest.png": NearestNeighbor,
		"out_resize_linear.png":  Linear,
		"out_resize_catrom.png":  CatmullRom,
		"out_resize_lanczos.png": Lanczos,
	} {
		got := Resize(testdataBranchesPNG, 150, 0, filter)
		want, err := Open("testdata/" + name)
		if err != nil {
			t.Fatalf("failed to open image: %v", err)
		}
		if !compareNRGBAGolden(got, toNRGBA(want)) {
			t.Fatalf("resulting image differs from golden: %s", name)
		}
	}
}

func TestFit(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"Fit 2x2 1x10 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			1, 10,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x55, 0x55, 0x55, 0xc0},
			},
		},
		{
			"Fit 2x2 10x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			10, 1,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x55, 0x55, 0x55, 0xc0},
			},
		},
		{
			"Fit 2x2 10x10 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			10, 10,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 2),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
		},
		{
			"Fit 0x0 1x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, -1, -1),
				Stride: 0,
				Pix:    []uint8{},
			},
			1, 1,
			Box,
			&image.NRGBA{},
		},
		{
			"Fit 2x2 0x0 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			0, 0,
			Box,
			&image.NRGBA{},
		},
		{
			"Fit 2x2 -1x0 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 1),
				Stride: 2 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
				},
			},
			-1, 0,
			Box,
			&image.NRGBA{},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Fit(tc.src, tc.w, tc.h, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestFitGolden(t *testing.T) {
	got := Fit(testdataBranchesPNG, 150, 150, Box)
	name := filepath.Join("testdata", "out_fit.png")
	want, err := Open(name)
	if err != nil {
		t.Fatalf("failed to open image: %v", err)
	}
	if !compareNRGBAGolden(got, toNRGBA(want)) {
		t.Fatalf("resulting image differs from golden: %s", name)
	}
}

func TestFill(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		a    Anchor
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"Fill 4x4 4x4 TopRight Box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			4, 4,
			TopRight,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 4, 4),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
		{
			"Fill 4x4 0x4 Left Box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			0, 4,
			Left,
			Box,
			&image.NRGBA{},
		},
		{
			"Fill 0x0 4x4 Right Box",
			&image.NRGBA{},
			4, 4,
			Right,
			Box,
			&image.NRGBA{},
		},
		{
			"Fill 100x200 20x10 Center Linear",
			image.NewRGBA(image.Rect(0, 0, 100, 200)),
			20, 10,
			Center,
			Linear,
			image.NewNRGBA(image.Rect(0, 0, 20, 10)),
		},
		{
			"Fill 10x20 20x10 Center Linear",
			image.NewRGBA(image.Rect(0, 0, 10, 20)),
			20, 10,
			Center,
			Linear,
			image.NewNRGBA(image.Rect(0, 0, 20, 10)),
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Fill(tc.src, tc.w, tc.h, tc.a, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestFillGolden(t *testing.T) {
	anchorPoints := map[string]Anchor{
		"left":   Left,
		"center": Center,
		"right":  Right,
	}
	for apName, ap := range anchorPoints {
		got := Fill(testdataBranchesPNG, 150, 150, ap, Box)
		name := filepath.Join("testdata", "out_fill_"+apName+".png")
		want, err := Open(name)
		if err != nil {
			t.Fatalf("failed to open image: %v", err)
		}
		if !compareNRGBAGolden(got, toNRGBA(want)) {
			t.Fatalf("resulting image differs from golden: %s", name)
		}
	}
}

func TestResizeAndCrop(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		a    Anchor
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"resizeAndCrop 4x4 2x2 Center Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			2, 2,
			Center,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 2),
				Stride: 2 * 4,
				Pix: []uint8{
					0x14, 0x15, 0x16, 0x17, 0x1c, 0x1d, 0x1e, 0x1f,
					0x34, 0x35, 0x36, 0x37, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
		{
			"resizeAndCrop 4x4 1x4 TopLeft Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			1, 4,
			TopLeft,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 4),
				Stride: 1 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03,
					0x10, 0x11, 0x12, 0x13,
					0x20, 0x21, 0x22, 0x23,
					0x30, 0x31, 0x32, 0x33,
				},
			},
		},
		{
			"resizeAndCrop 4x4 8x2 Bottom Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			8, 2,
			Bottom,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 8, 2),
				Stride: 8 * 4,
				Pix: []uint8{
					0x30, 0x31, 0x32, 0x33, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
					0x38, 0x39, 0x3a, 0x3b, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x3c, 0x3d, 0x3e, 0x3f,
					0x30, 0x31, 0x32, 0x33, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
					0x38, 0x39, 0x3a, 0x3b, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
		{
			"resizeAndCrop 4x4 2x8 Top Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			2, 8,
			Top,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 8),
				Stride: 2 * 4,
				Pix: []uint8{
					0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b,
					0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b,
					0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b,
					0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b,
					0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b,
					0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b,
					0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b,
					0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b,
				},
			},
		},
		{
			"resizeAndCrop 4x4 4x4 TopRight Box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			4, 4,
			TopRight,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 4, 4),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := resizeAndCrop(tc.src, tc.w, tc.h, tc.a, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestCropAndResize(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		a    Anchor
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"cropAndResize 4x4 2x2 Center Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			2, 2,
			Center,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 2),
				Stride: 2 * 4,
				Pix: []uint8{
					0x14, 0x15, 0x16, 0x17, 0x1c, 0x1d, 0x1e, 0x1f,
					0x34, 0x35, 0x36, 0x37, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
		{
			"cropAndResize 4x4 1x4 TopLeft Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			1, 4,
			TopLeft,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 4),
				Stride: 1 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03,
					0x10, 0x11, 0x12, 0x13,
					0x20, 0x21, 0x22, 0x23,
					0x30, 0x31, 0x32, 0x33,
				},
			},
		},
		{
			"cropAndResize 4x4 8x2 Bottom Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			8, 2,
			Bottom,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 8, 2),
				Stride: 8 * 4,
				Pix: []uint8{
					0x30, 0x31, 0x32, 0x33, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
					0x38, 0x39, 0x3a, 0x3b, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x3c, 0x3d, 0x3e, 0x3f,
					0x30, 0x31, 0x32, 0x33, 0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
					0x38, 0x39, 0x3a, 0x3b, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
		{
			"cropAndResize 4x4 2x8 Top Nearest",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			2, 8,
			Top,
			NearestNeighbor,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 8),
				Stride: 2 * 4,
				Pix: []uint8{
					0x04, 0x05, 0x06, 0x07, 0x04, 0x05, 0x06, 0x07,
					0x04, 0x05, 0x06, 0x07, 0x04, 0x05, 0x06, 0x07,
					0x14, 0x15, 0x16, 0x17, 0x14, 0x15, 0x16, 0x17,
					0x14, 0x15, 0x16, 0x17, 0x14, 0x15, 0x16, 0x17,
					0x24, 0x25, 0x26, 0x27, 0x24, 0x25, 0x26, 0x27,
					0x24, 0x25, 0x26, 0x27, 0x24, 0x25, 0x26, 0x27,
					0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
					0x34, 0x35, 0x36, 0x37, 0x34, 0x35, 0x36, 0x37,
				},
			},
		},
		{
			"cropAndResize 4x4 4x4 TopRight Box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 3, 3),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
			4, 4,
			TopRight,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 4, 4),
				Stride: 4 * 4,
				Pix: []uint8{
					0x00, 0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f,
					0x10, 0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18, 0x19, 0x1a, 0x1b, 0x1c, 0x1d, 0x1e, 0x1f,
					0x20, 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x29, 0x2a, 0x2b, 0x2c, 0x2d, 0x2e, 0x2f,
					0x30, 0x31, 0x32, 0x33, 0x34, 0x35, 0x36, 0x37, 0x38, 0x39, 0x3a, 0x3b, 0x3c, 0x3d, 0x3e, 0x3f,
				},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := cropAndResize(tc.src, tc.w, tc.h, tc.a, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func TestThumbnail(t *testing.T) {
	testCases := []struct {
		name string
		src  image.Image
		w, h int
		f    ResampleFilter
		want *image.NRGBA
	}{
		{
			"Thumbnail 6x2 1x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 5, 1),
				Stride: 6 * 4,
				Pix: []uint8{
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00, 0x00, 0x00, 0x00,
					0xff, 0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0x00, 0xff, 0x00, 0xff,
					0x00, 0x00, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
				},
			},
			1, 1,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x55, 0x55, 0x55, 0xc0},
			},
		},
		{
			"Thumbnail 2x6 1x1 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 1, 5),
				Stride: 2 * 4,
				Pix: []uint8{
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0x00, 0x00, 0x00, 0x00, 0xff, 0x00, 0x00, 0xff,
					0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0xff, 0xff,
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
					0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff,
				},
			},
			1, 1,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 1, 1),
				Stride: 1 * 4,
				Pix:    []uint8{0x55, 0x55, 0x55, 0xc0},
			},
		},
		{
			"Thumbnail 1x3 2x2 box",
			&image.NRGBA{
				Rect:   image.Rect(-1, -1, 0, 2),
				Stride: 1 * 4,
				Pix: []uint8{
					0x00, 0x00, 0x00, 0x00,
					0xff, 0x00, 0x00, 0xff,
					0xff, 0xff, 0xff, 0xff,
				},
			},
			2, 2,
			Box,
			&image.NRGBA{
				Rect:   image.Rect(0, 0, 2, 2),
				Stride: 2 * 4,
				Pix: []uint8{
					0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff,
					0xff, 0x00, 0x00, 0xff, 0xff, 0x00, 0x00, 0xff,
				},
			},
		},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			got := Thumbnail(tc.src, tc.w, tc.h, tc.f)
			if !compareNRGBA(got, tc.want, 0) {
				t.Fatalf("got result %#v want %#v", got, tc.want)
			}
		})
	}
}

func BenchmarkResize(b *testing.B) {
	for _, dir := range []string{"Down", "Up"} {
		for _, filter := range []string{"NearestNeighbor", "Linear", "CatmullRom", "Lanczos"} {
			for _, format := range []string{"JPEG", "PNG"} {
				var size int
				switch dir {
				case "Down":
					size = 100
				case "Up":
					size = 1000
				}

				var f ResampleFilter
				switch filter {
				case "NearestNeighbor":
					f = NearestNeighbor
				case "Linear":
					f = Linear
				case "CatmullRom":
					f = CatmullRom
				case "Lanczos":
					f = Lanczos
				}

				var img image.Image
				switch format {
				case "JPEG":
					img = testdataBranchesJPG
				case "PNG":
					img = testdataBranchesPNG
				}

				b.Run(fmt.Sprintf("%s %s %s", dir, filter, format), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						Resize(img, size, size, f)
					}
				})
			}
		}
	}
}

func BenchmarkFill(b *testing.B) {
	for _, dir := range []string{"Vertical", "Horizontal"} {
		for _, filter := range []string{"NearestNeighbor", "Linear", "CatmullRom", "Lanczos"} {
			for _, format := range []string{"JPEG", "PNG"} {
				var width, height int
				switch dir {
				case "Vertical":
					width = 100
					height = 1000
				case "Horizontal":
					width = 1000
					height = 100
				}

				var f ResampleFilter
				switch filter {
				case "NearestNeighbor":
					f = NearestNeighbor
				case "Linear":
					f = Linear
				case "CatmullRom":
					f = CatmullRom
				case "Lanczos":
					f = Lanczos
				}

				var img image.Image
				switch format {
				case "JPEG":
					img = testdataBranchesJPG
				case "PNG":
					img = testdataBranchesPNG
				}

				b.Run(fmt.Sprintf("%s %s %s", dir, filter, format), func(b *testing.B) {
					b.ReportAllocs()
					for b.Loop() {
						Fill(img, width, height, Center, f)
					}
				})
			}
		}
	}
}

// allocated reports the bytes f allocates.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestFillThinSourceMemory checks Fill and Thumbnail allocate in proportion to the output for a thin source under
// 100px, not to the image covering the target that the whole source is resized to.
func TestFillThinSourceMemory(t *testing.T) {
	const limit = 16 << 20
	for _, c := range []struct {
		name string
		fn   func()
	}{
		{"Fill 99x1 to 1x1000", func() { Fill(image.NewNRGBA(image.Rect(0, 0, 99, 1)), 1, 1000, Center, Linear) }},
		{"Thumbnail 1x99 to 1000x1000", func() { Thumbnail(image.NewNRGBA(image.Rect(0, 0, 1, 99)), 1000, 1000, Lanczos) }},
		{"Thumbnail 1x99 to 1000x1000, nearest", func() {
			Thumbnail(image.NewNRGBA(image.Rect(0, 0, 1, 99)), 1000, 1000, NearestNeighbor)
		}},
		{"Thumbnail 1x100000 to 1000x1000", func() {
			Thumbnail(image.NewNRGBA(image.Rect(0, 0, 1, 100000)), 1000, 1000, Linear)
		}},
		{"Thumbnail 100000x1 to 1000x1000", func() {
			Thumbnail(image.NewNRGBA(image.Rect(0, 0, 100000, 1)), 1000, 1000, Linear)
		}},
	} {
		if n := allocated(c.fn); n > limit {
			t.Errorf("%s: allocated %d MB, want under %d MB", c.name, n>>20, limit>>20)
		}
	}
}

// TestResizeWideFilterMemory checks a filter reaching past the source, however far, allocates no more weights than
// the source has pixels, and gives the same pixels as one that just covers it.
// peakHeap returns the most heap f held at once above what was live before, sampled while it runs.
func peakHeap(f func()) uint64 {
	defer debug.SetGCPercent(debug.SetGCPercent(10))
	runtime.GC()
	sample := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(sample)
	base := sample[0].Value.Uint64()
	var peak atomic.Uint64
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		for {
			select {
			case <-done:
				return
			default:
			}
			metrics.Read(s)
			if v := s[0].Value.Uint64(); v > peak.Load() {
				peak.Store(v)
			}
			runtime.Gosched()
		}
	}()
	f()
	close(done)
	<-stopped
	return max(peak.Load(), base) - base
}

func TestResizeThinSourceMemory(t *testing.T) {
	tallGray := image.NewGray(image.Rect(0, 0, 1, 2_000_000))
	tallNRGBA := image.NewNRGBA(image.Rect(0, 0, 1, 2_000_000))
	wideGray := image.NewGray(image.Rect(0, 0, 2_000_000, 1))
	widerGray := image.NewGray(image.Rect(0, 0, 8_000_000, 1))
	for _, c := range []struct {
		name  string
		fn    func()
		limit uint64
		peak  bool
	}{
		{"Fit 1x2000000 Gray to 800x600", func() { Fit(tallGray, 800, 600, Lanczos) }, 32 << 20, true},
		{"Fit 1x2000000 NRGBA to 800x600", func() { Fit(tallNRGBA, 800, 600, Lanczos) }, 32 << 20, true},
		{"Resize 2000000x1 Gray to 800x600", func() { Resize(wideGray, 800, 600, Lanczos) }, 32 << 20, true},
		{"Fit 2000000x1 Gray to 800x600", func() { Fit(wideGray, 800, 600, Lanczos) }, 32 << 20, true},
		{"Fill 8000000x1 Gray to 800x600", func() { Fill(widerGray, 800, 600, Center, Lanczos) }, 16 << 20, false},
		{"Thumbnail 8000000x1 Gray to 200x200", func() { Thumbnail(widerGray, 200, 200, Lanczos) }, 16 << 20, false},
	} {
		measure, what := allocated, "allocated"
		if c.peak {
			measure, what = peakHeap, "held at peak"
		}
		if n := measure(c.fn); n > c.limit {
			t.Errorf("%s: %s %d MB, want under %d MB", c.name, what, n>>20, c.limit>>20)
		}
	}
}

func TestResizeChunkedWeightsMatch(t *testing.T) {
	seed := uint32(7)
	fill := func(pix []uint8) {
		for i := range pix {
			seed = seed*1664525 + 1013904223
			pix[i] = uint8(seed >> 24)
		}
	}
	nrgba := func(w, h int) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		fill(img.Pix)
		return img
	}
	rgba := image.NewRGBA(image.Rect(0, 0, 31, 17))
	fill(rgba.Pix)
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := rgba.Pix[i+3]
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2] = min(rgba.Pix[i], a), min(rgba.Pix[i+1], a), min(rgba.Pix[i+2], a)
	}
	gray := image.NewGray(image.Rect(0, 0, 23, 41))
	fill(gray.Pix)
	ycc := image.NewYCbCr(image.Rect(-3, -1, 37, 28), image.YCbCrSubsampleRatio420)
	fill(ycc.Y)
	fill(ycc.Cb)
	fill(ycc.Cr)
	sources := []struct {
		name string
		img  image.Image
	}{
		{"NRGBA", nrgba(29, 19)},
		{"NRGBA sub-image", nrgba(60, 60).SubImage(image.Rect(3, 5, 47, 26))},
		{"NRGBA large", nrgba(150, 120)},
		{"RGBA", rgba},
		{"Gray", gray},
		{"YCbCr", ycc.SubImage(image.Rect(-1, 0, 30, 25))},
		{"thin row", nrgba(90, 1)},
		{"thin column", nrgba(1, 90)},
	}
	filters := []ResampleFilter{Box, Lanczos}
	sizes := [][2]int{{1, 1}, {3, 50}, {50, 3}, {7, 11}, {40, 40}}
	type op func(img image.Image, w, h int, f ResampleFilter) *image.NRGBA
	fillAt := func(a Anchor) op {
		return func(img image.Image, w, h int, f ResampleFilter) *image.NRGBA { return Fill(img, w, h, a, f) }
	}
	ops := []struct {
		name string
		fn   op
	}{
		{"Resize", Resize},
		{"Resize width only", func(img image.Image, w, _ int, f ResampleFilter) *image.NRGBA {
			return Resize(img, w, 0, f)
		}},
		{"Fit", Fit},
		{"Fill Center", fillAt(Center)},
		{"Fill TopLeft", fillAt(TopLeft)},
		{"Fill BottomRight", fillAt(BottomRight)},
		{"Thumbnail", Thumbnail},
	}
	defer func(b int, o passOrder) { weightBudget, resizePassOrder = b, o }(weightBudget, resizePassOrder)
	for _, order := range []passOrder{horizontalFirst, verticalFirst} {
		resizePassOrder = order
		for _, src := range sources {
			for _, f := range filters {
				for _, sz := range sizes {
					for _, op := range ops {
						weightBudget = 1 << 20
						want := op.fn(src.img, sz[0], sz[1], f)
						for _, budget := range []int{1, 40} {
							weightBudget = budget
							got := op.fn(src.img, sz[0], sz[1], f)
							if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
								t.Fatalf("order %d, %s %s %dx%d, support %v, budget %d: differs from one chunk",
									order, op.name, src.name, sz[0], sz[1], f.Support, budget)
							}
						}
					}
				}
			}
		}
	}
}

func TestResizeVerticalWindowChunks(t *testing.T) {
	seed := uint32(11)
	fill := func(pix []uint8) {
		for i := range pix {
			seed = seed*1664525 + 1013904223
			pix[i] = uint8(seed >> 24)
		}
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, 9, 40))
	fill(nrgba.Pix)
	rgba := image.NewRGBA(image.Rect(0, 0, 9, 40))
	for i := range rgba.Pix {
		rgba.Pix[i] = nrgba.Pix[i] & 0x7f
		if i%4 == 3 {
			rgba.Pix[i] = 0xff
		}
	}
	gray := image.NewGray(image.Rect(0, 0, 9, 40))
	fill(gray.Pix)
	defer func(b int) { weightBudget = b }(weightBudget)
	for _, src := range []struct {
		name string
		img  image.Image
	}{{"NRGBA", nrgba}, {"RGBA", rgba}, {"Gray", gray}} {
		for _, height := range []int{13, 70} {
			weightBudget = 1 << 20
			full := resizeVertical(src.img, height, 0, height, 0, 9, Lanczos)
			want := full.SubImage(image.Rect(2, 3, 8, height-2)).(*image.NRGBA)
			for _, budget := range []int{1, 1 << 20} {
				weightBudget = budget
				got := resizeVertical(src.img, height, 3, height-2, 2, 8, Lanczos)
				for y := range got.Rect.Dy() {
					g := got.Pix[y*got.Stride : y*got.Stride+got.Rect.Dx()*4]
					w := want.Pix[y*want.Stride : y*want.Stride+want.Rect.Dx()*4]
					if !bytes.Equal(g, w) {
						t.Fatalf("%s to height %d, budget %d: row %d differs", src.name, height, budget, y)
					}
				}
			}
		}
	}
}

func TestResizePassOrderMemory(t *testing.T) {
	tall := image.NewGray(image.Rect(0, 0, 1, 100_000))
	narrow := image.NewNRGBA(image.Rect(0, 0, 16, 4096))
	for _, c := range []struct {
		name string
		fn   func()
	}{
		{"Resize 1x100000 Gray to 800x600", func() { Resize(tall, 800, 600, Lanczos) }},
		{"Resize 16x4096 NRGBA to 4096x16", func() { Resize(narrow, 4096, 16, Lanczos) }},
	} {
		if n := peakHeap(c.fn); n > 16<<20 {
			t.Errorf("%s: held at peak %d MB, want under 16 MB", c.name, n>>20)
		}
	}
}

// resizeReference resizes an opaque image in float64, with no rounding or clamping between the passes.
func resizeReference(src *image.NRGBA, w, h int, f ResampleFilter) []float64 {
	wx := precomputeWeights(w, src.Rect.Dx(), 0, w, f)
	wy := precomputeWeights(h, src.Rect.Dy(), 0, h, f)
	out := make([]float64, w*h*4)
	for y := range h {
		for x := range w {
			for c := range 3 {
				var sum float64
				for j, b := range wy[y].weights {
					row := src.Pix[(wy[y].start+j)*src.Stride:]
					for i, a := range wx[x].weights {
						sum += a * b * float64(row[(wx[x].start+i)*4+c])
					}
				}
				out[(y*w+x)*4+c] = min(max(sum, 0), 255)
			}
			out[(y*w+x)*4+3] = 255
		}
	}
	return out
}

func TestResizeVerticalFirstAccuracy(t *testing.T) {
	seed := uint32(5)
	noise := func(w, h int) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range img.Pix {
			seed = seed*1664525 + 1013904223
			img.Pix[i] = uint8(seed >> 24)
			if i%4 == 3 {
				img.Pix[i] = 0xff
			}
		}
		return img
	}
	// Each widens and shortens, where filtering rows first clamps the widening's overshoot to 8 bits before the
	// shortening can average it away.
	for _, c := range []struct{ sw, sh, w, h int }{{16, 300, 300, 16}, {1, 2000, 400, 30}, {5, 900, 120, 20}} {
		src := noise(c.sw, c.sh)
		if !resizeVerticalFirst(c.sw, c.sh, c.w, c.h, Lanczos) {
			t.Fatalf("%dx%d to %dx%d: filters rows first", c.sw, c.sh, c.w, c.h)
		}
		for _, f := range []ResampleFilter{Box, Linear, CatmullRom, Lanczos} {
			want := resizeReference(src, c.w, c.h, f)
			got := Resize(src, c.w, c.h, f)
			worst := 0.0
			for i := range want {
				worst = max(worst, math.Abs(float64(got.Pix[i])-want[i]))
			}
			if worst > 1.5 {
				t.Errorf("%dx%d to %dx%d, support %v: up to %.2f from the exact result, want at most 1.5",
					c.sw, c.sh, c.w, c.h, f.Support, worst)
			}
		}
	}
}

func TestResizeWideFilterMemory(t *testing.T) {
	src := New(8, 8, color.NRGBA{10, 20, 30, 255})
	src.Pix[0] = 200
	want := Resize(src, 16, 16, ResampleFilter{Support: 100, Kernel: Lanczos.Kernel})
	for _, support := range []float64{1e6, 1e19, math.Inf(1)} {
		wide := ResampleFilter{Support: support, Kernel: Lanczos.Kernel}
		var got *image.NRGBA
		if n := allocated(func() { got = Resize(src, 16, 16, wide) }); n > 16<<20 {
			t.Errorf("Support %g: allocated %d MB, want under 16 MB", support, n>>20)
		}
		if !bytes.Equal(got.Pix, want.Pix) {
			t.Errorf("Support %g: the pixels differ from a filter that just covers the source", support)
		}
	}
}

// TestFillSmallSourceMatchesResizeThenCrop checks Fill on sources under 100px gives exactly the pixels of resizing
// the whole source to cover the target and cropping it at the anchor.
func TestFillSmallSourceMatchesResizeThenCrop(t *testing.T) {
	resizeThenCrop := func(img image.Image, w, h int, anchor Anchor, f ResampleFilter) *image.NRGBA {
		b := img.Bounds()
		var tmp *image.NRGBA
		if float64(b.Dx())/float64(b.Dy()) < float64(w)/float64(h) {
			tmp = Resize(img, w, 0, f)
		} else {
			tmp = Resize(img, 0, h, f)
		}
		return CropAnchor(tmp, w, h, anchor)
	}
	seed := uint32(1)
	fill := func(pix []uint8) {
		for i := range pix {
			seed = seed*1664525 + 1013904223
			pix[i] = uint8(seed >> 24)
		}
	}
	nrgba := func(w, h int) *image.NRGBA {
		img := image.NewNRGBA(image.Rect(0, 0, w, h))
		fill(img.Pix)
		return img
	}
	rgba := image.NewRGBA(image.Rect(0, 0, 6, 9))
	fill(rgba.Pix)
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := rgba.Pix[i+3]
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2] = min(rgba.Pix[i], a), min(rgba.Pix[i+1], a), min(rgba.Pix[i+2], a)
	}
	gray := image.NewGray(image.Rect(0, 0, 11, 3))
	fill(gray.Pix)
	ycc := image.NewYCbCr(image.Rect(-3, -1, 10, 8), image.YCbCrSubsampleRatio420)
	fill(ycc.Y)
	fill(ycc.Cb)
	fill(ycc.Cr)
	pal := image.NewPaletted(image.Rect(0, 0, 5, 8), palette.Plan9)
	fill(pal.Pix)
	sources := []struct {
		name string
		img  image.Image
	}{
		{"NRGBA", nrgba(7, 5)},
		{"NRGBA sub-image", nrgba(20, 20).SubImage(image.Rect(3, 5, 12, 9))},
		{"RGBA", rgba},
		{"Gray", gray},
		{"YCbCr", ycc.SubImage(image.Rect(-1, 0, 8, 7))},
		{"Paletted", pal},
		{"generic", struct{ image.Image }{nrgba(8, 6)}},
		{"thin row", nrgba(40, 1)},
		{"thin column", nrgba(1, 40)},
	}
	anchors := []Anchor{Center, TopLeft, Top, TopRight, Left, Right, BottomLeft, Bottom, BottomRight}
	filters := []struct {
		name string
		f    ResampleFilter
	}{{"Nearest", NearestNeighbor}, {"Box", Box}, {"Linear", Linear}, {"CatmullRom", CatmullRom}, {"Lanczos", Lanczos}}
	sizes := [][2]int{{1, 1}, {1, 7}, {7, 1}, {5, 5}, {9, 4}, {4, 9}, {30, 20}, {13, 57}, {120, 3}, {200, 1}, {1, 200}}
	for _, src := range sources {
		for _, f := range filters {
			for _, a := range anchors {
				for _, s := range sizes {
					got := Fill(src.img, s[0], s[1], a, f.f)
					want := resizeThenCrop(src.img, s[0], s[1], a, f.f)
					if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
						t.Fatalf("%s, %s, anchor %d, %dx%d: Fill differs from resizing the whole source then cropping",
							src.name, f.name, a, s[0], s[1])
					}
				}
			}
		}
	}
}

// TestResizeEveryWindowMatchesCrop checks every window of a few resizes against the crop. Fused multiply-add rounds
// the float and byte rows differently, so this fails on arm64 or GOAMD64=v3 if a window picks its own path.
func TestResizeEveryWindowMatchesCrop(t *testing.T) {
	src := image.NewNRGBA(image.Rect(2, 3, 11, 10))
	seed := uint32(7)
	for i := range src.Pix {
		seed = seed*1664525 + 1013904223
		src.Pix[i] = uint8(int(seed>>8) % 256)
	}
	filters := []ResampleFilter{Linear, CatmullRom, Lanczos}
	for _, s := range [][2]int{{40, 2}, {2, 40}, {14, 12}} {
		for fi, f := range filters {
			full := Resize(src, s[0], s[1], f)
			for y0 := range s[1] {
				for y1 := y0 + 1; y1 <= s[1]; y1++ {
					for x0 := range s[0] {
						for x1 := x0 + 1; x1 <= s[0]; x1++ {
							win := image.Rect(x0, y0, x1, y1)
							got := resizeWindow(src, s[0], s[1], win, f)
							if want := Crop(full, win); !bytes.Equal(got.Pix, want.Pix) {
								t.Fatalf("%dx%d, filter %d, window %v: differs from the crop", s[0], s[1], fi, win)
							}
						}
					}
				}
			}
		}
	}
}

// TestResizeWindowMatchesCrop checks resizeWindow gives exactly the pixels of cropping the full resize, for windows
// anywhere in it, in every resize path: same size, nearest, horizontal, vertical and both.
func TestResizeWindowMatchesCrop(t *testing.T) {
	seed := uint32(7)
	next := func(n int) int {
		seed = seed*1664525 + 1013904223
		return int(seed>>8) % n
	}
	src := image.NewNRGBA(image.Rect(2, 3, 11, 10))
	for i := range src.Pix {
		src.Pix[i] = uint8(next(256))
	}
	rgba := image.NewRGBA(image.Rect(0, 0, 9, 7))
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := uint8(next(256))
		rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3] = a/2, a/3, a, a
	}
	sources := []image.Image{src, rgba, struct{ image.Image }{src}}
	sizes := [][2]int{{9, 7}, {9, 12}, {14, 7}, {14, 12}, {4, 3}, {9, 3}, {5, 7}, {40, 2}, {2, 40}}
	filters := []ResampleFilter{NearestNeighbor, Linear, Lanczos}
	defer func(o passOrder) { resizePassOrder = o }(resizePassOrder)
	for _, order := range []passOrder{autoPassOrder, horizontalFirst, verticalFirst} {
		resizePassOrder = order
		for si, img := range sources {
			for _, s := range sizes {
				for fi, f := range filters {
					full := Resize(img, s[0], s[1], f)
					for range 12 {
						x0, y0 := next(s[0]), next(s[1])
						win := image.Rect(x0, y0, x0+1+next(s[0]-x0), y0+1+next(s[1]-y0))
						got := resizeWindow(img, s[0], s[1], win, f)
						if want := Crop(full, win); got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
							t.Fatalf("order %d, source %d, %dx%d, filter %d, window %v: differs from the crop",
								order, si, s[0], s[1], fi, win)
						}
					}
				}
			}
		}
	}
}

// TestResizeEmptyWeightsGiveTransparent checks a kernel that is zero everywhere gives a transparent image of the right
// size in every pass, chunked or not, and that a NaN Support, whose weights depend on the platform, doesn't panic.
func TestResizeEmptyWeightsGiveTransparent(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	for i := range src.Pix {
		src.Pix[i] = 0xff
	}
	zero := ResampleFilter{Support: 1, Kernel: func(float64) float64 { return 0 }}
	nan := ResampleFilter{Support: math.NaN(), Kernel: Lanczos.Kernel}
	defer func(b int) { weightBudget = b }(weightBudget)
	for _, budget := range []int{1 << 20, 4} {
		weightBudget = budget
		for _, f := range []ResampleFilter{zero, nan} {
			results := map[string]*image.NRGBA{
				"Resize 8x8":    Resize(src, 8, 8, f),
				"Resize 2x2":    Resize(src, 2, 2, f),
				"Resize 8x2":    Resize(src, 8, 2, f),
				"Fit 2x3":       Fit(src, 2, 3, f),
				"Fill 3x7":      Fill(src, 3, 7, Center, f),
				"Thumbnail 3x2": Thumbnail(src, 3, 2, f),
				"Resize 300x1":  Resize(src, 300, 1, f),
				"Fill 300000x1": Fill(src, 300000, 1, Top, f),
			}
			for name, got := range results {
				if got.Rect.Empty() {
					t.Fatalf("budget %d, support %v, %s: got an empty image", budget, f.Support, name)
				}
				if f.Support == zero.Support && !bytes.Equal(got.Pix, make([]uint8, len(got.Pix))) {
					t.Fatalf("budget %d, %s: got %v, want a transparent image", budget, name, got.Rect)
				}
			}
		}
	}
}

// TestResizeFiltersEachRowOnce checks that chunking the vertical weights doesn't run the horizontal pass again over the
// rows that neighbouring chunks share: the kernel is called as often with one-row chunks as with a single chunk, apart
// from the calls floatRows may spend counting the taps of a chunked horizontal pass.
func TestResizeFiltersEachRowOnce(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 10, 3000))
	for i := range src.Pix {
		src.Pix[i] = uint8(i * 37)
	}
	calls := 0
	counted := ResampleFilter{Support: Lanczos.Support, Kernel: func(x float64) float64 {
		calls++
		return Lanczos.Kernel(x)
	}}
	defer func(b int) { weightBudget = b }(weightBudget)
	count := func(budget int) (int, *image.NRGBA) {
		weightBudget = budget
		calls = 0
		img := Resize(src, 5, 10, counted)
		return calls, img
	}
	want, wantImg := count(1 << 20)
	got, gotImg := count(4)
	// Finding the rows without the weights trims each output's taps, at most two calls an output, and the float
	// or byte choice may count a few more.
	if got < want || got > want+2*10+4 || !bytes.Equal(gotImg.Pix, wantImg.Pix) {
		t.Fatalf("one-row chunks called the kernel %d times, a single chunk %d", got, want)
	}
}

// TestWeightRowSpanMatchesWeights checks weightRowSpan finds the rows that weightRows finds in the weights themselves.
func TestWeightRowSpanMatchesWeights(t *testing.T) {
	zeroEdges := ResampleFilter{Support: 2, Kernel: func(x float64) float64 {
		if x = math.Abs(x); x < 0.5 || x > 1.5 {
			return 0
		}
		return 1.5 - x
	}}
	zero := ResampleFilter{Support: 1, Kernel: func(float64) float64 { return 0 }}
	filters := []ResampleFilter{Box, Linear, CatmullRom, Lanczos, Gaussian, zeroEdges, zero}
	sizes := []int{1, 2, 3, 7, 16, 33, 100, 257, 1000}
	for fi, f := range filters {
		for _, dst := range sizes {
			for _, src := range sizes {
				for _, w := range [][2]int{{0, dst}, {dst / 3, dst / 2}, {dst - 1, dst}, {0, 1}} {
					r0, r1 := weightRows(precomputeWeights(dst, src, w[0], w[1], f))
					if g0, g1 := weightRowSpan(dst, src, w[0], w[1], f); g0 != r0 || g1 != r1 {
						t.Fatalf("filter %d, %d from %d, outputs %v: got rows [%d, %d), want [%d, %d)", fi, dst, src, w,
							g0, g1, r0, r1)
					}
				}
			}
		}
	}
}

// TestCountTapsMatchesWeights checks countTaps counts exactly the weights precomputeWeights keeps, and that floatRows,
// which decides the float or byte rows for every window of a pass, makes the choice the whole pass's weights give.
func TestCountTapsMatchesWeights(t *testing.T) {
	zeroEdges := ResampleFilter{Support: 2, Kernel: func(x float64) float64 {
		if x = math.Abs(x); x < 0.5 || x > 1.5 {
			return 0
		}
		return 1.5 - x
	}}
	filters := []ResampleFilter{Box, Linear, Hermite, CatmullRom, Lanczos, Gaussian, zeroEdges}
	sizes := []int{1, 2, 3, 7, 10, 16, 33, 100, 257, 600, 1000, 1500, 3001}
	for fi, f := range filters {
		for _, dst := range sizes {
			for _, src := range sizes {
				weights := precomputeWeights(dst, src, 0, dst, f)
				want := tapCount(weights)
				calls := math.MaxInt
				if got, ok := countTaps(dst, src, 0, dst, math.MaxInt, &calls, f); !ok || got != want {
					t.Fatalf("filter %d, %d from %d: counted %d taps, want %d", fi, dst, src, got, want)
				}
				for _, w := range [][2]int{{0, 0}, {0, dst}, {dst / 3, dst / 2}, {dst - 1, dst}} {
					known := tapCount(weights[w[0]:w[1]])
					if got := floatRows(dst, src, w[0], w[1], known, f); got != (want >= 3*src) {
						t.Fatalf("filter %d, %d from %d, known %v: floatRows %v, want %v", fi, dst, src, w, got,
							want >= 3*src)
					}
				}
			}
		}
	}
}

// TestCountTapsExactBudget checks a count finishes with exactly the calls it needs, and not with one fewer.
func TestCountTapsExactBudget(t *testing.T) {
	for fi, f := range []ResampleFilter{Box, Linear, Lanczos} {
		for _, c := range [][2]int{{10, 7}, {7, 10}, {100, 3}, {3, 100}} {
			all := math.MaxInt
			want, _ := countTaps(c[0], c[1], 0, c[0], math.MaxInt, &all, f)
			used := math.MaxInt - all
			calls := used
			if got, ok := countTaps(c[0], c[1], 0, c[0], math.MaxInt, &calls, f); !ok || got != want {
				t.Errorf("filter %d, %d from %d, %d calls: counted %d, %v, want %d, true",
					fi, c[0], c[1], used, got, ok, want)
			}
			calls = used - 1
			if _, ok := countTaps(c[0], c[1], 0, c[0], math.MaxInt, &calls, f); ok {
				t.Errorf("filter %d, %d from %d, %d calls: finished one call short", fi, c[0], c[1], used-1)
			}
		}
	}
}

// TestFloatRowsCallBudget checks floatRows spends at most weightBudget kernel calls beyond the window's own weights,
// even when an infinite Support makes every output reach across the source, and still chooses right far from the limit.
func TestFloatRowsCallBudget(t *testing.T) {
	calls := 0
	counted := func(k func(float64) float64) ResampleFilter {
		return ResampleFilter{Support: math.Inf(1), Kernel: func(x float64) float64 {
			calls++
			return k(x)
		}}
	}
	gauss := counted(func(x float64) float64 { return math.Exp(-x * x) })
	// Zero up to far right of each output's centre, so trimming from the left does nearly all the walking.
	rightTail := counted(func(x float64) float64 {
		if x > 4000 {
			return 1
		}
		return 0
	})
	defer func(b int) { weightBudget = b }(weightBudget)
	weightBudget = 1 << 16
	for _, c := range []struct {
		name          string
		filter        ResampleFilter
		width, srcW   int
		k0            int
		checkDecision bool
	}{
		{"sampled", gauss, 320000, 10000, 0, true},
		{"counted", gauss, 400, 10000, 399, true},
		{"right tail", rightTail, 320000, 10000, 0, false},
	} {
		first := precomputeWeights(c.width, c.srcW, c.k0, c.k0+1, c.filter)
		calls = 0
		got := floatRows(c.width, c.srcW, c.k0, c.k0+1, tapCount(first), c.filter)
		if c.checkDecision && !got {
			t.Fatalf("%s: chose byte rows, want float rows", c.name)
		}
		if calls > weightBudget {
			t.Fatalf("%s: called the kernel %d times, want at most %d", c.name, calls, weightBudget)
		}
	}
}

// TestResizeOneChunkKernelCalls checks a resize whose weights fit one chunk calls the kernel only to build them, not
// again to find the rows the vertical pass reads.
func TestResizeOneChunkKernelCalls(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 40, 400))
	calls := 0
	counted := ResampleFilter{Support: Lanczos.Support, Kernel: func(x float64) float64 {
		calls++
		return Lanczos.Kernel(x)
	}}
	precomputeWeights(100, 40, 0, 100, counted)
	precomputeWeights(1000, 400, 0, 1000, counted)
	want := calls
	calls = 0
	Resize(src, 100, 1000, counted)
	if calls != want {
		t.Fatalf("called the kernel %d times, want %d", calls, want)
	}
}

// TestResampleColumnsSplitsColumns checks a chunk with fewer outputs than workers, whose columns are split between
// them, gives the same bytes as one worker.
func TestResampleColumnsSplitsColumns(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(8))
	defer SetMaxProcs(0)
	src := image.NewNRGBA(image.Rect(0, 0, 13, 400))
	for i := range src.Pix {
		src.Pix[i] = uint8(i * 37)
	}
	for _, n := range []int{1, 2, 3, 20} {
		weights := precomputeWeights(n, 400, 0, n, Lanczos)
		for _, premultiplied := range []bool{false, true} {
			var want []uint8
			for _, procs := range []int{1, 3, 8} {
				SetMaxProcs(procs)
				dst := make([]uint8, n*11*4)
				resampleColumns(dst, 11*4, src.Pix, src.Stride, premultiplied, weights, 0, 1, 12)
				if procs == 1 {
					want = dst
				} else if !bytes.Equal(dst, want) {
					t.Fatalf("%d outputs, premultiplied %v, %d workers: differs from one", n, premultiplied, procs)
				}
			}
		}
	}
}
