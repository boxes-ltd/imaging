package imaging

import (
	"bufio"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"flag"
	"fmt"
	"image"
	"image/color"
	"maps"
	"math"
	"math/rand/v2"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// The -update-pins flag rewrites this platform's pins: testdata/pins.txt on amd64, testdata/pins_arm64.txt on arm64.
var updatePins = flag.Bool("update-pins", false, "rewrite this platform's pins file from the current output")

// pinsFile returns the pins recorded for this build's float rounding, or "" if none are.
func pinsFile() string {
	switch {
	case runtime.GOARCH == "amd64" && !fmaFused():
		return "testdata/pins.txt"
	case runtime.GOARCH == "arm64":
		return "testdata/pins_arm64.txt"
	}
	return ""
}

type pinSource struct {
	name string
	img  image.Image
}

type pinOp struct {
	name string
	fn   func(image.Image) any
}

// pinRect is odd-sized with an odd, negative origin so chroma sharing and offsets are exercised.
var pinRect = image.Rect(-3, -1, 34, 28)

func pinRand() *rand.Rand {
	return rand.New(rand.NewPCG(0x1ea9e, 0x5eed))
}

// pinAlpha mixes transparent, opaque and partial alpha so every scanner branch is hit.
func pinAlpha(r *rand.Rand) uint8 {
	switch r.IntN(4) {
	case 0:
		return 0
	case 1:
		return 0xff
	default:
		return uint8(r.IntN(256))
	}
}

func pinBytes(r *rand.Rand, b []uint8) {
	for i := range b {
		b[i] = uint8(r.Uint32())
	}
}

func pinSources() []pinSource {
	r := pinRand()
	var srcs []pinSource

	for _, ratio := range []image.YCbCrSubsampleRatio{
		image.YCbCrSubsampleRatio444,
		image.YCbCrSubsampleRatio422,
		image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440,
		image.YCbCrSubsampleRatio411,
		image.YCbCrSubsampleRatio410,
	} {
		img := image.NewYCbCr(pinRect, ratio)
		pinBytes(r, img.Y)
		pinBytes(r, img.Cb)
		pinBytes(r, img.Cr)
		srcs = append(srcs, pinSource{"ycbcr" + strings.TrimPrefix(ratio.String(), "YCbCrSubsampleRatio"), img})
	}

	nycc := image.NewNYCbCrA(pinRect, image.YCbCrSubsampleRatio420)
	pinBytes(r, nycc.Y)
	pinBytes(r, nycc.Cb)
	pinBytes(r, nycc.Cr)
	for i := range nycc.A {
		nycc.A[i] = pinAlpha(r)
	}
	srcs = append(srcs, pinSource{"nycbcra420", nycc})

	nrgba := image.NewNRGBA(pinRect)
	for i := 0; i < len(nrgba.Pix); i += 4 {
		pinBytes(r, nrgba.Pix[i:i+3])
		nrgba.Pix[i+3] = pinAlpha(r)
	}
	srcs = append(srcs, pinSource{"nrgba", nrgba})

	rgba := image.NewRGBA(pinRect)
	for i := 0; i < len(rgba.Pix); i += 4 {
		a := pinAlpha(r)
		for c := range 3 {
			rgba.Pix[i+c] = uint8(r.IntN(int(a) + 1))
		}
		rgba.Pix[i+3] = a
	}
	srcs = append(srcs, pinSource{"rgba", rgba})

	opaque := image.NewRGBA(pinRect)
	pinBytes(r, opaque.Pix)
	for i := 3; i < len(opaque.Pix); i += 4 {
		opaque.Pix[i] = 0xff
	}
	srcs = append(srcs, pinSource{"rgbaOpaque", opaque})

	nrgba64 := image.NewNRGBA64(pinRect)
	for i := 0; i < len(nrgba64.Pix); i += 8 {
		pinBytes(r, nrgba64.Pix[i:i+6])
		a := uint16(pinAlpha(r))<<8 | uint16(r.IntN(256))
		binary.BigEndian.PutUint16(nrgba64.Pix[i+6:], a)
	}
	srcs = append(srcs, pinSource{"nrgba64", nrgba64})

	rgba64 := image.NewRGBA64(pinRect)
	for i := 0; i < len(rgba64.Pix); i += 8 {
		a := uint16(pinAlpha(r))<<8 | uint16(r.IntN(256))
		for c := range 3 {
			binary.BigEndian.PutUint16(rgba64.Pix[i+2*c:], uint16(r.IntN(int(a)+1)))
		}
		binary.BigEndian.PutUint16(rgba64.Pix[i+6:], a)
	}
	srcs = append(srcs, pinSource{"rgba64", rgba64})

	gray := image.NewGray(pinRect)
	pinBytes(r, gray.Pix)
	srcs = append(srcs, pinSource{"gray", gray})

	gray16 := image.NewGray16(pinRect)
	pinBytes(r, gray16.Pix)
	srcs = append(srcs, pinSource{"gray16", gray16})

	alpha := image.NewAlpha(pinRect)
	for i := range alpha.Pix {
		alpha.Pix[i] = pinAlpha(r)
	}
	srcs = append(srcs, pinSource{"alpha", alpha})

	alpha16 := image.NewAlpha16(pinRect)
	for i := 0; i < len(alpha16.Pix); i += 2 {
		alpha16.Pix[i] = pinAlpha(r)
		alpha16.Pix[i+1] = uint8(r.Uint32())
	}
	srcs = append(srcs, pinSource{"alpha16", alpha16})

	cmyk := image.NewCMYK(pinRect)
	pinBytes(r, cmyk.Pix)
	srcs = append(srcs, pinSource{"cmyk", cmyk})

	pal := make(color.Palette, 200)
	for i := range pal {
		pal[i] = color.NRGBA{uint8(r.Uint32()), uint8(r.Uint32()), uint8(r.Uint32()), pinAlpha(r)}
	}
	paletted := image.NewPaletted(pinRect, pal)
	for i := range paletted.Pix {
		paletted.Pix[i] = uint8(r.IntN(len(pal)))
	}
	srcs = append(srcs, pinSource{"paletted", paletted})

	srcs = append(srcs, pinSource{"customType", pinWrapped{nrgba}})

	// Crops of the decoded test images keep the race and coverage run fast.
	sub := func(img image.Image, r image.Rectangle) image.Image {
		return img.(interface {
			SubImage(image.Rectangle) image.Image
		}).SubImage(r)
	}
	return append(srcs,
		pinSource{"branchesJPGCorner", sub(testdataBranchesJPG, image.Rect(0, 0, 64, 48))},
		pinSource{"branchesJPGSub", sub(testdataBranchesJPG, image.Rect(101, 77, 230, 170))},
		pinSource{"branchesPNGSub", sub(testdataBranchesPNG, image.Rect(37, 11, 150, 98))},
		pinSource{"flowersSmallPNGSub", sub(testdataFlowersSmallPNG, image.Rect(51, 33, 140, 111))},
	)
}

// pinWrapped is an image type the scanner doesn't know, so it takes the generic At path.
type pinWrapped struct{ *image.NRGBA }

// pinOverlay is a small translucent image for Paste and Overlay.
func pinOverlay() *image.NRGBA {
	r := rand.New(rand.NewPCG(7, 11))
	img := image.NewNRGBA(image.Rect(2, 3, 15, 14))
	for i := 0; i < len(img.Pix); i += 4 {
		pinBytes(r, img.Pix[i:i+3])
		img.Pix[i+3] = pinAlpha(r)
	}
	return img
}

func pinOps() []pinOp {
	nrgba := func(f func(image.Image) *image.NRGBA) func(image.Image) any {
		return func(img image.Image) any { return f(img) }
	}
	var ops []pinOp
	add := func(name string, f func(image.Image) *image.NRGBA) {
		ops = append(ops, pinOp{name, nrgba(f)})
	}

	add("Grayscale", Grayscale)
	add("Invert", Invert)
	for _, p := range []float64{-100, -30, 45, 100} {
		add(
			fmt.Sprintf("AdjustSaturation(%g)", p),
			func(img image.Image) *image.NRGBA { return AdjustSaturation(img, p) },
		)
	}
	for _, s := range []float64{-540, -150, 60, 540} {
		add(fmt.Sprintf("AdjustHue(%g)", s), func(img image.Image) *image.NRGBA { return AdjustHue(img, s) })
	}
	for _, p := range []float64{-40, 25} {
		add(fmt.Sprintf("AdjustContrast(%g)", p), func(img image.Image) *image.NRGBA { return AdjustContrast(img, p) })
		add(
			fmt.Sprintf("AdjustBrightness(%g)", p),
			func(img image.Image) *image.NRGBA { return AdjustBrightness(img, p) },
		)
	}
	for _, g := range []float64{0.6, 1.8} {
		add(fmt.Sprintf("AdjustGamma(%g)", g), func(img image.Image) *image.NRGBA { return AdjustGamma(img, g) })
	}
	add("AdjustSigmoid(0.5,5)", func(img image.Image) *image.NRGBA { return AdjustSigmoid(img, 0.5, 5) })
	add("AdjustSigmoid(0.3,-4)", func(img image.Image) *image.NRGBA { return AdjustSigmoid(img, 0.3, -4) })
	add("AdjustFunc", func(img image.Image) *image.NRGBA {
		return AdjustFunc(img, func(c color.NRGBA) color.NRGBA {
			return color.NRGBA{c.B, c.R, c.G ^ 0x5a, c.A}
		})
	})

	edge := [9]float64{-1, -1, -1, -1, 8, -1, -1, -1, -1}
	add("Convolve3x3", func(img image.Image) *image.NRGBA { return Convolve3x3(img, edge, nil) })
	add("Convolve3x3Abs", func(img image.Image) *image.NRGBA {
		return Convolve3x3(img, edge, &ConvolveOptions{Abs: true, Bias: 17})
	})
	add("Convolve3x3Normalize", func(img image.Image) *image.NRGBA {
		return Convolve3x3(img, [9]float64{1, 2, 1, 2, 4, 2, 1, 2, 1}, &ConvolveOptions{Normalize: true, Bias: -9})
	})
	var k5 [25]float64
	for i := range k5 {
		k5[i] = float64(i%7) - 2.5
	}
	add("Convolve5x5", func(img image.Image) *image.NRGBA { return Convolve5x5(img, k5, nil) })
	add("Convolve5x5Normalize", func(img image.Image) *image.NRGBA {
		return Convolve5x5(img, k5, &ConvolveOptions{Normalize: true, Abs: true})
	})

	for _, s := range []float64{0.7, 3} {
		add(fmt.Sprintf("Blur(%g)", s), func(img image.Image) *image.NRGBA { return Blur(img, s) })
		add(fmt.Sprintf("Sharpen(%g)", s), func(img image.Image) *image.NRGBA { return Sharpen(img, s) })
	}

	ops = append(ops, pinOp{"Histogram", func(img image.Image) any { return Histogram(img) }})

	filters := []struct {
		name string
		f    ResampleFilter
	}{
		{"NearestNeighbor", NearestNeighbor},
		{"Box", Box},
		{"Linear", Linear},
		{"Hermite", Hermite},
		{"MitchellNetravali", MitchellNetravali},
		{"CatmullRom", CatmullRom},
		{"BSpline", BSpline},
		{"Gaussian", Gaussian},
		{"Bartlett", Bartlett},
		{"Lanczos", Lanczos},
		{"Hann", Hann},
		{"Hamming", Hamming},
		{"Blackman", Blackman},
		{"Welch", Welch},
		{"Cosine", Cosine},
	}
	for _, f := range filters {
		add("ResizeDown/"+f.name, func(img image.Image) *image.NRGBA {
			b := img.Bounds()
			return Resize(img, b.Dx()/3+1, 0, f.f)
		})
		add("ResizeUp/"+f.name, func(img image.Image) *image.NRGBA {
			b := img.Bounds()
			return Resize(img, b.Dx()*3/2+1, b.Dy()*3/2+1, f.f)
		})
	}
	for _, f := range filters[:4] {
		add("ResizeWidthOnly/"+f.name, func(img image.Image) *image.NRGBA {
			b := img.Bounds()
			return Resize(img, b.Dx()/2+1, b.Dy(), f.f)
		})
		add("ResizeHeightOnly/"+f.name, func(img image.Image) *image.NRGBA {
			b := img.Bounds()
			return Resize(img, b.Dx(), b.Dy()*2-1, f.f)
		})
	}
	add("Fit", func(img image.Image) *image.NRGBA { return Fit(img, 20, 20, Lanczos) })
	add("Thumbnail", func(img image.Image) *image.NRGBA { return Thumbnail(img, 16, 16, CatmullRom) })
	anchors := []Anchor{Center, TopLeft, Top, TopRight, Left, Right, BottomLeft, Bottom, BottomRight}
	for _, a := range anchors {
		add(fmt.Sprintf("Fill/%d", a), func(img image.Image) *image.NRGBA { return Fill(img, 15, 25, a, Box) })
		add(fmt.Sprintf("CropAnchor/%d", a), func(img image.Image) *image.NRGBA { return CropAnchor(img, 10, 12, a) })
	}
	add("FillLanczosWide", func(img image.Image) *image.NRGBA { return Fill(img, 31, 9, Center, Lanczos) })
	// Fill only crops first from 100x100 up, larger than these sources, so pin cropAndResize directly.
	add("CropAndResize/Tall", func(img image.Image) *image.NRGBA { return cropAndResize(img, 15, 25, Center, Linear) })
	add("CropAndResize/Wide", func(img image.Image) *image.NRGBA {
		return cropAndResize(img, 31, 9, BottomRight, Lanczos)
	})
	add("CropAndResize/Nearest", func(img image.Image) *image.NRGBA {
		return cropAndResize(img, 20, 7, Top, NearestNeighbor)
	})
	add("CropAndResize/HeightOnly", func(img image.Image) *image.NRGBA {
		return cropAndResize(img, 5, img.Bounds().Dy()-1, TopLeft, CatmullRom)
	})
	add("CropAndResize/SameSize", func(img image.Image) *image.NRGBA {
		b := img.Bounds()
		return cropAndResize(img, b.Dx(), b.Dy()/2, Bottom, Box)
	})

	add("Clone", Clone)
	add("Crop", func(img image.Image) *image.NRGBA {
		b := img.Bounds()
		return Crop(img, image.Rect(b.Min.X+3, b.Min.Y+2, b.Min.X+20, b.Min.Y+17))
	})
	add("CropCenter", func(img image.Image) *image.NRGBA { return CropCenter(img, 11, 7) })
	overlay := pinOverlay()
	add("PasteOnto", func(img image.Image) *image.NRGBA { return Paste(img, overlay, image.Pt(-4, 9)) })
	add("PasteOver", func(img image.Image) *image.NRGBA { return Paste(overlay, img, image.Pt(-5, -2)) })
	add("PasteCenter", func(img image.Image) *image.NRGBA { return PasteCenter(img, overlay) })
	add("OverlayOnto", func(img image.Image) *image.NRGBA { return Overlay(img, overlay, image.Pt(5, -3), 0.6) })
	add("OverlayOver", func(img image.Image) *image.NRGBA { return Overlay(overlay, img, image.Pt(-2, 1), 1) })
	add("OverlayCenter", func(img image.Image) *image.NRGBA { return OverlayCenter(img, overlay, 0.35) })

	add("FlipH", FlipH)
	add("FlipV", FlipV)
	add("Transpose", Transpose)
	add("Transverse", Transverse)
	add("Rotate90", Rotate90)
	add("Rotate180", Rotate180)
	add("Rotate270", Rotate270)
	for _, rot := range []struct {
		angle float64
		bg    color.Color
	}{
		{30, color.Transparent},
		{-45, color.NRGBA{10, 20, 30, 128}},
		{90.5, color.Black},
		{400, color.White},
	} {
		add(
			fmt.Sprintf("Rotate(%g)", rot.angle),
			func(img image.Image) *image.NRGBA { return Rotate(img, rot.angle, rot.bg) },
		)
	}
	return ops
}

func pinHash(v any) string {
	h := sha256.New()
	switch v := v.(type) {
	case *image.NRGBA:
		_, _ = fmt.Fprintf(h, "%v %d ", v.Rect, v.Stride)
		h.Write(v.Pix)
	case [256]float64:
		var b [8]byte
		for _, f := range v {
			binary.LittleEndian.PutUint64(b[:], math.Float64bits(f))
			h.Write(b[:])
		}
	default:
		panic(fmt.Sprintf("pinHash: unexpected %T", v))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func readPins(t *testing.T, file string) map[string]string {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatalf("open %s: %v (run go test -run TestPins -update-pins to create it)", file, err)
	}
	defer func() { _ = f.Close() }()
	pins := make(map[string]string)
	s := bufio.NewScanner(f)
	for s.Scan() {
		key, hash, ok := strings.Cut(s.Text(), " ")
		if !ok {
			t.Fatalf("%s: malformed line %q", file, s.Text())
		}
		pins[key] = hash
	}
	if err := s.Err(); err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	return pins
}

func writePins(t *testing.T, file string, got map[string]string) {
	t.Helper()
	var b strings.Builder
	for _, k := range slices.Sorted(maps.Keys(got)) {
		fmt.Fprintf(&b, "%s %s\n", k, got[k])
	}
	if err := os.WriteFile(file, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("write %s: %v", file, err)
	}
}

//go:noinline
func fmaProbe(x, y, z float64) float64 {
	return x*y + z
}

// fmaFused reports whether this build fuses x*y+z into one rounding, as on arm64 or with GOAMD64=v3.
func fmaFused() bool {
	return fmaProbe(0.1, 10, -1) != 0
}

// TestPins compares every exported operation's exact output with hashes recorded from the code as it was.
func TestPins(t *testing.T) {
	file := pinsFile()
	if file == "" {
		t.Skip("pins are recorded only for amd64 without fused multiply-add and for arm64, as float rounding differs")
	}
	got := make(map[string]string)
	got["New"] = pinHash(New(23, 17, color.NRGBA{12, 34, 56, 78}))
	ops := pinOps()
	for _, src := range pinSources() {
		for _, op := range ops {
			got[src.name+"/"+op.name] = pinHash(op.fn(src.img))
		}
	}

	if *updatePins {
		writePins(t, file, got)
		t.Logf("wrote %d pins to %s", len(got), file)
		return
	}

	want := readPins(t, file)
	var diffs []string
	for k, h := range got {
		switch w, ok := want[k]; {
		case !ok:
			diffs = append(diffs, "new, no pin: "+k)
		case w != h:
			diffs = append(diffs, "changed: "+k)
		}
	}
	for k := range want {
		if _, ok := got[k]; !ok {
			diffs = append(diffs, "pin without a case: "+k)
		}
	}
	slices.Sort(diffs)
	for _, d := range diffs {
		t.Error(d)
	}
}
