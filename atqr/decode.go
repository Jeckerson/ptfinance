package atqr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // phone photos
	_ "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/makiuchi-d/gozxing"
	multiqr "github.com/makiuchi-d/gozxing/multi/qrcode"
	_ "golang.org/x/image/webp" // some phones and messaging apps save it

	"github.com/Jeckerson/ptfinance/internal/poppler"
)

// Errors of reading a file.
var (
	ErrNoCode    = errors.New("atqr: no invoice QR code was found")
	ErrNoPDFTool = errors.New("atqr: pdftoppm isn't installed: PDFs can't be read")
	ErrImage     = errors.New("atqr: not a JPEG, PNG, WebP, HEIC or PDF file")
	ErrTooLarge  = errors.New("atqr: the image has too many pixels to read")
)

// MaxPixels is the largest image read, a PDF's rendered page included: far past a phone's photo (12–48 MP) or an A4
// page at 600 dpi (35 MP). A crafted header could otherwise make image.Decode allocate gigabytes before anything is
// read.
const MaxPixels = 50_000_000

// DefaultBudget is how long a Reader with no Budget of its own keeps trying on one image.
const DefaultBudget = 2500 * time.Millisecond

var hints = map[gozxing.DecodeHintType]any{gozxing.DecodeHintType_TRY_HARDER: true}

// Reader finds invoice codes in files. Its zero value reads photos and scans (JPEG, PNG, WebP), and PDFs with the
// pdftoppm on the PATH (poppler-utils). It is safe for concurrent use.
type Reader struct {
	// Budget is how long to keep trying on one image (0: DefaultBudget). One try isn't interrupted, so a call can
	// take a little longer.
	Budget time.Duration
	// PDFToPPM is pdftoppm's path ("" looks it up on the PATH). It runs with a minimal environment: the file it
	// parses may come from a stranger, so it never sees the caller's other variables.
	PDFToPPM string
	// PDF renders a PDF's first pages, in order, each a PNG or JPEG (nil: pdftoppm on this machine). Set it to parse
	// strangers' files somewhere else, such as a sandbox. Pages past the second are ignored.
	PDF func(ctx context.Context, pdf []byte) ([][]byte, error)
	// HEIC converts an iPhone's photo to JPEG or PNG (nil: HEIC files give ErrImage).
	HEIC func(ctx context.Context, heic []byte) ([]byte, error)
}

func (r Reader) budget() time.Duration {
	if r.Budget > 0 {
		return r.Budget
	}
	return DefaultBudget
}

// Decode reads the first invoice code of a file: a photo, or a PDF's pages 1 and 2 (rendered by pdftoppm at 200 dpi).
// It returns the code's text, for Parse or Read.
func (r Reader) Decode(ctx context.Context, data []byte) (string, error) {
	codes, err := r.decode(ctx, data, false)
	if err != nil {
		return "", err
	}
	return codes[0], nil
}

// DecodeAll reads every invoice code of a file, in page order, the first being Decode's: a bill can hold several
// invoices, each with its code (a water bill with its waste collection invoice). Once a code is read,
// a PDF's other page is tried only as it is and with more contrast: a second code of a printed document reads at
// once, and a page with none doesn't take the whole Budget.
func (r Reader) DecodeAll(ctx context.Context, data []byte) ([]string, error) {
	return r.decode(ctx, data, true)
}

func (r Reader) decode(ctx context.Context, data []byte, all bool) ([]string, error) {
	switch {
	case bytes.HasPrefix(data, []byte("%PDF")):
		return r.decodePDF(ctx, data, all)
	case isHEIC(data):
		if r.HEIC == nil {
			return nil, ErrImage
		}
		jpg, err := r.HEIC(ctx, data)
		if err != nil {
			return nil, err
		}
		data = jpg
	}
	img, err := open(data)
	if err != nil {
		return nil, err
	}
	return r.decodeImage(ctx, img)
}

// open decodes an image once its header says it has at most MaxPixels.
func open(data []byte) (image.Image, error) {
	if bytes.HasPrefix(data, []byte("P5")) {
		return openPGM(data)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, ErrImage
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return nil, ErrTooLarge
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrImage
	}
	return img, nil
}

