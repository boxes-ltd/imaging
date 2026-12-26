package imaging

import (
	"fmt"
	"image"
	"runtime"
	"runtime/debug"
	"sync"
	"sync/atomic"
)

var maxProcs atomic.Int64

// SetMaxProcs limits the number of concurrent processing goroutines to the given value.
// A value <= 0 clears the limit.
func SetMaxProcs(value int) {
	maxProcs.Store(int64(value))
}

// indices hands out the indices of a parallel run one at a time, to whichever goroutine asks next.
type indices struct {
	next     atomic.Int64
	stop     int64
	workers  sync.WaitGroup
	panicked atomic.Pointer[workerPanic]
}

// Next claims the next unprocessed index; ok is false once every index has been claimed.
func (q *indices) Next() (i int, ok bool) {
	n := q.next.Add(1) - 1
	return int(n), n < q.stop
}

// finish ends a worker; a panic stops the other workers and is kept for the caller.
func (q *indices) finish() {
	if v := recover(); v != nil {
		q.next.Store(q.stop)
		q.panicked.CompareAndSwap(nil, &workerPanic{value: v, stack: debug.Stack()})
	}
	q.workers.Done()
}

// workerPanic carries a worker goroutine's panic to the caller, with the worker's stack.
type workerPanic struct {
	value any
	stack []byte
}

func (p *workerPanic) Error() string {
	return fmt.Sprintf("%v\n\n%s", p.value, p.stack)
}

func (p *workerPanic) Unwrap() error {
	err, _ := p.value.(error)
	return err
}

// workers returns how many goroutines parallel runs for count items.
func workers(count int) int {
	procs := min(runtime.GOMAXPROCS(0), count)
	if limit := int(maxProcs.Load()); limit > 0 {
		procs = min(procs, limit)
	}
	return procs
}

// parallel calls fn from several goroutines; together their q.Next calls visit each index in [start, stop) once.
func parallel(start, stop int, fn func(q *indices)) {
	count := stop - start
	if count < 1 {
		return
	}

	procs := workers(count)
	q := &indices{stop: int64(stop)}
	q.next.Store(int64(start))

	// Not WaitGroup.Go: it wraps the closure in a second one, an extra allocation per goroutine.
	q.workers.Add(procs)
	for range procs {
		go func() {
			defer q.finish()
			fn(q)
		}()
	}
	q.workers.Wait()
	if p := q.panicked.Load(); p != nil {
		panic(p)
	}
}

// absint returns the absolute value of i.
func absint(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// clamp rounds and clamps float64 value to fit into uint8.
func clamp(x float64) uint8 {
	return uint8(min(max(int64(x+0.5), 0), 255))
}

// reverse reverses the order of the 4-byte pixels in pix.
func reverse(pix []uint8) {
	for i, j := 0, len(pix)-4; i < j; i, j = i+4, j-4 {
		a, b := (*[4]uint8)(pix[i:]), (*[4]uint8)(pix[j:])
		*a, *b = *b, *a
	}
}

func toNRGBA(img image.Image) *image.NRGBA {
	if v := nrgbaView(img); v != nil {
		return v
	}
	return Clone(img)
}

// nrgbaView returns img's pixels as a zero-origin NRGBA without copying, or nil; callers must not write to it.
func nrgbaView(img image.Image) *image.NRGBA {
	switch img := img.(type) {
	case *image.NRGBA:
		return &image.NRGBA{Pix: img.Pix, Stride: img.Stride, Rect: image.Rectangle{Max: scanSize(img.Rect)}}
	case *image.RGBA:
		if img.Opaque() {
			return &image.NRGBA{Pix: img.Pix, Stride: img.Stride, Rect: image.Rectangle{Max: scanSize(img.Rect)}}
		}
	}
	return nil
}

// unit[i] is i/255, a channel value as a fraction.
var unit = func() (t [256]float64) {
	for i := range t {
		t[i] = float64(i) / 255
	}
	return t
}()

// rgbToHSL converts a color from RGB to HSL.
func rgbToHSL(r, g, b uint8) (float64, float64, float64) {
	top, bottom := max(r, g, b), min(r, g, b)
	hi, lo := unit[top], unit[bottom]

	l := (hi + lo) / 2

	if top == bottom {
		return 0, 0, l
	}

	var h, s float64
	d := hi - lo
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}

	rr, gg, bb := unit[r], unit[g], unit[b]
	switch top {
	case r:
		h = (gg - bb) / d
		if g < b {
			h += 6
		}
	case g:
		h = (bb-rr)/d + 2
	default:
		h = (rr-gg)/d + 4
	}
	h /= 6

	return h, s, l
}

// hslToRGB converts a color from HSL to RGB.
func hslToRGB(h, s, l float64) (uint8, uint8, uint8) {
	var r, g, b float64
	if s == 0 {
		v := clamp(l * 255)
		return v, v, v
	}

	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q

	r = hueToRGB(p, q, h+1/3.0)
	g = hueToRGB(p, q, h)
	b = hueToRGB(p, q, h-1/3.0)

	return clamp(r * 255), clamp(g * 255), clamp(b * 255)
}

func hueToRGB(p, q, t float64) float64 {
	if t < 0 {
		t++
	}
	if t > 1 {
		t--
	}
	if t < 1/6.0 {
		return p + (q-p)*6*t
	}
	if t < 1/2.0 {
		return q
	}
	if t < 2/3.0 {
		return p + (q-p)*(2/3.0-t)*6
	}
	return p
}
