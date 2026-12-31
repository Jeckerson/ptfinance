package atqr_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"

	"github.com/Jeckerson/ptfinance/atqr"
)

// code draws a QR code of text, size pixels wide (with its quiet zone).
func code(t *testing.T, text string, size int) *image.Gray {
	t.Helper()
	m, err := qrcode.NewQRCodeWriter().Encode(text, gozxing.BarcodeFormat_QR_CODE, size, size, nil)
	if err != nil {
		t.Fatal(err)
	}
	g := image.NewGray(image.Rect(0, 0, m.GetWidth(), m.GetHeight()))
	for y := 0; y < m.GetHeight(); y++ {
		for x := 0; x < m.GetWidth(); x++ {
			if !m.Get(x, y) {
				g.Pix[y*g.Stride+x] = 255
			}
		}
	}
	return g
}

// page puts img on a w×h "invoice": light paper with grey text-like noise.
func page(img image.Image, w, h, x, y int) *image.Gray {
	g := image.NewGray(image.Rect(0, 0, w, h))
	r := rand.New(rand.NewPCG(1, 2))
	for i := range g.Pix {
		g.Pix[i] = 235
		if r.IntN(40) == 0 {
			g.Pix[i] = uint8(60 + r.IntN(80))
		}
	}
	if img == nil {
		return g
	}
	b := img.Bounds()
	for yy := 0; yy < b.Dy(); yy++ {
		for xx := 0; xx < b.Dx(); xx++ {
			g.Set(x+xx, y+yy, img.At(b.Min.X+xx, b.Min.Y+yy))
		}
	}
	return g
}

func lowContrast(g *image.Gray) *image.Gray {
	out := image.NewGray(g.Rect)
	for i, p := range g.Pix {
		out.Pix[i] = 110 + p/5 // black → 110, white → 161
	}
	return out
}

func turned(g *image.Gray) *image.Gray {
	b := g.Bounds()
	out := image.NewGray(image.Rect(0, 0, b.Dy(), b.Dx()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			out.SetGray(b.Dy()-1-y, x, color.Gray{Y: g.Pix[y*g.Stride+x]})
		}
	}
	return out
}

func jpegQ60(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 60}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// reader is the zero Reader with more time under the race detector, which slows decoding several times over.
func reader(budget time.Duration) atqr.Reader {
	if raceEnabled {
		budget = 30 * time.Second
	}
	return atqr.Reader{Budget: budget}
}