// openPGM reads the grey bitmaps pdftoppm writes: "P5", the width, the height and 255, then a byte per pixel.
func openPGM(data []byte) (image.Image, error) {
	var w, h, depth int
	r := bytes.NewReader(data)
	if _, err := fmt.Fscanf(r, "P5\n%d %d\n%d\n", &w, &h, &depth); err != nil || w <= 0 || h <= 0 || depth != 255 {
		return nil, ErrImage
	}
	if w > MaxPixels || h > MaxPixels || int64(w)*int64(h) > MaxPixels {
		return nil, ErrTooLarge
	}
	pix := data[len(data)-r.Len():]
	if len(pix) < w*h {
		return nil, ErrImage
	}
	return &image.Gray{Pix: pix[:w*h], Stride: w, Rect: image.Rect(0, 0, w, h)}, nil
}

// isHEIC: an ISO media file ("ftyp" at 4) of one of HEIF's brands.
func isHEIC(b []byte) bool {
	if len(b) < 12 || string(b[4:8]) != "ftyp" {
		return false
	}
	switch string(b[8:12]) {
	case "heic", "heix", "hevc", "hevx", "heim", "heis", "mif1", "msf1":
		return true
	}
	return false
}

// large is the long side above which an image is tried smaller first: a whole page scanned at 300 dpi (3508) or a
// phone's full-size photo (4032). A full-size try that fails takes a large part of the budget on a slow machine, and
// the smaller copy is also the one that reads a receipt printer's dots.
const large = 2000

// DecodeImage finds the invoice code in a photo or scan. It tries the image as it is, with more contrast, softened,
// turned, resized, and in overlapping crops (a small code on a busy page), until one reads or the budget runs out. A
// large image is tried at 1600 and 2400 pixels first, then turned at 1600, and only then at its full size.
func (r Reader) DecodeImage(ctx context.Context, img image.Image) (string, error) {
	codes, err := r.decodeImage(ctx, img)
	if err != nil {
		return "", err
	}
	return codes[0], nil
}

// decodeImage is DecodeImage's every code: those the first try that reads any finds.
func (r Reader) decodeImage(ctx context.Context, img image.Image) ([]string, error) {
	deadline := time.Now().Add(r.budget())
	over := func() bool { return ctx.Err() != nil || time.Now().After(deadline) }
	none := func() error { // why nothing was read: the caller stopped, or there is no code
		if err := ctx.Err(); err != nil {
			return err
		}
		return ErrNoCode
	}
	gray := toGray(img)
	stretched := stretch(gray)
	try := func(g *image.Gray) ([]string, bool) {
		if over() {
			return nil, false
		}
		return find(g)
	}
	candidates := []func() *image.Gray{
		func() *image.Gray { return gray },
		func() *image.Gray { return stretched },
		func() *image.Gray { return soften(stretched) },
		func() *image.Gray { return fit(stretched, 1600) },
		func() *image.Gray { return rotate90(stretched) },
		func() *image.Gray { return rotate90(rotate90(stretched)) },
		func() *image.Gray { return rotate90(rotate90(rotate90(stretched))) },
	}
	if b := gray.Bounds(); max(b.Dx(), b.Dy()) > large {
		small := fit(stretched, 1600)
		candidates = []func() *image.Gray{
			func() *image.Gray { return small },
			func() *image.Gray { return fit(stretched, 2400) },
			func() *image.Gray { return rotate90(small) },
			func() *image.Gray { return rotate90(rotate90(small)) },
			func() *image.Gray { return rotate90(rotate90(rotate90(small))) },
			func() *image.Gray { return soften(stretched) }, // of the three at full size, the one that reads most
			func() *image.Gray { return gray },
			func() *image.Gray { return stretched },
		}
	}
	for _, c := range candidates {
		if codes, ok := try(c()); ok {
			return codes, nil
		}
		if over() {
			return nil, none()
		}
	}
	base := fit(stretched, 2400)
	for _, n := range []int{2, 3} {
		for _, part := range crops(base.Bounds(), n) {
			if over() {
				return nil, none()
			}
			if codes, ok := try(fit(crop(base, part), 1200)); ok {
				return codes, nil
			}
		}
	}
	return nil, none()
}

// find returns the invoice codes among the QR codes in g, each once; false when there is none.
func find(g *image.Gray) ([]string, bool) {
	bmp, err := gozxing.NewBinaryBitmapFromImage(g)
	if err != nil {
		return nil, false
	}
	results, err := multiqr.NewQRCodeMultiReader().DecodeMultiple(bmp, hints)
	if err != nil {
		return nil, false
	}
	var codes []string
	for _, r := range results {
		codes = addNew(codes, r.GetText())
	}
	return codes, len(codes) > 0
}

