package imaging

import (
	"image"
	"math"
	"runtime"
)

// weightSpan holds an output's filter weights for consecutive source indices from start.
type weightSpan struct {
	start   int
	weights []float64
}

func precomputeWeights(dstSize, srcSize int, filter ResampleFilter) []weightSpan {
	du := float64(srcSize) / float64(dstSize)
	scale := du
	if scale < 1.0 {
		scale = 1.0
	}
	ru := math.Ceil(scale * filter.Support)

	out := make([]weightSpan, dstSize)
	tmp := make([]float64, 0, dstSize*int(ru+2)*2)

	for v := range dstSize {
		fu := (float64(v)+0.5)*du - 0.5

		begin := max(int(math.Ceil(fu-ru)), 0)
		end := min(int(math.Floor(fu+ru)), srcSize-1)

		// Zero weights inside the span add exactly nothing; leading and trailing ones are trimmed.
		var sum float64
		start, n := 0, 0
		for u := begin; u <= end; u++ {
			w := filter.Kernel((float64(u) - fu) / scale)
			if w == 0 {
				if len(tmp) > 0 {
					tmp = append(tmp, 0)
				}
				continue
			}
			if len(tmp) == 0 {
				start = u
			}
			sum += w
			tmp = append(tmp, w)
			n = len(tmp)
		}
		tmp = tmp[:n]
		if sum != 0 {
			for i := range tmp {
				tmp[i] /= sum
			}
		}

		out[v] = weightSpan{start: start, weights: tmp}
		tmp = tmp[n:]
	}

	return out
}

// Resize resizes the image to the specified width and height using the specified resampling
// filter and returns the transformed image. If one of width or height is 0, the image aspect
// ratio is preserved.
//
// Example:
//
//	dstImage := imaging.Resize(srcImage, 800, 600, imaging.Lanczos)
func Resize(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height
	if dstW < 0 || dstH < 0 {
		return &image.NRGBA{}
	}
	if dstW == 0 && dstH == 0 {
		return &image.NRGBA{}
	}

	srcW := img.Bounds().Dx()
	srcH := img.Bounds().Dy()
	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	// If new width or height is 0 then preserve aspect ratio, minimum 1px.
	if dstW == 0 {
		tmpW := float64(dstH) * float64(srcW) / float64(srcH)
		dstW = int(max(1, math.Floor(tmpW+0.5)))
	}
	if dstH == 0 {
		tmpH := float64(dstW) * float64(srcH) / float64(srcW)
		dstH = int(max(1, math.Floor(tmpH+0.5)))
	}

	if srcW == dstW && srcH == dstH {
		return Clone(img)
	}

	if filter.Support <= 0 {
		// Nearest-neighbor special case.
		return resizeNearest(img, dstW, dstH)
	}

	if srcW != dstW && srcH != dstH {
		return resizeVertical(resizeHorizontal(img, dstW, filter), dstH, filter)
	}
	if srcW != dstW {
		return resizeHorizontal(img, dstW, filter)
	}
	return resizeVertical(img, dstH, filter)
}

func resizeHorizontal(img image.Image, width int, filter ResampleFilter) *image.NRGBA {
	src := newScanner(img)
	dst := image.NewNRGBA(image.Rect(0, 0, width, src.h))
	weights := precomputeWeights(width, src.w, filter)
	taps := 0
	for _, ws := range weights {
		taps += len(ws.weights)
	}
	if taps >= 3*src.w {
		// Each source pixel feeds three or more outputs, so converting the row to float once pays.
		parallel(0, src.h, func(q *indices) {
			scanLine := make([]uint8, src.w*4)
			row := make([][4]float64, src.w)
			for y, ok := q.Next(); ok; y, ok = q.Next() {
				src.scan(0, y, src.w, y+1, scanLine)
				for i := range row {
					s := (*[4]uint8)(scanLine[i*4:])
					row[i] = [4]float64{float64(s[0]), float64(s[1]), float64(s[2]), float64(s[3])}
				}
				resampleFloats(dst.Pix[y*dst.Stride:], row, weights)
			}
		})
		return dst
	}
	parallel(0, src.h, func(q *indices) {
		scanLine := make([]uint8, src.w*4)
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			src.scan(0, y, src.w, y+1, scanLine)
			resampleBytes(dst.Pix[y*dst.Stride:], 4, scanLine, weights)
		}
	})
	return dst
}