func TestDecodePhotos(t *testing.T) {
	r := reader(0)
	for name, img := range map[string]image.Image{
		"clean":                  code(t, standard, 400),
		"turned 90°":             turned(page(code(t, standard, 400), 1200, 1600, 600, 1000)),
		"low contrast":           lowContrast(page(code(t, standard, 400), 1200, 1600, 100, 100)),
		"small code, large page": page(code(t, standard, 260), 3000, 4000, 2600, 3600),
	} {
		start := time.Now()
		got, err := r.DecodeImage(t.Context(), img)
		if err != nil || got != standard {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		if d := time.Since(start); d > 3*time.Second && !raceEnabled {
			t.Errorf("%s took %v", name, d)
		}
	}
	// A phone photo saved as JPEG at quality 60.
	got, err := r.Decode(t.Context(), jpegQ60(t, page(code(t, mixed, 500), 1500, 2000, 800, 1300)))
	if err != nil || got != mixed {
		t.Errorf("JPEG q60: %q, %v", got, err)
	}
	// A QR code that isn't an invoice's (a payment link) doesn't count.
	if _, err := r.DecodeImage(t.Context(), page(code(t, "https://example.com/pay", 400), 1000, 1000, 300, 300)); !errors.Is(err, atqr.ErrNoCode) {
		t.Errorf("other QR = %v", err)
	}
	if _, err := r.Decode(t.Context(), pngOf(t, image.NewGray(image.Rect(0, 0, 300, 300)))); !errors.Is(err, atqr.ErrNoCode) {
		t.Errorf("no code = %v", err)
	}
	if _, err := r.Decode(t.Context(), []byte("not an image")); !errors.Is(err, atqr.ErrImage) {
		t.Errorf("not an image = %v", err)
	}
}

// colour is a colour JPEG of g, as a scanner or a phone saves it (YCbCr, not grey).
func colour(t *testing.T, g *image.Gray) []byte {
	t.Helper()
	c := image.NewRGBA(g.Rect)
	for i, p := range g.Pix {
		copy(c.Pix[4*i:], []byte{p, p, p, 255})
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, c, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A whole page scanned at 300 dpi and a phone's full-size photo read early: on a slow machine each full-size try that
// fails costs 0.3 s or more, so the smaller copies go first. The budget here is well under the default for that.
// Codes are 3 cm, the law's least (Portaria 195/2020), so 354 pixels at 300 dpi.
func TestDecodeLargeScansEarly(t *testing.T) {
	r := reader(time.Second)
	for name, img := range map[string][]byte{
		"A4 at 300 dpi, a laser-printed invoice": colour(t, page(code(t, standard, 354), 2480, 3508, 1900, 200)),
		"12 MP phone photo, sideways":            colour(t, turned(page(code(t, mixed, 520), 3024, 4032, 1200, 1700))),
		"a long receipt at 300 dpi":              colour(t, page(code(t, standard, 354), 960, 4200, 300, 3600)),
	} {
		start := time.Now()
		got, err := r.Decode(t.Context(), img)
		if err != nil || (got != standard && got != mixed) {
			t.Errorf("%s: %q, %v", name, got, err)
		}
		t.Logf("%s: %v", name, time.Since(start))
	}
}

// specked is a code as a receipt printer leaves it: white specks inside its black squares, more of them where the paper
// is rough, and edges that waver.
func specked(g *image.Gray, share float64) *image.Gray {
	r := rand.New(rand.NewPCG(3, 4))
	out := image.NewGray(g.Rect)
	copy(out.Pix, g.Pix)
	for i, p := range g.Pix {
		if p == 0 {
			out.Pix[i] = uint8(30 + r.IntN(50))
			if r.Float64() < share {
				out.Pix[i] = uint8(170 + r.IntN(80))
			}
		}
	}
	return out
}

// A receipt's code at 300 dpi, its squares 5 pixels wide and full of white specks: it reads softened only.
func TestDecodeSpeckledReceipt(t *testing.T) {
	for _, share := range []float64{0.25, 0.3, 0.35} {
		for name, img := range map[string]*image.Gray{
			"a long receipt":     page(specked(code(t, standard, 354), share), 930, 7100, 300, 6600),
			"a photo of its end": page(specked(code(t, standard, 354), share), 960, 1400, 300, 700),
		} {
			start := time.Now()
			got, err := reader(0).DecodeImage(t.Context(), img)
			if err != nil || got != standard {
				t.Errorf("%s, %v of the black is white: %q, %v", name, share, got, err)
			}
			t.Logf("%s, %v: %v", name, share, time.Since(start))
		}
	}
}

// heic is the start of an iPhone photo: an ISO media file of brand heic (the rest doesn't matter to the test).
var heic = append([]byte{0, 0, 0, 24, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'}, make([]byte, 64)...)

func TestDecodeHEICThroughTheConverter(t *testing.T) {
	jpg := jpegQ60(t, page(code(t, exempt, 400), 1200, 1600, 700, 1100))
	var got []byte
	r := reader(0)
	r.HEIC = func(_ context.Context, b []byte) ([]byte, error) { got = b; return jpg, nil }
	text, err := r.Decode(t.Context(), heic)
	if err != nil || text != exempt || !bytes.Equal(got, heic) {
		t.Errorf("HEIC: %q, %v (converter got %d bytes)", text, err, len(got))
	}
	if _, err := (atqr.Reader{}).Decode(t.Context(), heic); !errors.Is(err, atqr.ErrImage) {
		t.Errorf("HEIC without a converter = %v", err)
	}
	broken := errors.New("heif-convert: broken")
	r.HEIC = func(context.Context, []byte) ([]byte, error) { return nil, broken }
	if _, err := r.Decode(t.Context(), heic); !errors.Is(err, broken) {
		t.Errorf("converter failing = %v", err)
	}
}

// pdfOf is a PDF of these pictures, one to an A4 page: the least a PDF needs (a JPEG as the page's only object).
func pdfOf(t *testing.T, pages ...*image.Gray) []byte {
	t.Helper()
	var b bytes.Buffer
	var offsets []int
	obj := func(body string) {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offsets), body)
	}
	b.WriteString("%PDF-1.4\n")
	var kids strings.Builder
	for i := range pages {
		fmt.Fprintf(&kids, "%d 0 R ", 3+3*i)
	}
	obj("<</Type/Catalog/Pages 2 0 R>>")
	obj(fmt.Sprintf("<</Type/Pages/Count %d/Kids[%s]>>", len(pages), kids.String()))
	for i, p := range pages {
		n := 3 + 3*i
		draw := "595 0 0 842 0 0 cm /I Do"
		jpg := jpegQ60(t, p)
		obj(fmt.Sprintf("<</Type/Page/Parent 2 0 R/MediaBox[0 0 595 842]/Contents %d 0 R/Resources<</XObject<</I %d 0 R>>>>>>", n+1, n+2))
		obj(fmt.Sprintf("<</Length %d>>stream\n%s\nendstream", len(draw), draw))
		obj(fmt.Sprintf("<</Type/XObject/Subtype/Image/Width %d/Height %d/ColorSpace/DeviceGray/BitsPerComponent 8/Filter/DCTDecode/Length %d>>stream\n%s\nendstream",
			p.Rect.Dx(), p.Rect.Dy(), len(jpg), jpg))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer<</Size %d/Root 1 0 R>>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xref)
	return b.Bytes()
}

// a4 is a page of 150 dpi with a code of 4 cm at x, y (no code: text "").
func a4(t *testing.T, text string, x, y int) *image.Gray {
	t.Helper()
	if text == "" {
		return page(nil, 1240, 1754, 0, 0)
	}
	return page(code(t, text, 240), 1240, 1754, x, y)
}

func needPDFTool(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("pdftoppm isn't installed")
	}
}

func TestDecodePDFOnPage2(t *testing.T) {
	needPDFTool(t)
	pdf := pdfOf(t, a4(t, "", 0, 0), a4(t, exempt, 900, 1420))
	got, err := reader(0).Decode(t.Context(), pdf)
	if err != nil || got != exempt {
		t.Errorf("PDF page 2: %q, %v", got, err)
	}
	if _, err := (atqr.Reader{PDFToPPM: "/nonexistent/pdftoppm"}).Decode(t.Context(), pdf); !errors.Is(err, atqr.ErrNoPDFTool) {
		t.Errorf("without pdftoppm = %v", err)
	}
}

// The tool that parses a stranger's PDF gets none of the caller's variables.
func TestPDFToolSeesNoSecret(t *testing.T) {
	dir := t.TempDir()
	seen, tool := filepath.Join(dir, "env"), filepath.Join(dir, "tool")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nenv >"+seen+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BANK_PASSWORD", "not-for-children")
	if _, err := (atqr.Reader{PDFToPPM: tool}).Decode(t.Context(), []byte("%PDF-1.4")); !errors.Is(err, atqr.ErrNoCode) {
		t.Skipf("the stand-in tool didn't run here: %v", err)
	}
	env, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env), "PATH=") || strings.Contains(string(env), "BANK_PASSWORD") {
		t.Errorf("the tool's environment:\n%s", env)
	}
}

