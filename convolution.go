package imaging

import (
	"image"
	"math"
)

// ConvolveOptions are convolution parameters.
type ConvolveOptions struct {
	// Normalize divides the weights by their sum, reversing their signs if the sum is negative.
	// If the sum is zero within rounding error, it uses the sum of the positive weights instead.
	// An all-zero kernel is unchanged.
	Normalize bool

	// If Abs is true the absolute value of each color channel is taken after convolution.
	Abs bool

	// Bias is added to each color channel value after convolution.
	Bias int
}

// Convolve3x3 convolves the image with the specified 3x3 convolution kernel.
// Default parameters are used if a nil *ConvolveOptions is passed.
func Convolve3x3(img image.Image, kernel [9]float64, options *ConvolveOptions) *image.NRGBA {
	return convolve(img, kernel[:], options)
}

// Convolve5x5 convolves the image with the specified 5x5 convolution kernel.
// Default parameters are used if a nil *ConvolveOptions is passed.
func Convolve5x5(img image.Image, kernel [25]float64, options *ConvolveOptions) *image.NRGBA {
	return convolve(img, kernel[:], options)
}

// convolveCoef is a non-zero kernel weight k at offset (x, y) from the output pixel.
type convolveCoef struct {
	x, y int
	k    float64
}

func convolve(img image.Image, kernel []float64, options *ConvolveOptions) *image.NRGBA {
	src := toNRGBA(img)
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))

	if w < 1 || h < 1 {
		return dst
	}

	var opts ConvolveOptions
	if options != nil {
		opts = *options
	}

	if opts.Normalize {
		normalizeKernel(kernel)
	}

	var m int
	switch len(kernel) {
	case 9:
		m = 1
	case 25:
		m = 2
	}

	coefs := make([]convolveCoef, 0, len(kernel))
	i := 0
	for y := -m; y <= m; y++ {
		for x := -m; x <= m; x++ {
			if kernel[i] != 0 {
				coefs = append(coefs, convolveCoef{x: x, y: y, k: kernel[i]})
			}
			i++
		}
	}

	parallel(0, h, func(q *indices) {
		rows := make([]int, len(coefs))
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			for k, c := range coefs {
				rows[k] = min(max(y+c.y, 0), h-1) * src.Stride
			}
			convolveRow(dst.Pix[y*dst.Stride:y*dst.Stride+w*4], src.Pix, src.Pix[y*src.Stride:], coefs, rows, m, opts)
		}
	})

	return dst
}

// convolveRow convolves one row into d; rows holds each coefficient's clamped source row offset.
func convolveRow(d, pix, alpha []uint8, coefs []convolveCoef, rows []int, m int, opts ConvolveOptions) {
	w := len(d) / 4
	for x := range w {
		var r, g, b float64
		if x >= m && x < w-m {
			for k, c := range coefs {
				off := rows[k] + (x+c.x)*4
				s := pix[off : off+3 : off+3]
				r += float64(s[0]) * c.k
				g += float64(s[1]) * c.k
				b += float64(s[2]) * c.k
			}
		} else {
			for k, c := range coefs {
				off := rows[k] + min(max(x+c.x, 0), w-1)*4
				s := pix[off : off+3 : off+3]
				r += float64(s[0]) * c.k
				g += float64(s[1]) * c.k
				b += float64(s[2]) * c.k
			}
		}

		if opts.Abs {
			r, g, b = math.Abs(r), math.Abs(g), math.Abs(b)
		}

		if opts.Bias != 0 {
			r += float64(opts.Bias)
			g += float64(opts.Bias)
			b += float64(opts.Bias)
		}

		p := (*[4]uint8)(d[x*4:])
		p[0] = clamp(r)
		p[1] = clamp(g)
		p[2] = clamp(b)
		p[3] = alpha[x*4+3]
	}
}

func normalizeKernel(kernel []float64) {
	var sum, sumpos float64
	for i := range kernel {
		sum += kernel[i]
		if kernel[i] > 0 {
			sumpos += kernel[i]
		}
	}
	// Near cancellation, the sum of absolute weights is about twice sumpos.
	// Allow for rounding in each addition, relative to that scale.
	const epsilon = 0x1p-52
	tolerance := float64(len(kernel)) * epsilon * sumpos
	if sum == 0 || (math.Abs(sum) <= tolerance && !math.IsInf(tolerance, 1)) {
		sum = sumpos
	}
	if sum != 0 {
		for i := range kernel {
			kernel[i] /= sum
		}
	}
}