// resampleFloats filters a float row into dst; outside a closure its loop counters stay in registers.
func resampleFloats(dst []uint8, row [][4]float64, weights []weightSpan) {
	for x, ws := range weights {
		var r, g, b, a float64
		taps := row[ws.start : ws.start+len(ws.weights)]
		for k, w := range ws.weights {
			s := &taps[k]
			aw := s[3] * w
			r += s[0] * aw
			g += s[1] * aw
			b += s[2] * aw
			a += aw
		}
		if a != 0 {
			aInv := 1 / a
			d := (*[4]uint8)(dst[x*4:])
			d[0] = clamp(r * aInv)
			d[1] = clamp(g * aInv)
			d[2] = clamp(b * aInv)
			d[3] = clamp(a)
		}
	}
}

// resampleBytes filters a line of NRGBA pixels into dst, one output pixel per weight span, step bytes apart.
func resampleBytes(dst []uint8, step int, line []uint8, weights []weightSpan) {
	for x, ws := range weights {
		var r, g, b, a float64
		taps := line[ws.start*4 : (ws.start+len(ws.weights))*4]
		for k, w := range ws.weights {
			i := k * 4
			s := taps[i : i+4 : i+4]
			aw := float64(s[3]) * w
			r += float64(s[0]) * aw
			g += float64(s[1]) * aw
			b += float64(s[2]) * aw
			a += aw
		}
		if a != 0 {
			aInv := 1 / a
			d := (*[4]uint8)(dst[x*step:])
			d[0] = clamp(r * aInv)
			d[1] = clamp(g * aInv)
			d[2] = clamp(b * aInv)
			d[3] = clamp(a)
		}
	}
}

func resizeVertical(img image.Image, height int, filter ResampleFilter) *image.NRGBA {
	var pix []uint8
	var stride int
	var rect image.Rectangle
	premultiplied := false
	switch img := img.(type) {
	case *image.NRGBA:
		pix, stride, rect = img.Pix, img.Stride, img.Rect
	case *image.RGBA:
		pix, stride, rect, premultiplied = img.Pix, img.Stride, img.Rect, true
	default:
		return resizeVerticalScan(img, height, filter)
	}
	w := rect.Dx()
	dst := image.NewNRGBA(image.Rect(0, 0, w, height))
	weights := precomputeWeights(height, rect.Dy(), filter)
	parallel(0, height, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			ws := weights[y]
			d := dst.Pix[y*dst.Stride : y*dst.Stride+w*4]
			if premultiplied {
				resampleRowsPremultiplied(d, pix[ws.start*stride:], stride, ws.weights)
			} else {
				resampleRows(d, pix[ws.start*stride:], stride, ws.weights)
			}
		}
	})
	return dst
}

// resampleRows filters NRGBA rows, stride bytes apart from the start of src, into the row d.
func resampleRows(d, src []uint8, stride int, weights []float64) {
	for x := 0; x+4 <= len(d); x += 4 {
		var r, g, b, a float64
		i := x
		for _, wt := range weights {
			s := src[i : i+4 : i+4]
			aw := float64(s[3]) * wt
			r += float64(s[0]) * aw
			g += float64(s[1]) * aw
			b += float64(s[2]) * aw
			a += aw
			i += stride
		}
		if a != 0 {
			aInv := 1 / a
			p := (*[4]uint8)(d[x:])
			p[0] = clamp(r * aInv)
			p[1] = clamp(g * aInv)
			p[2] = clamp(b * aInv)
			p[3] = clamp(a)
		}
	}
}

// unpremultiply[a] is 255/a in 32.32 fixed point rounded up, so c*unpremultiply[a]>>32 is exactly c*255/a.
var unpremultiply = func() (t [256]uint64) {
	for a := uint64(1); a < 256; a++ {
		t[a] = (255<<32 + a - 1) / a
	}
	return t
}()