// addNew appends the invoice codes of texts that codes hasn't got.
func addNew(codes []string, texts ...string) []string {
	for _, t := range texts {
		if IsATCode(t) && !slices.Contains(codes, t) {
			codes = append(codes, t)
		}
	}
	return codes
}

// toGray returns a compact grey copy (origin 0,0, no row padding: every step here walks Pix directly).
func toGray(img image.Image) *image.Gray {
	b := img.Bounds()
	if g, ok := img.(*image.Gray); ok && b.Min == (image.Point{}) && g.Stride == b.Dx() && len(g.Pix) == b.Dx()*b.Dy() {
		return g
	}
	g := image.NewGray(image.Rect(0, 0, b.Dx(), b.Dy()))
	switch src := img.(type) {
	case *image.Gray:
		for y := 0; y < b.Dy(); y++ {
			copy(g.Pix[y*g.Stride:(y+1)*g.Stride], src.Pix[src.PixOffset(b.Min.X, b.Min.Y+y):])
		}
		return g
	case *image.YCbCr:
		// A JPEG (a photo, a scan, an iPhone's photo once converted): its Y is the grey already, and copying it
		// takes milliseconds where converting each pixel takes most of a second on a 300 dpi page.
		for y := 0; y < b.Dy(); y++ {
			copy(g.Pix[y*g.Stride:(y+1)*g.Stride], src.Y[src.YOffset(b.Min.X, b.Min.Y+y):])
		}
		return g
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			g.SetGray(x, y, color.GrayModel.Convert(img.At(b.Min.X+x, b.Min.Y+y)).(color.Gray))
		}
	}
	return g
}

// stretch spreads the grey levels between the 2nd and 98th percentile over 0–255.
func stretch(g *image.Gray) *image.Gray {
	var hist [256]int
	for _, p := range g.Pix {
		hist[p]++
	}
	total, lo, hi, acc := len(g.Pix), 0, 255, 0
	for i := 0; i < 256; i++ {
		acc += hist[i]
		if acc > total/50 {
			lo = i
			break
		}
	}
	acc = 0
	for i := 255; i >= 0; i-- {
		acc += hist[i]
		if acc > total/50 {
			hi = i
			break
		}
	}
	if hi <= lo+1 {
		return g
	}
	var level [256]uint8
	for i := range level {
		level[i] = uint8(max(0, min(255, (i-lo)*255/(hi-lo))))
	}
	out := image.NewGray(g.Rect)
	for i, p := range g.Pix {
		out.Pix[i] = level[p]
	}
	return out
}

// soften blurs by 1.4 pixels: a Gaussian, as the weights 1 8 28 56 70 56 28 8 1 across and then down. A receipt printer
// leaves white specks in a code's black squares, 5 or 6 pixels wide in a 300 dpi scan. This closes them and leaves the
// squares apart. The outer 4 pixels aren't blurred that way: a code has a quiet zone there.
func soften(g *image.Gray) *image.Gray {
	const r = 4
	w, h := g.Rect.Dx(), g.Rect.Dy()
	across, out := image.NewGray(g.Rect), image.NewGray(g.Rect)
	copy(across.Pix, g.Pix)
	for y := 0; y < h; y++ {
		from, to := g.Pix[y*w:(y+1)*w], across.Pix[y*w:(y+1)*w]
		for x := r; x < w-r; x++ {
			to[x] = weigh(from[x-4], from[x-3], from[x-2], from[x-1], from[x], from[x+1], from[x+2], from[x+3], from[x+4])
		}
	}
	copy(out.Pix, across.Pix)
	for y := r; y < h-r; y++ {
		row := func(d int) []uint8 { return across.Pix[(y+d)*w : (y+d+1)*w] }
		a, b, c, d, e, f, g, h, i := row(-4), row(-3), row(-2), row(-1), row(0), row(1), row(2), row(3), row(4)
		to := out.Pix[y*w : (y+1)*w]
		for x := range to {
			to[x] = weigh(a[x], b[x], c[x], d[x], e[x], f[x], g[x], h[x], i[x])
		}
	}
	return out
}

// weigh is soften's average of nine pixels in a line, e the middle one.
func weigh(a, b, c, d, e, f, g, h, i uint8) uint8 {
	return uint8((uint(a) + uint(i) + 8*(uint(b)+uint(h)) + 28*(uint(c)+uint(g)) + 56*(uint(d)+uint(f)) + 70*uint(e) + 128) >> 8)
}