func TestDecodePDFThroughTheCallersRenderer(t *testing.T) {
	r := reader(0)
	asked := 0
	r.PDF = func(context.Context, []byte) ([][]byte, error) {
		asked++
		return [][]byte{[]byte("a page that broke"), pngOf(t, a4(t, exempt, 100, 100)), pngOf(t, a4(t, noVAT, 100, 100))}, nil
	}
	got, err := r.DecodeAll(t.Context(), []byte("%PDF-1.4"))
	if err != nil || asked != 1 || !slices.Equal(got, []string{exempt}) { // page 3 isn't read
		t.Errorf("DecodeAll = %q, %v (asked %d times)", got, err, asked)
	}
	broken := errors.New("sandbox: gone")
	r.PDF = func(context.Context, []byte) ([][]byte, error) { return nil, broken }
	if _, err := r.Decode(t.Context(), []byte("%PDF-1.4")); !errors.Is(err, broken) {
		t.Errorf("renderer failing = %v", err)
	}
}

func TestDecodeStopsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (atqr.Reader{}).Decode(ctx, pngOf(t, a4(t, standard, 100, 100))); !errors.Is(err, context.Canceled) {
		t.Errorf("Decode = %v, want the context's error", err)
	}
}

// A photo past MaxPixels is refused from its header, before image.Decode allocates it: here a PNG whose
// header claims 20000 × 20000 pixels and that holds no pixel at all.
func TestDecodeRefusesAHugeImage(t *testing.T) {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], 20000)
	binary.BigEndian.PutUint32(ihdr[4:], 20000)
	ihdr[8], ihdr[9] = 8, 2 // 8-bit RGB
	chunk := append([]byte("IHDR"), ihdr...)
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	_ = binary.Write(&b, binary.BigEndian, uint32(len(ihdr)))
	b.Write(chunk)
	_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	if _, err := (atqr.Reader{}).Decode(t.Context(), b.Bytes()); !errors.Is(err, atqr.ErrTooLarge) {
		t.Fatalf("Decode = %v, want ErrTooLarge", err)
	}
}