// resampleRowsPremultiplied is resampleRows for RGBA, un-premultiplying each pixel as the scanner does.
func resampleRowsPremultiplied(d, src []uint8, stride int, weights []float64) {
	for x := 0; x+4 <= len(d); x += 4 {
		var r, g, b, a float64
		i := x
		for _, wt := range weights {
			s := src[i : i+4 : i+4]
			sr, sg, sb, sa := s[0], s[1], s[2], s[3]
			if sa != 0xff {
				m := unpremultiply[sa]
				sr = uint8(uint64(sr) * m >> 32)
				sg = uint8(uint64(sg) * m >> 32)
				sb = uint8(uint64(sb) * m >> 32)
			}
			aw := float64(sa) * wt
			r += float64(sr) * aw
			g += float64(sg) * aw
			b += float64(sb) * aw
			a += aw
			i += stride
		}
		if a != 0 {
			aInv := 1 / a
			p := (*[4]uint8)(d[x:])
			p[0] = clamp(r * aInv)
			p[1] = clamp(g * aInv)
			p[2] = clamp(b * aInv)
			p[3] = clamp(a)
		}
	}
}

// resizeVerticalScan resizes any image by scanning its columns, which avoids converting the whole image first.
func resizeVerticalScan(img image.Image, height int, filter ResampleFilter) *image.NRGBA {
	src := newScanner(img)
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, height))
	weights := precomputeWeights(height, src.h, filter)
	parallel(0, src.w, func(q *indices) {
		scanLine := make([]uint8, src.h*4)
		for x, ok := q.Next(); ok; x, ok = q.Next() {
			src.scan(x, 0, x+1, src.h, scanLine)
			resampleBytes(dst.Pix[x*4:], dst.Stride, scanLine, weights)
		}
	})
	return dst
}

// resizeNearest is a fast nearest-neighbor resize, no filtering.
func resizeNearest(img image.Image, width, height int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	srcW, srcH := img.Bounds().Dx(), img.Bounds().Dy()
	dx := float64(srcW) / float64(width)
	dy := float64(srcH) / float64(height)

	// A sparse sample is cheaper to scan pixel by pixel than to convert whole rows or check an RGBA is opaque.
	sparse := dx > 1 && dy > 1
	var view *image.NRGBA
	if _, ok := img.(*image.NRGBA); ok || !sparse {
		view = nrgbaView(img)
	}
	if view == nil && sparse {
		src := newScanner(img)
		parallel(0, height, func(q *indices) {
			for y, ok := q.Next(); ok; y, ok = q.Next() {
				srcY := int((float64(y) + 0.5) * dy)
				dstOff := y * dst.Stride
				for x := range width {
					srcX := int((float64(x) + 0.5) * dx)
					src.scan(srcX, srcY, srcX+1, srcY+1, dst.Pix[dstOff:dstOff+4])
					dstOff += 4
				}
			}
		})
		return dst
	}

	xs := make([]int, width)
	for x := range xs {
		xs[x] = int((float64(x) + 0.5) * dx)
	}
	var src *scanner
	if view == nil {
		src = newScanner(img)
	}
	// Workers take blocks of rows, so a row sampling the same source row as the one above is a copy.
	block := min(max(height/(4*runtime.GOMAXPROCS(0)), 1), 16)
	parallel(0, (height+block-1)/block, func(q *indices) {
		var line []uint8
		if view == nil {
			line = make([]uint8, srcW*4)
		}
		for i, ok := q.Next(); ok; i, ok = q.Next() {
			prev := -1
			for y := i * block; y < min(i*block+block, height); y++ {
				d := dst.Pix[y*dst.Stride : y*dst.Stride+width*4]
				sy := int((float64(y) + 0.5) * dy)
				if sy == prev {
					copy(d, dst.Pix[(y-1)*dst.Stride:])
					continue
				}
				prev = sy
				if view != nil {
					line = view.Pix[sy*view.Stride : sy*view.Stride+srcW*4]
				} else {
					src.scan(0, sy, srcW, sy+1, line)
				}
				for x, sx := range xs {
					*(*[4]uint8)(d[x*4:]) = *(*[4]uint8)(line[sx*4:])
				}
			}
		}
	})
	return dst
}

// Fit scales down the image using the specified resample filter to fit the specified
// maximum width and height and returns the transformed image.
//
// Example:
//
//	dstImage := imaging.Fit(srcImage, 800, 600, imaging.Lanczos)
func Fit(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	maxW, maxH := width, height

	if maxW <= 0 || maxH <= 0 {
		return &image.NRGBA{}
	}

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	if srcW <= maxW && srcH <= maxH {
		return Clone(img)
	}

	srcAspectRatio := float64(srcW) / float64(srcH)
	maxAspectRatio := float64(maxW) / float64(maxH)

	var newW, newH int
	if srcAspectRatio > maxAspectRatio {
		newW = maxW
		newH = int(float64(newW) / srcAspectRatio)
	} else {
		newH = maxH
		newW = int(float64(newH) * srcAspectRatio)
	}

	return Resize(img, newW, newH, filter)
}

