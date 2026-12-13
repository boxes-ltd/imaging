# imaging

Go image-processing library, module `github.com/boxes-ltd/imaging`: a maintained fork of `disintegration/imaging`. Every
image-processing operation takes any `image.Image` and returns a new `*image.NRGBA`; `Histogram`, `Decode`, `Open`,
`Encode` and `Save` return their own types. The Go floor is in `go.mod`.

## Layout

| File | Holds |
|------|-------|
| `io.go` | `Decode`, `Open`, `Encode`, `Save`, formats, EXIF orientation (JPEG and WebP) |
| `resize.go` | `Resize`, `Fit`, `Fill`, `Thumbnail`, resample filters |
| `transform.go` | flips, transposes, 90-degree rotations, `Rotate` |
| `tools.go` | `New`, `Clone`, crops, `Paste`, `Overlay` |
| `adjust.go`, `histogram.go` | colour adjustments, `Histogram` |
| `effects.go`, `convolution.go` | `Blur`, `Sharpen`, `Convolve3x3`, `Convolve5x5` |
| `scanner.go` | reading pixels from every standard image type into NRGBA rows |
| `utils.go` | the `parallel` worker pool and small helpers |
| `pin_test.go`, `testdata/pins*.txt` | exact-output pins (see below) |
| `bench_test.go` and `Benchmark*` in each test file | benchmarks |

## Build, test, lint

```bash
go build ./...
go test ./...
go test -race ./...
GOARCH=386 go test ./...    # int overflow on 32-bit
GOAMD64=v3 go test ./...    # fused multiply-add on amd64
golangci-lint run
```

Lint also enforces formatting: gofumpt, gci and golines at 120 columns. CI runs lint, the tests with `-race` on Linux
amd64, and the tests with `-race` on macOS arm64.

## Compatibility

- v1's exported API is fixed. Removing or renaming an exported identifier, or changing a signature, needs a new major
  version.
- New exported functions and types are fine in a minor release.
- An existing function's output changes only to fix a bug, and the changelog says so.
- The Go floor rises only when a dependency requires it, in a minor release.

## Test first

- New behaviour and bug fixes start with a failing test. Watch it fail for the right reason: a compile error is not a
  red step. For a bug, the test reproduces it first and stays as a guard.
- Cover the edges on every change: empty images (0xN, Nx0, 0x0), odd sizes, non-zero and negative origins, every
  standard image type, and extreme or invalid parameters (NaN, ±Inf, negative, zero).
- If tests came after the code, audit them: break one behaviour at a time in a copy loaded with `go test -overlay`, so
  the tree is never touched, and check that a test fails. The overlay is a JSON file mapping each real path to its
  stand-in, `{"Replace": {"/abs/repo/resize.go": "/abs/tmp/resize.go"}}`, passed as
  `go test -overlay=/abs/tmp/overlay.json -run TestX .`; a stand-in for a path that doesn't exist adds a file.

## Exact output: pins and golden images

- `TestPins` hashes the exact output of every image-processing operation on every standard image type, at an odd size
  with a negative origin. `testdata/pins.txt` holds amd64 without fused multiply-add, `testdata/pins_arm64.txt` holds
  arm64, and other builds skip. `Decode` and `Encode` are not pinned; their own tests cover them.
- An optimisation must not change a pin. If one changes, find out why before going further.
- A deliberate output change, such as a bug fix, re-records both files with `go test -run TestPins -update-pins`, once
  on amd64 and once on arm64. The PR names the pins that changed and why.
- Golden tests compare against images in `testdata`, allowing a difference of 1 on builds whose float rounding differs
  from amd64's (`compareNRGBAGolden`).

## Benchmarking and optimising

- Measure every change with `benchstat` (`golang.org/x/perf/cmd/benchstat`), at least 10 samples a side, with
  `-benchmem`.
- Interleave old and new: build both test binaries with `go test -c`, alternate them (for example 5 rounds of
  `-test.count 2` each), then run `benchstat old.txt new.txt`. Back-to-back runs pick up thermal and load drift.
- Compare each step with the one before it, and run the whole suite before calling a change done: `BenchmarkOps`
  covers the main operations on representative source types, alongside each function's own benchmarks.
- Code layout moves benchmarks too. Adding or removing code shifts the alignment of the code after it, and can make an
  untouched benchmark several percent slower or faster. Before trusting a regression in code you didn't change, rebuild
  with a small `//go:noinline` padding function added as a new file through `-overlay` (named to sort at the start or
  end of the package, such as `a_pad.go` or `zz_pad.go`), and
  measure again: if the regression moves with the padding, it is layout, not your change.
- Keep a change only if it measures faster, or saves memory or allocations without costing time. Report regressions as
  well as gains.
- Put hot inner loops in standalone functions rather than closures, which spill loop counters. Don't use
  `sync.WaitGroup.Go` in the worker pool (it allocates per goroutine). Benchmark `go fix` suggestions before taking
  them.

## Concurrency

`parallel` hands out row or column indices from an atomic counter to at most `GOMAXPROCS` workers (`SetMaxProcs` lowers
the limit). A worker's panic stops the others and is raised again on the caller as a `*workerPanic`, which carries the
original value and the worker's stack. Any new goroutine must hand its panics back the same way.

## Review, commits and PRs

- Review every branch before opening its PR, and again after fixing findings that add code. Check empty images and
  32-bit overflow every time.
- Commit subjects use a conventional prefix (`feat`, `fix`, `perf`, `test`, `docs`, `build`, `refactor`, `ci`) and a
  sentence-case summary of the change. One feature per PR; PRs are squash-merged.
- A PR description says what changed and why, names the test that failed before, and gives `benchstat` numbers for
  performance work. When it addresses something raised on `disintegration/imaging`, link that issue or PR by its full
  URL.
- Every user-facing change adds a line under "Unreleased" in `CHANGELOG.md`, in the same PR, in the Keep a Changelog
  sections (Added, Changed, Fixed, Security). The README keeps a short summary and the performance table, which
  performance PRs update, without facts that go stale.
- Keep comments short: one line where possible.
