package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/color/palette"
	"image/draw"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

type benchInput struct {
	name string
	img  image.Image
}

// benchInputs converts the branches test image into the main source types.
var benchInputs = sync.OnceValue(func() []benchInput {
	src := testdataBranchesPNG
	b := src.Bounds()

	nrgba := Clone(src)
	for y := range b.Dy() {
		for x := range b.Dx() {
			nrgba.Pix[y*nrgba.Stride+x*4+3] = uint8(128 + (x+y)%128)
		}
	}
	opaque := Clone(src)

	paletted := image.NewPaletted(b, palette.Plan9)
	draw.Draw(paletted, b, src, b.Min, draw.Src)
	gray := image.NewGray(b)
	draw.Draw(gray, b, src, b.Min, draw.Src)
	cmyk := image.NewCMYK(b)
	draw.Draw(cmyk, b, src, b.Min, draw.Src)

	ycc := testdataBranchesJPG.(*image.YCbCr)
	nycc := &image.NYCbCrA{YCbCr: *ycc, A: make([]uint8, ycc.Rect.Dx()*ycc.Rect.Dy()), AStride: ycc.Rect.Dx()}
	for i := range nycc.A {
		nycc.A[i] = uint8(i)
	}

	return []benchInput{
		{"YCbCr420", testdataBranchesJPG},
		{"RGBAOpaque", src},
		{"NRGBA", nrgba},
		{"NRGBAOpaque", opaque},
		{"Paletted", paletted},
		{"Gray", gray},
		{"CMYK", cmyk},
		{"NYCbCrA", nycc},
	}
})

func benchInputNamed(name string) image.Image {
	for _, in := range benchInputs() {
		if in.name == name {
			return in.img
		}
	}
	panic("no bench input " + name)
}

func BenchmarkScan(b *testing.B) {
	for _, in := range benchInputs() {
		s := newScanner(in.img)
		w, h := s.w, s.h
		b.Run(in.name+"/rows", func(b *testing.B) {
			b.SetBytes(int64(w * h * 4))
			dst := make([]uint8, w*4)
			for b.Loop() {
				for y := range h {
					s.scan(0, y, w, y+1, dst)
				}
			}
		})
		b.Run(in.name+"/cols", func(b *testing.B) {
			b.SetBytes(int64(w * h * 4))
			dst := make([]uint8, h*4)
			for b.Loop() {
				for x := range w {
					s.scan(x, 0, x+1, h, dst)
				}
			}
		})
	}
}

func BenchmarkParallel(b *testing.B) {
	for _, n := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				parallel(0, n, func(q *indices) {
					for _, ok := q.Next(); ok; _, ok = q.Next() {
					}
				})
			}
		})
	}
}

func BenchmarkEncode(b *testing.B) {
	for _, tc := range []struct {
		input  string
		format Format
	}{
		{"NRGBA", JPEG},
		{"NRGBAOpaque", JPEG},
		{"NRGBA", PNG},
	} {
		img := benchInputNamed(tc.input)
		b.Run(tc.format.String()+"/"+tc.input, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if err := Encode(io.Discard, img, tc.format); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkDecode(b *testing.B) {
	for _, tc := range []struct {
		file string
		opts []DecodeOption
		name string
	}{
		{"testdata/branches.jpg", nil, "JPEG"},
		{"testdata/branches.jpg", []DecodeOption{AutoOrientation(true)}, "JPEGAutoOrientation"},
		{"testdata/branches.png", nil, "PNG"},
	} {
		data, err := os.ReadFile(tc.file)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Decode(bytes.NewReader(data), tc.opts...); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
	for _, file := range []string{"testdata/branches.jpg", "testdata/orientation_6.jpg"} {
		b.Run("OpenAutoOrientation/"+filepath.Base(file), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, err := Open(file, AutoOrientation(true)); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// BenchmarkOps runs the main operations on inputs other than the JPEG used by the older benchmarks.
func BenchmarkOps(b *testing.B) {
	edge := [9]float64{-1, -1, -1, -1, 8, -1, -1, -1, -1}
	var k5 [25]float64
	for i := range k5 {
		k5[i] = 1
	}
	ops := []struct {
		name   string
		inputs []string
		fn     func(image.Image) any
	}{
		{"Blur(0.5)", []string{"NRGBA"}, func(img image.Image) any { return Blur(img, 0.5) }},
		{"Blur(3)", []string{"NRGBA"}, func(img image.Image) any { return Blur(img, 3) }},
		{"Blur(10)", []string{"NRGBA"}, func(img image.Image) any { return Blur(img, 10) }},
		{"Sharpen(3)", []string{"NRGBA"}, func(img image.Image) any { return Sharpen(img, 3) }},
		{
			"Convolve3x3",
			[]string{"NRGBA", "RGBAOpaque"},
			func(img image.Image) any { return Convolve3x3(img, edge, nil) },
		},
		{"Convolve5x5", []string{"NRGBA"}, func(img image.Image) any {
			return Convolve5x5(img, k5, &ConvolveOptions{Normalize: true})
		}},
		{"Invert", []string{"NRGBA"}, func(img image.Image) any { return Invert(img) }},
		{"Grayscale", []string{"Paletted"}, func(img image.Image) any { return Grayscale(img) }},
		{"AdjustHue", []string{"NRGBA", "Paletted"}, func(img image.Image) any { return AdjustHue(img, 60) }},
		{"AdjustSaturation", []string{"NRGBA"}, func(img image.Image) any { return AdjustSaturation(img, 30) }},
		{"Histogram", []string{"NRGBA", "Gray"}, func(img image.Image) any { return Histogram(img) }},
		{"ResizeUpLanczos", []string{"NRGBA"}, func(img image.Image) any { return Resize(img, 1000, 0, Lanczos) }},
		{"ResizeDownLanczos", []string{"NRGBA"}, func(img image.Image) any { return Resize(img, 100, 0, Lanczos) }},
		{
			"ResizeUpNearest",
			[]string{"NRGBA"},
			func(img image.Image) any { return Resize(img, 1000, 0, NearestNeighbor) },
		},
		{
			"ResizeDownNearest",
			[]string{"NRGBA"},
			func(img image.Image) any { return Resize(img, 100, 0, NearestNeighbor) },
		},
		{"Fill", []string{"NRGBA"}, func(img image.Image) any { return Fill(img, 200, 200, Center, Lanczos) }},
		{"Rotate90", []string{"NRGBA"}, func(img image.Image) any { return Rotate90(img) }},
		{"Transpose", []string{"NRGBA"}, func(img image.Image) any { return Transpose(img) }},
		{
			"Rotate(30)",
			[]string{"NRGBA", "RGBAOpaque"},
			func(img image.Image) any { return Rotate(img, 30, image.Transparent) },
		},
		{"Clone", []string{"RGBAOpaque", "CMYK", "NYCbCrA"}, func(img image.Image) any { return Clone(img) }},
	}
	for _, op := range ops {
		for _, name := range op.inputs {
			img := benchInputNamed(name)
			b.Run(op.name+"/"+name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					op.fn(img)
				}
			})
		}
	}
}