// Fill creates an image with the specified dimensions and fills it with the scaled source image.
// To achieve the correct aspect ratio without stretching, the source image will be cropped.
//
// Example:
//
//	dstImage := imaging.Fill(srcImage, 800, 600, imaging.Center, imaging.Lanczos)
func Fill(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	if dstW <= 0 || dstH <= 0 {
		return &image.NRGBA{}
	}

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()

	if srcW <= 0 || srcH <= 0 {
		return &image.NRGBA{}
	}

	if srcW == dstW && srcH == dstH {
		return Clone(img)
	}

	if srcW >= 100 && srcH >= 100 {
		return cropAndResize(img, dstW, dstH, anchor, filter)
	}
	return resizeAndCrop(img, dstW, dstH, anchor, filter)
}

// cropAndResize crops the image to the smallest possible size that has the required aspect ratio using
// the given anchor point, then scales it to the specified dimensions and returns the transformed image.
//
// This is generally faster than resizing first, but may result in inaccuracies when used on small source images.
func cropAndResize(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	srcAspectRatio := float64(srcW) / float64(srcH)
	dstAspectRatio := float64(dstW) / float64(dstH)

	cropW, cropH := srcW, srcH
	if srcAspectRatio < dstAspectRatio {
		cropH = int(max(1, float64(srcW)*float64(dstH)/float64(dstW)) + 0.5)
	} else {
		cropW = int(max(1, float64(srcH)*float64(dstW)/float64(dstH)) + 0.5)
	}
	r := image.Rect(0, 0, cropW, cropH).Add(anchorPt(srcBounds, cropW, cropH, anchor)).Intersect(srcBounds)
	if r.Dx() == dstW && r.Dy() == dstH {
		return Crop(img, r)
	}

	// A height-only resize reads only NRGBA and RGBA in place, so it copies other types first.
	switch img.(type) {
	case *image.NRGBA, *image.RGBA:
	case *image.NRGBA64, *image.RGBA64, *image.Gray, *image.Gray16, *image.YCbCr, *image.NYCbCrA,
		*image.Paletted, *image.CMYK, *image.Alpha, *image.Alpha16:
		if r.Dx() == dstW && filter.Support > 0 {
			return Resize(Crop(img, r), dstW, dstH, filter)
		}
	default:
		return Resize(Crop(img, r), dstW, dstH, filter)
	}
	sub := img.(interface {
		SubImage(image.Rectangle) image.Image
	}).SubImage(r)
	return Resize(sub, dstW, dstH, filter)
}

// resizeAndCrop resizes the image to the smallest possible size that will cover the specified dimensions,
// crops the resized image to the specified dimensions using the given anchor point and returns
// the transformed image.
func resizeAndCrop(img image.Image, width, height int, anchor Anchor, filter ResampleFilter) *image.NRGBA {
	dstW, dstH := width, height

	srcBounds := img.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	srcAspectRatio := float64(srcW) / float64(srcH)
	dstAspectRatio := float64(dstW) / float64(dstH)

	var tmp *image.NRGBA
	if srcAspectRatio < dstAspectRatio {
		tmp = Resize(img, dstW, 0, filter)
	} else {
		tmp = Resize(img, 0, dstH, filter)
	}

	return CropAnchor(tmp, dstW, dstH, anchor)
}

// Thumbnail scales the image up or down using the specified resample filter, crops it
// to the specified width and hight and returns the transformed image.
//
// Example:
//
//	dstImage := imaging.Thumbnail(srcImage, 100, 100, imaging.Lanczos)
func Thumbnail(img image.Image, width, height int, filter ResampleFilter) *image.NRGBA {
	return Fill(img, width, height, Center, filter)
}

// ResampleFilter specifies a resampling filter to be used for image resizing.
//
//	General filter recommendations:
//
//	- Lanczos
//		A high-quality resampling filter for photographic images yielding sharp results.
//
//	- CatmullRom
//		A sharp cubic filter that is faster than Lanczos filter while providing similar results.
//
//	- MitchellNetravali
//		A cubic filter that produces smoother results with less ringing artifacts than CatmullRom.
//
//	- Linear
//		Bilinear resampling filter, produces a smooth output. Faster than cubic filters.
//
//	- Box
//		Simple and fast averaging filter appropriate for downscaling.
//		When upscaling it's similar to NearestNeighbor.
//
//	- NearestNeighbor
//		Fastest resampling filter, no antialiasing.
type ResampleFilter struct {
	Support float64
	Kernel  func(float64) float64
}

