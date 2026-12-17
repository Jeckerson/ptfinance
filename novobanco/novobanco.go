// Package novobanco reads the documents Novo Banco gives its business customers as PDFs: the monthly statement
// ("Extrato Integrado"), the card terminal's reports ("Extrato Detalhado TPA" and "Extrato de TPAs"), and the bank's
// invoices for its own fees.
//
// Every function takes the PDF's text as pdftotext -layout gives it (package pdftext does that), so a stranger's PDF can
// be turned into text somewhere else, such as a sandbox.
package novobanco

import (
	"strconv"
	"strings"
)

// amount matches an amount as the bank prints it: "1.058,99", "-14,50".
const amount = `-?\d{1,3}(?:\.\d{3})*,\d{2}`

// cents reads what amount matched; the error is a number too large for an int64.
func cents(s string) (int64, error) {
	return strconv.ParseInt(strings.NewReplacer(".", "", ",", "").Replace(s), 10, 64)
}
