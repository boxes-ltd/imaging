package imaging

import (
	"image"
	"sync"
)

// Histogram returns a normalized histogram of an image.
//
// Resulting histogram is represented as an array of 256 floats, where
// histogram[i] is a probability of a pixel being of a particular luminance i.
func Histogram(img image.Image) [256]float64 {
	var mu sync.Mutex
	var histogram [256]float64

	src := newScanner(img)
	if src.w == 0 || src.h == 0 {
		return histogram
	}

	parallel(0, src.h, func(q *indices) {
		var bins [4][256]float64
		scanLine := make([]uint8, src.w*4)
		for y, ok := q.Next(); ok; y, ok = q.Next() {
			src.scan(0, y, src.w, y+1, scanLine)
			countLuminance(&bins, scanLine)
		}
		mu.Lock()
		for k := range bins {
			for i, c := range bins[k] {
				histogram[i] += c
			}
		}
		mu.Unlock()
	})

	total := float64(src.w) * float64(src.h)
	for i := range histogram {
		histogram[i] /= total
	}
	return histogram
}

// countLuminance bins each NRGBA pixel's luminance, rotating over four sets of bins so neighbours don't queue on one.
func countLuminance(bins *[4][256]float64, line []uint8) {
	i := 0
	n := len(line) / 4
	for range n / 4 {
		s := line[i : i+16 : i+16]
		l0 := 0.299*float32(s[0]) + 0.587*float32(s[1]) + 0.114*float32(s[2])
		l1 := 0.299*float32(s[4]) + 0.587*float32(s[5]) + 0.114*float32(s[6])
		l2 := 0.299*float32(s[8]) + 0.587*float32(s[9]) + 0.114*float32(s[10])
		l3 := 0.299*float32(s[12]) + 0.587*float32(s[13]) + 0.114*float32(s[14])
		bins[0][int(l0+0.5)]++
		bins[1][int(l1+0.5)]++
		bins[2][int(l2+0.5)]++
		bins[3][int(l3+0.5)]++
		i += 16
	}
	for k := range n % 4 {
		s := line[i : i+3 : i+3]
		l := 0.299*float32(s[0]) + 0.587*float32(s[1]) + 0.114*float32(s[2])
		bins[k][int(l+0.5)]++
		i += 4
	}
}
