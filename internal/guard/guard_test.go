// Package guard checks that nothing real gets into this public repository.
package guard

import (
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Jeckerson/ptfinance/atqr"
)

// madeUp are the only NIFs allowed in this repository: the law's number for an unnamed buyer, and made-up ones.
var madeUp = []string{atqr.ConsumerFinal, "123456789", "500000000", "509999999"}

var (
	nineDigits = regexp.MustCompile(`\d+`)
	iban       = regexp.MustCompile(`\bPT50[ ]?\d{4}`)
)

func TestNothingRealIsCommitted(t *testing.T) {
	out, err := exec.Command("git", "-C", "../..", "ls-files", "-z", "--cached", "--others", "--exclude-standard").Output()
	if err != nil {
		t.Skipf("not a git checkout: %v", err)
	}
	files := strings.FieldsFunc(string(out), func(r rune) bool { return r == 0 })
	if len(files) == 0 {
		t.Fatal("git lists no files")
	}
	for _, f := range files {
		if f == "go.sum" { // hashes
			continue
		}
		b, err := os.ReadFile("../../" + f)
		if os.IsNotExist(err) {
			continue // deleted, not committed yet
		}
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range nineDigits.FindAllString(string(b), -1) {
			if len(n) == 9 && atqr.ValidNIF(n) && !slices.Contains(madeUp, n) {
				t.Errorf("%s holds %s, which passes as a NIF: use a made-up one (%s)", f, n, strings.Join(madeUp, ", "))
			}
		}
		if iban.Match(b) {
			t.Errorf("%s holds a Portuguese IBAN", f)
		}
	}
}
