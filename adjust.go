package imaging

import (
	"encoding/binary"
	"image"
	"image/color"
	"math"
)

// Grayscale produces a grayscale version of the image.
func Grayscale(img image.Image) *image.NRGBA {
	src := newScanner(img)
	if src.palette != nil {
		return adjustPalette(src, func(c color.NRGBA) color.NRGBA {
			gray := luminance(c.R, c.G, c.B)
			return color.NRGBA{gray, gray, gray, c.A}
		})
	}
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, src.h))
	parallel(0, src.h, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+src.w*4]
			src.scan(0, y, src.w, y+1, row)
			grayRow(row)
		}
	})
	return dst
}

// grayR, grayG and grayB hold each channel value's luminance product, as the per-pixel formula computes it.
var grayR, grayG, grayB = func() (r, g, b [256]float64) {
	for i := range 256 {
		r[i] = 0.299 * float64(i)
		g[i] = 0.587 * float64(i)
		b[i] = 0.114 * float64(i)
	}
	return r, g, b
}()

// luminance is the grey level of a colour, rounded.
func luminance(r, g, b uint8) uint8 {
	return uint8(grayR[r] + grayG[g] + grayB[b] + 0.5)
}

// grayRow replaces the colour of each NRGBA pixel in row with its luminance.
func grayRow(row []uint8) {
	for p := row; len(p) >= 4; p = p[4:] {
		gray := luminance(p[0], p[1], p[2])
		p[0], p[1], p[2] = gray, gray, gray
	}
}

// Invert produces an inverted (negated) version of the image.
func Invert(img image.Image) *image.NRGBA {
	src := newScanner(img)
	if src.palette != nil {
		return adjustPalette(src, func(c color.NRGBA) color.NRGBA {
			return color.NRGBA{^c.R, ^c.G, ^c.B, c.A}
		})
	}
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, src.h))
	parallel(0, src.h, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+src.w*4]
			src.scan(0, y, src.w, y+1, row)
			invertRow(row)
		}
	})
	return dst
}

// invertRow inverts the colour channels of a row of NRGBA pixels, two pixels per word, and keeps their alpha.
func invertRow(row []uint8) {
	p := row
	for len(p) >= 8 {
		binary.LittleEndian.PutUint64(p, binary.LittleEndian.Uint64(p)^0x00ffffff00ffffff)
		p = p[8:]
	}
	if len(p) >= 4 {
		p[0], p[1], p[2] = ^p[0], ^p[1], ^p[2]
	}
}

// AdjustSaturation changes the saturation of the image using the percentage parameter and returns the adjusted image.
// The percentage must be in the range (-100, 100).
// The percentage = 0 gives the original image.
// The percentage = 100 gives the image with the saturation value doubled for each pixel.
// The percentage = -100 gives the image with the saturation value zeroed for each pixel (grayscale).
//
// Examples:
//
//	dstImage = imaging.AdjustSaturation(srcImage, 25) // Increase image saturation by 25%.
//	dstImage = imaging.AdjustSaturation(srcImage, -10) // Decrease image saturation by 10%.
func AdjustSaturation(img image.Image, percentage float64) *image.NRGBA {
	if percentage == 0 {
		return Clone(img)
	}

	percentage = min(max(percentage, -100), 100)
	multiplier := 1 + percentage/100

	return adjustColors(img, func(c color.NRGBA) color.NRGBA {
		h, s, l := rgbToHSL(c.R, c.G, c.B)
		s = min(s*multiplier, 1)
		r, g, b := hslToRGB(h, s, l)
		return color.NRGBA{r, g, b, c.A}
	})
}