// A bitmap whose header lies about its size is refused, never read past its end.
func TestDecodeRefusesABrokenBitmap(t *testing.T) {
	for data, want := range map[string]error{
		"P5\n100 100\n255\nshort":          atqr.ErrImage,
		"P5\n-1 100\n255\n":                atqr.ErrImage,
		"P5\n10 10\n65535\n":               atqr.ErrImage,
		"P5\n99999 99999\n255\n":           atqr.ErrTooLarge,
		"P5\n9999999999999999999 1\n255\n": atqr.ErrImage,
	} {
		if _, err := (atqr.Reader{}).Decode(t.Context(), []byte(data)); !errors.Is(err, want) {
			t.Errorf("Decode(%q) = %v, want %v", data, err, want)
		}
	}
}

// A bitmap's pixels start right after its header, whatever the first ones look like (a space, a line end, half a
// UTF-8 letter).
func TestDecodeBitmapFirstPixels(t *testing.T) {
	g := a4(t, standard, 100, 100)
	for _, first := range []string{"    ", "\n\n\n\n", "\r\n 1", "\xc3\xa9\xff\xff"} {
		copy(g.Pix, first)
		pgm := append(fmt.Appendf(nil, "P5\n%d %d\n255\n", g.Rect.Dx(), g.Rect.Dy()), g.Pix...)
		if got, err := reader(0).Decode(t.Context(), pgm); err != nil || got != standard {
			t.Errorf("first pixels %q: %q, %v", first, got, err)
		}
	}
}

// paste draws img onto g at x, y.
func paste(g *image.Gray, img image.Image, x, y int) *image.Gray {
	b := img.Bounds()
	for yy := 0; yy < b.Dy(); yy++ {
		for xx := 0; xx < b.Dx(); xx++ {
			g.Set(x+xx, y+yy, img.At(b.Min.X+xx, b.Min.Y+yy))
		}
	}
	return g
}

// A bill can hold several invoices, each with its code: DecodeAll reads every one, in page order, the first being Decode's.
func TestDecodeAllReadsEveryCodeOfAPDF(t *testing.T) {
	needPDFTool(t)
	pdf := pdfOf(t, a4(t, standard, 900, 60), paste(a4(t, exempt, 60, 1300), code(t, noVAT, 240), 800, 1300))
	r := reader(0)
	got, err := r.DecodeAll(t.Context(), pdf)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0] != standard || !slices.Contains(got, exempt) || !slices.Contains(got, noVAT) {
		t.Fatalf("DecodeAll = %q", got)
	}
	if one, err := r.Decode(t.Context(), pdf); err != nil || one != standard {
		t.Errorf("Decode = %q, %v", one, err)
	}

	// One code: just that one. None: ErrNoCode, as Decode.
	if got, err := r.DecodeAll(t.Context(), pdfOf(t, a4(t, exempt, 800, 1300))); err != nil || len(got) != 1 || got[0] != exempt {
		t.Errorf("one code = %q, %v", got, err)
	}
	if got, err := r.DecodeAll(t.Context(), pngOf(t, page(nil, 300, 300, 0, 0))); !errors.Is(err, atqr.ErrNoCode) {
		t.Errorf("no code = %q, %v", got, err)
	}
}

// A photo of two invoices side by side gives both.
func TestDecodeAllReadsBothCodesOfAPhoto(t *testing.T) {
	img := pngOf(t, paste(page(code(t, standard, 300), 900, 500, 40, 100), code(t, mixed, 300), 520, 100))
	got, err := reader(0).DecodeAll(t.Context(), img)
	if err != nil || len(got) != 2 || !slices.Contains(got, standard) || !slices.Contains(got, mixed) {
		t.Fatalf("DecodeAll = %q, %v", got, err)
	}
}
