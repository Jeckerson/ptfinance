package pdftext_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Jeckerson/ptfinance/pdftext"
)

// pdfOf is a one-page PDF with a line of text at each position.
func pdfOf(lines ...string) []byte {
	var content bytes.Buffer
	for i, l := range lines {
		fmt.Fprintf(&content, "BT /F1 10 Tf 40 %d Td (%s) Tj ET\n", 780-20*i, l)
	}
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier >>",
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	var offsets []int
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, o := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// script is a stand-in for pdftotext.
func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pdftotext")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { //nolint:gosec // it has to run
		t.Fatal(err)
	}
	return p
}

func TestLayout(t *testing.T) {
	if _, err := exec.LookPath("pdftotext"); err != nil {
		t.Skip("pdftotext isn't installed")
	}
	text, err := pdftext.Reader{}.Layout(t.Context(), pdfOf("first   line", "second line"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(text, "first   line\n") || !strings.Contains(text, "second line") {
		t.Errorf("text = %q", text)
	}
	if _, err := (pdftext.Reader{}).Layout(t.Context(), []byte("%PDF-1.4 broken")); err == nil {
		t.Error("a broken PDF must be an error")
	}
	if text, err := (pdftext.Reader{}).Layout(t.Context(), pdfOf()); err != nil || strings.TrimSpace(text) != "" {
		t.Errorf("a page with no text = %q, %v", text, err)
	}
}

func TestLayoutRefusesWhatIsNoPDF(t *testing.T) {
	if _, err := (pdftext.Reader{PDFToText: script(t, "echo ran")}).Layout(t.Context(), []byte("GIF89a")); !errors.Is(err, pdftext.ErrNotPDF) {
		t.Errorf("not a PDF = %v", err)
	}
	if _, err := (pdftext.Reader{PDFToText: "/nonexistent/pdftotext"}).Layout(t.Context(), pdfOf()); !errors.Is(err, pdftext.ErrNoTool) {
		t.Errorf("without pdftotext = %v", err)
	}
}

// The PDF may come from a stranger: pdftotext sees none of the caller's variables, and its file is gone afterwards.
func TestToolSeesNoSecret(t *testing.T) {
	t.Setenv("BANK_PASSWORD", "hunter2")
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	text, err := pdftext.Reader{PDFToText: script(t, "env; echo args: \"$@\"")}.Layout(t.Context(), pdfOf())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(text, "hunter2") || !strings.Contains(text, "PATH=") || !strings.Contains(text, "args: -layout -enc UTF-8 ") {
		t.Errorf("pdftotext saw %s", text)
	}
	if left, err := os.ReadDir(tmp); err != nil || len(left) != 0 {
		t.Errorf("left behind: %v, %v", left, err)
	}
}

func TestLayoutStops(t *testing.T) {
	if _, err := (pdftext.Reader{PDFToText: script(t, "while :; do echo xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx; done"), MaxText: 10_000}).Layout(t.Context(), pdfOf()); !errors.Is(err, pdftext.ErrTooLong) {
		t.Errorf("endless text = %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (pdftext.Reader{PDFToText: script(t, "echo ran")}).Layout(ctx, pdfOf()); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled context = %v", err)
	}
	long := script(t, "echo "+strings.Repeat("e", 5000)+" >&2; exit 1")
	if _, err := (pdftext.Reader{PDFToText: long}).Layout(t.Context(), pdfOf()); err == nil || len(err.Error()) > 1000 {
		t.Errorf("pdftotext's complaint isn't cut: %v", err)
	}
}