// AdjustHue changes the hue of the image using the shift parameter (measured in degrees) and returns the adjusted image.
// The shift = 0 (or 360 / -360 / etc.) gives the original image.
// The shift = 180 (or -180) corresponds to a 180° degree rotation of the color wheel and thus gives the image with its hue inverted for each pixel.
//
// Examples:
//
//	dstImage = imaging.AdjustHue(srcImage, 90) // Shift Hue by 90°.
//	dstImage = imaging.AdjustHue(srcImage, -30) // Shift Hue by -30°.
func AdjustHue(img image.Image, shift float64) *image.NRGBA {
	if math.Mod(shift, 360) == 0 {
		return Clone(img)
	}

	summand := shift / 360

	return adjustColors(img, func(c color.NRGBA) color.NRGBA {
		h, s, l := rgbToHSL(c.R, c.G, c.B)
		h += summand
		h -= math.Floor(h)
		r, g, b := hslToRGB(h, s, l)
		return color.NRGBA{r, g, b, c.A}
	})
}

// AdjustContrast changes the contrast of the image using the percentage parameter and returns the adjusted image.
// The percentage must be in range (-100, 100). The percentage = 0 gives the original image.
// The percentage = -100 gives solid gray image.
//
// Examples:
//
//	dstImage = imaging.AdjustContrast(srcImage, -10) // Decrease image contrast by 10%.
//	dstImage = imaging.AdjustContrast(srcImage, 20) // Increase image contrast by 20%.
func AdjustContrast(img image.Image, percentage float64) *image.NRGBA {
	if percentage == 0 {
		return Clone(img)
	}

	percentage = min(max(percentage, -100), 100)
	var lut [256]uint8

	v := (100.0 + percentage) / 100.0
	for i := range 256 {
		switch {
		case 0 <= v && v <= 1:
			lut[i] = clamp((0.5 + (float64(i)/255.0-0.5)*v) * 255.0)
		case 1 < v && v < 2:
			lut[i] = clamp((0.5 + (float64(i)/255.0-0.5)*(1/(2.0-v))) * 255.0)
		default:
			lut[i] = uint8(float64(i)/255.0+0.5) * 255
		}
	}

	return adjustLUT(img, &lut)
}

// AdjustBrightness changes the brightness of the image using the percentage parameter and returns the adjusted image.
// The percentage must be in range (-100, 100). The percentage = 0 gives the original image.
// The percentage = -100 gives solid black image. The percentage = 100 gives solid white image.
//
// Examples:
//
//	dstImage = imaging.AdjustBrightness(srcImage, -15) // Decrease image brightness by 15%.
//	dstImage = imaging.AdjustBrightness(srcImage, 10) // Increase image brightness by 10%.
func AdjustBrightness(img image.Image, percentage float64) *image.NRGBA {
	if percentage == 0 {
		return Clone(img)
	}

	percentage = min(max(percentage, -100), 100)
	var lut [256]uint8

	shift := 255.0 * percentage / 100.0
	for i := range 256 {
		lut[i] = clamp(float64(i) + shift)
	}

	return adjustLUT(img, &lut)
}

// AdjustGamma performs a gamma correction on the image and returns the adjusted image.
// Gamma parameter must be positive. Gamma = 1.0 gives the original image.
// Gamma less than 1.0 darkens the image and gamma greater than 1.0 lightens it.
//
// Example:
//
//	dstImage = imaging.AdjustGamma(srcImage, 0.7)
func AdjustGamma(img image.Image, gamma float64) *image.NRGBA {
	if gamma == 1 {
		return Clone(img)
	}

	e := 1.0 / max(gamma, 0.0001)
	var lut [256]uint8

	for i := range 256 {
		lut[i] = clamp(math.Pow(float64(i)/255.0, e) * 255.0)
	}

	return adjustLUT(img, &lut)
}

