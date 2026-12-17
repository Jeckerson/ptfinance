// Package pdftext takes the text out of a PDF with pdftotext (poppler-utils), for the packages here that read text.
package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/Jeckerson/ptfinance/internal/poppler"
)

// Errors of reading a file.
var (
	ErrNotPDF  = errors.New("pdftext: not a PDF file")
	ErrNoTool  = errors.New("pdftext: pdftotext isn't installed")
	ErrTooLong = errors.New("pdftext: the PDF has too much text")
)

// DefaultMaxText is how many bytes of text a Reader with no MaxText of its own takes: some thousands of full pages.
const DefaultMaxText = 16 << 20

const (
	timeout    = 30 * time.Second
	maxMessage = 500 // how much of pdftotext's complaint goes into an error
)

// Reader takes the text out of PDFs. Its zero value uses the pdftotext on the PATH. It is safe for concurrent use.
//
// The file may come from a stranger, so pdftotext gets none of the caller's environment variables, 30 seconds, and
// MaxText. It still runs as your user: to parse PDFs in a sandbox, run pdftotext there and give its text to the reader.
type Reader struct {
	PDFToText string // pdftotext's path ("": the one on the PATH)
	MaxText   int    // the most text taken from a file, in bytes (0: DefaultMaxText); more is ErrTooLong
}

// Layout is a PDF's text with its columns kept apart by spaces (pdftotext -layout). It is empty, or only spaces and page
// breaks, for a scan that carries no text.
func (r Reader) Layout(ctx context.Context, pdf []byte) (string, error) {
	if !bytes.HasPrefix(pdf, []byte("%PDF")) {
		return "", ErrNotPDF
	}
	bin := r.PDFToText
	if bin == "" {
		bin = "pdftotext"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		return "", ErrNoTool
	}
	dir, err := os.MkdirTemp("", "pdftext-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	in := filepath.Join(dir, "in.pdf")
	if err := os.WriteFile(in, pdf, 0o600); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	text, message := limited{max: r.MaxText}, limited{max: maxMessage, quiet: true}
	if text.max <= 0 {
		text.max = DefaultMaxText
	}
	cmd := exec.CommandContext(ctx, path, "-layout", "-enc", "UTF-8", in, "-")
	cmd.Env, cmd.Stdout, cmd.Stderr = poppler.Env(), &text, &message
	cmd.WaitDelay = time.Second
	err = cmd.Run()
	switch {
	case text.over:
		return "", ErrTooLong
	case ctx.Err() != nil:
		return "", fmt.Errorf("pdftext: %w", ctx.Err())
	case err != nil:
		return "", fmt.Errorf("pdftext: pdftotext: %w: %s", err, bytes.TrimSpace(message.buf.Bytes()))
	}
	return text.buf.String(), nil
}

// limited keeps at most max bytes. Past them a write fails, which ends the program that writes; a quiet one drops the
// rest instead. The buffer isn't embedded: its ReadFrom would let io.Copy pass by Write, and the limit with it.
type limited struct {
	buf         bytes.Buffer
	max         int
	quiet, over bool
}

func (l *limited) Write(p []byte) (int, error) {
	room := l.max - l.buf.Len()
	if len(p) <= room {
		return l.buf.Write(p)
	}
	l.over = true
	if !l.quiet {
		return 0, ErrTooLong
	}
	l.buf.Write(p[:room])
	return len(p), nil
}
