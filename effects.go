package imaging

import (
	"image"
	"math"
)

func gaussianBlurKernel(x, sigma float64) float64 {
	return math.Exp(-(x*x)/(2*sigma*sigma)) / (sigma * math.Sqrt(2*math.Pi))
}

// Blur produces a blurred version of the image using a Gaussian function.
// Sigma parameter must be positive and indicates how much the image will be blurred.
//
// Example:
//
//	dstImage := imaging.Blur(srcImage, 3.5)
func Blur(img image.Image, sigma float64) *image.NRGBA {
	if sigma <= 0 {
		return Clone(img)
	}

	radius := int(math.Ceil(sigma * 3.0))
	// Mirrored around the centre, so every pixel's taps are one contiguous run of weights.
	kernel := make([]float64, 2*radius+1)
	for i := range kernel {
		kernel[i] = gaussianBlurKernel(float64(absint(i-radius)), sigma)
	}

	return blurVertical(blurHorizontal(img, kernel), kernel)
}

func blurHorizontal(img image.Image, kernel []float64) *image.NRGBA {
	src := newScanner(img)
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, src.h))
	wsum := kernelSum(kernel)

	parallel(0, src.h, func(q *indices) {
		scanLine := make([]uint8, src.w*4)
		scanLineF := make([]float64, len(scanLine))
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			src.scan(0, y, src.w, y+1, scanLine)
			for i, v := range scanLine {
				scanLineF[i] = float64(v)
			}
			blurLine(dst.Pix[y*dst.Stride:], 4, scanLineF, kernel, wsum)
		}
	})

	return dst
}

func blurVertical(src *image.NRGBA, kernel []float64) *image.NRGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	if h == 0 {
		return dst
	}
	wsum := kernelSum(kernel)

	parallel(0, w, func(q *indices) {
		col := make([]float64, h*4)
		for x, ok := q.Next(); ok; x, ok = q.Next() {
			i := x * 4
			for y := range h {
				s := src.Pix[i : i+4 : i+4]
				f := col[y*4 : y*4+4 : y*4+4]
				f[0], f[1], f[2], f[3] = float64(s[0]), float64(s[1]), float64(s[2]), float64(s[3])
				i += src.Stride
			}
			blurLine(dst.Pix[x*4:], dst.Stride, col, kernel, wsum)
		}
	})

	return dst
}

// kernelSum adds the weights in tap order, so it equals the running sum of a pixel whose window is whole.
func kernelSum(kernel []float64) float64 {
	var sum float64
	for _, k := range kernel {
		sum += k
	}
	return sum
}

// blurLine blurs a line of float pixels into dst, step bytes apart, with a mirrored kernel whose weights sum to wsum.
func blurLine(dst []uint8, step int, line []float64, kernel []float64, wsum float64) {
	radius := len(kernel) / 2
	n := len(line) / 4
	for x := range n {
		first, last := max(x-radius, 0), min(x+radius, n-1)
		weights := kernel[first-x+radius : last-x+radius+1]
		sum := wsum
		if len(weights) != len(kernel) {
			sum = kernelSum(weights)
		}
		taps := line[first*4 : (last+1)*4]
		var r, g, b, a float64
		for t, weight := range weights {
			s := taps[t*4 : t*4+4 : t*4+4]
			wa := s[3] * weight
			r += s[0] * wa
			g += s[1] * wa
			b += s[2] * wa
			a += wa
		}
		if a != 0 {
			aInv := 1 / a
			d := (*[4]uint8)(dst[x*step:])
			d[0] = clamp(r * aInv)
			d[1] = clamp(g * aInv)
			d[2] = clamp(b * aInv)
			d[3] = clamp(a / sum)
		}
	}
}

// Sharpen produces a sharpened version of the image.
// Sigma parameter must be positive and indicates how much the image will be sharpened.
//
// Example:
//
//	dstImage := imaging.Sharpen(srcImage, 3.5)
func Sharpen(img image.Image, sigma float64) *image.NRGBA {
	if sigma <= 0 {
		return Clone(img)
	}

	src := toNRGBA(img)
	blurred := Blur(src, sigma)
	n := src.Rect.Dx() * 4

	parallel(0, src.Rect.Dy(), func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := src.Pix[y*src.Stride : y*src.Stride+n]
			out := blurred.Pix[y*blurred.Stride : y*blurred.Stride+n]
			for i, v := range row {
				out[i] = uint8(min(max(int(v)<<1-int(out[i]), 0), 0xff))
			}
		}
	})

	return blurred
}