// NearestNeighbor is a nearest-neighbor filter (no anti-aliasing).
var NearestNeighbor ResampleFilter

// Box filter (averaging pixels).
var Box ResampleFilter

// Linear filter.
var Linear ResampleFilter

// Hermite cubic spline filter (BC-spline; B=0; C=0).
var Hermite ResampleFilter

// MitchellNetravali is Mitchell-Netravali cubic filter (BC-spline; B=1/3; C=1/3).
var MitchellNetravali ResampleFilter

// CatmullRom is a Catmull-Rom - sharp cubic filter (BC-spline; B=0; C=0.5).
var CatmullRom ResampleFilter

// BSpline is a smooth cubic filter (BC-spline; B=1; C=0).
var BSpline ResampleFilter

// Gaussian is a Gaussian blurring filter.
var Gaussian ResampleFilter

// Bartlett is a Bartlett-windowed sinc filter (3 lobes).
var Bartlett ResampleFilter

// Lanczos filter (3 lobes).
var Lanczos ResampleFilter

// Hann is a Hann-windowed sinc filter (3 lobes).
var Hann ResampleFilter

// Hamming is a Hamming-windowed sinc filter (3 lobes).
var Hamming ResampleFilter

// Blackman is a Blackman-windowed sinc filter (3 lobes).
var Blackman ResampleFilter

// Welch is a Welch-windowed sinc filter (parabolic window, 3 lobes).
var Welch ResampleFilter

// Cosine is a Cosine-windowed sinc filter (3 lobes).
var Cosine ResampleFilter

func bcspline(x, b, c float64) float64 {
	var y float64
	x = math.Abs(x)
	if x < 1.0 {
		y = ((12-9*b-6*c)*x*x*x + (-18+12*b+6*c)*x*x + (6 - 2*b)) / 6
	} else if x < 2.0 {
		y = ((-b-6*c)*x*x*x + (6*b+30*c)*x*x + (-12*b-48*c)*x + (8*b + 24*c)) / 6
	}
	return y
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

func init() {
	NearestNeighbor = ResampleFilter{
		Support: 0.0, // special case - not applying the filter
	}

	Box = ResampleFilter{
		Support: 0.5,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x <= 0.5 {
				return 1.0
			}
			return 0
		},
	}

	Linear = ResampleFilter{
		Support: 1.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 1.0 {
				return 1.0 - x
			}
			return 0
		},
	}

	Hermite = ResampleFilter{
		Support: 1.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 1.0 {
				return bcspline(x, 0.0, 0.0)
			}
			return 0
		},
	}

	MitchellNetravali = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 1.0/3.0, 1.0/3.0)
			}
			return 0
		},
	}

	CatmullRom = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 0.0, 0.5)
			}
			return 0
		},
	}

	BSpline = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return bcspline(x, 1.0, 0.0)
			}
			return 0
		},
	}

	Gaussian = ResampleFilter{
		Support: 2.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 2.0 {
				return math.Exp(-2 * x * x)
			}
			return 0
		},
	}

	Bartlett = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (3.0 - x) / 3.0
			}
			return 0
		},
	}

	Lanczos = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * sinc(x/3.0)
			}
			return 0
		},
	}

	Hann = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.5 + 0.5*math.Cos(math.Pi*x/3.0))
			}
			return 0
		},
	}

	Hamming = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.54 + 0.46*math.Cos(math.Pi*x/3.0))
			}
			return 0
		},
	}

	Blackman = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (0.42 - 0.5*math.Cos(math.Pi*x/3.0+math.Pi) + 0.08*math.Cos(2.0*math.Pi*x/3.0))
			}
			return 0
		},
	}

	Welch = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * (1.0 - (x * x / 9.0))
			}
			return 0
		},
	}

	Cosine = ResampleFilter{
		Support: 3.0,
		Kernel: func(x float64) float64 {
			x = math.Abs(x)
			if x < 3.0 {
				return sinc(x) * math.Cos((math.Pi/2.0)*(x/3.0))
			}
			return 0
		},
	}
}