// AdjustSigmoid changes the contrast of the image using a sigmoidal function and returns the adjusted image.
// It's a non-linear contrast change useful for photo adjustments as it preserves highlight and shadow detail.
// The midpoint parameter is the midpoint of contrast that must be between 0 and 1, typically 0.5.
// The factor parameter indicates how much to increase or decrease the contrast, typically in range (-10, 10).
// If the factor parameter is positive the image contrast is increased otherwise the contrast is decreased.
//
// Examples:
//
//	dstImage = imaging.AdjustSigmoid(srcImage, 0.5, 3.0) // Increase the contrast.
//	dstImage = imaging.AdjustSigmoid(srcImage, 0.5, -3.0) // Decrease the contrast.
func AdjustSigmoid(img image.Image, midpoint, factor float64) *image.NRGBA {
	b := math.Abs(factor)
	// Both curves round to the identity here. Avoid subtracting nearly equal sigmoid values.
	if b < 1.0/255 {
		return Clone(img)
	}

	var lut [256]uint8
	a := min(max(midpoint, 0), 1)
	sig0 := sigmoid(a, b, 0)
	sig1 := sigmoid(a, b, 1)

	if factor > 0 {
		for i := range 256 {
			x := float64(i) / 255.0
			sigX := sigmoid(a, b, x)
			f := (sigX - sig0) / (sig1 - sig0)
			lut[i] = clamp(f * 255.0)
		}
	} else {
		// The endpoints stay fixed even when sig0 or sig1 rounds to 0 or 1.
		lut[255] = 255
		for i := 1; i < 255; i++ {
			x := float64(i) / 255.0
			arg := (sig1-sig0)*x + sig0
			f := a - math.Log(1.0/arg-1.0)/b
			lut[i] = clamp(f * 255.0)
		}
	}

	return adjustLUT(img, &lut)
}

func sigmoid(a, b, x float64) float64 {
	return 1 / (1 + math.Exp(b*(a-x)))
}

// adjustLUT applies the given lookup table to the colors of the image.
func adjustLUT(img image.Image, lut *[256]uint8) *image.NRGBA {
	src := newScanner(img)
	if src.palette != nil {
		return adjustPalette(src, func(c color.NRGBA) color.NRGBA {
			return color.NRGBA{lut[c.R], lut[c.G], lut[c.B], c.A}
		})
	}
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, src.h))
	parallel(0, src.h, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			row := dst.Pix[y*dst.Stride : y*dst.Stride+src.w*4]
			src.scan(0, y, src.w, y+1, row)
			lutRow(row, lut)
		}
	})
	return dst
}

// lutRow maps the colour channels of each NRGBA pixel in row through lut.
func lutRow(row []uint8, lut *[256]uint8) {
	for p := row; len(p) >= 4; p = p[4:] {
		p[0], p[1], p[2] = lut[p[0]], lut[p[1]], lut[p[2]]
	}
}

// adjustColors applies fn to every pixel, or to each palette colour once for a Paletted image.
func adjustColors(img image.Image, fn func(c color.NRGBA) color.NRGBA) *image.NRGBA {
	src := newScanner(img)
	if src.palette != nil {
		return adjustPalette(src, fn)
	}
	return adjustPixels(src, fn)
}

// adjustPalette applies fn to each colour in a Paletted source's palette, padding included, then scans it.
func adjustPalette(src *scanner, fn func(c color.NRGBA) color.NRGBA) *image.NRGBA {
	for i, c := range src.palette {
		src.palette[i] = fn(c)
	}
	return src.scanAll()
}

// AdjustFunc applies the fn function to each pixel of the img image and returns the adjusted image.
//
// Example:
//
//	dstImage = imaging.AdjustFunc(
//		srcImage,
//		func(c color.NRGBA) color.NRGBA {
//			// Shift the red channel by 16.
//			r := min(int(c.R)+16, 255)
//			return color.NRGBA{uint8(r), c.G, c.B, c.A}
//		}
//	)
func AdjustFunc(img image.Image, fn func(c color.NRGBA) color.NRGBA) *image.NRGBA {
	return adjustPixels(newScanner(img), fn)
}

// adjustPixels applies fn to every pixel of src.
func adjustPixels(src *scanner, fn func(c color.NRGBA) color.NRGBA) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, src.w, src.h))
	parallel(0, src.h, func(q *indices) {
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			i := y * dst.Stride
			src.scan(0, y, src.w, y+1, dst.Pix[i:i+src.w*4])
			for range src.w {
				d := dst.Pix[i : i+4 : i+4]
				r := d[0]
				g := d[1]
				b := d[2]
				a := d[3]
				c := fn(color.NRGBA{r, g, b, a})
				d[0] = c.R
				d[1] = c.G
				d[2] = c.B
				d[3] = c.A
				i += 4
			}
		}
	})
	return dst
}