func rotate90(g *image.Gray) *image.Gray {
	b := g.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dy(), b.Dx()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.Pix[x*out.Stride+(b.Dy()-1-y)] = g.Pix[y*g.Stride+x]
		}
	}
	return out
}

// fit resizes so the long side is about n pixels (area average down, nearest up).
func fit(g *image.Gray, n int) *image.Gray {
	b := g.Bounds()
	long := max(b.Dx(), b.Dy())
	if long == 0 || abs(long-n) < n/10 {
		return g
	}
	w, h := b.Dx()*n/long, b.Dy()*n/long
	if w == 0 || h == 0 {
		return g
	}
	out := image.NewGray(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		y0, y1 := y*b.Dy()/h, max((y+1)*b.Dy()/h, y*b.Dy()/h+1)
		for x := 0; x < w; x++ {
			x0, x1 := x*b.Dx()/w, max((x+1)*b.Dx()/w, x*b.Dx()/w+1)
			sum, cnt := 0, 0
			for yy := y0; yy < y1; yy++ {
				row := yy * g.Stride
				for xx := x0; xx < x1; xx++ {
					sum += int(g.Pix[row+xx])
					cnt++
				}
			}
			out.Pix[y*out.Stride+x] = uint8(sum / cnt)
		}
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// crops splits r into n×n overlapping parts (each half again as large as a cell).
func crops(r image.Rectangle, n int) []image.Rectangle {
	cw, ch := r.Dx()/n, r.Dy()/n
	var out []image.Rectangle
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			out = append(out, image.Rect(i*cw-cw/4, j*ch-ch/4, (i+1)*cw+cw/4, (j+1)*ch+ch/4).Intersect(r))
		}
	}
	return out
}

func crop(g *image.Gray, r image.Rectangle) *image.Gray {
	out := image.NewGray(image.Rect(0, 0, r.Dx(), r.Dy()))
	for y := 0; y < r.Dy(); y++ {
		copy(out.Pix[y*out.Stride:y*out.Stride+r.Dx()], g.Pix[(r.Min.Y+y)*g.Stride+r.Min.X:])
	}
	return out
}

// maxPages is how many pages of a PDF are read: an invoice prints its code on the first or the last, and most have two.
const maxPages = 2

func (r Reader) decodePDF(ctx context.Context, data []byte, all bool) ([]string, error) {
	render := r.PDF
	if render == nil {
		render = r.pdftoppm
	}
	pages, err := render(ctx, data)
	if err != nil {
		return nil, err
	}
	var codes []string
	for _, p := range pages[:min(len(pages), maxPages)] {
		img, err := open(p)
		if err != nil {
			continue // a page too large to read, or one that wasn't finished: the other may have the code
		}
		if len(codes) > 0 { // DecodeAll, a code read already: this page as it is and with more contrast only
			g := toGray(img)
			for _, try := range []*image.Gray{g, stretch(g)} {
				if more, ok := find(try); ok {
					codes = addNew(codes, more...)
					break
				}
			}
			continue
		}
		got, err := r.decodeImage(ctx, img)
		if err != nil && !errors.Is(err, ErrNoCode) {
			return nil, err
		}
		codes = addNew(codes, got...)
		if len(codes) > 0 && !all {
			return codes, nil
		}
	}
	if len(codes) == 0 {
		return nil, ErrNoCode
	}
	return codes, nil
}

// pdftoppm renders the first maxPages pages at 200 dpi, in grey and uncompressed: writing them as PNG takes it far
// longer than drawing them (3.7 s against 0.2 s for two pages of text on a Raspberry Pi).
func (r Reader) pdftoppm(ctx context.Context, data []byte) ([][]byte, error) {
	bin := r.PDFToPPM
	if bin == "" {
		bin = "pdftoppm"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return nil, ErrNoPDFTool
	}
	dir, err := os.MkdirTemp("", "atqr-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, data, 0o600); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "-r", "200", "-f", "1", "-l", strconv.Itoa(maxPages), "-gray", in, filepath.Join(dir, "page"))
	cmd.Env = poppler.Env()
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("atqr: pdftoppm: %w: %s", err, bytes.TrimSpace(out))
	}
	names, err := filepath.Glob(filepath.Join(dir, "page*.pgm"))
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	var pages [][]byte
	for _, n := range names {
		if fi, err := os.Stat(n); err != nil || fi.Size() > MaxPixels+64 {
			continue // a page drawn metres wide isn't an invoice's
		}
		b, err := os.ReadFile(n)
		if err != nil {
			return nil, err
		}
		pages = append(pages, b)
	}
	return pages, nil
}
