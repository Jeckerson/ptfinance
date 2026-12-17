package novobanco

import (
	"errors"
	"regexp"
	"strings"
	"time"
)

// ErrNotInvoice is a text with no invoice of the bank's in it: the number, the date or the total is missing.
var ErrNotInvoice = errors.New("novobanco: not one of the bank's invoices")

// Invoice is an invoice of the bank's for one of its own fees ("Faturas Avulso"), enough to find its debit.
type Invoice struct {
	Number      string    `json:"number"`
	Date        time.Time `json:"date"`                  // 00:00 UTC
	TotalCents  int64     `json:"total"`                 // with VAT: what the bank debits
	Description string    `json:"description,omitempty"` // the first line, "" when it isn't found
}

var (
	invoiceNumber = regexp.MustCompile(`FATURA\s+Nº/INVOICE\s+Nº\s+(\d+)`)
	invoiceDate   = regexp.MustCompile(`Data/Date:\s+(\d{2}/\d{2}/\d{4})`)
	invoiceTotal  = regexp.MustCompile(`Valor\s+Total/Total\s+Value\s+(\d{1,3}(?:\.\d{3})*,\d{2})`)
	invoiceValues = regexp.MustCompile(`\s{2,}\d+,\d{2}\s+\d{1,3}(?:\.\d{3})*,\d{2}\s*$`) // a line's tax rate and net value
)

// ParseInvoice reads one of the bank's invoices for its fees. Any other text gives ErrNotInvoice.
func ParseInvoice(text string) (Invoice, error) {
	n, d, t := invoiceNumber.FindStringSubmatch(text), invoiceDate.FindStringSubmatch(text), invoiceTotal.FindStringSubmatch(text)
	if n == nil || d == nil || t == nil {
		return Invoice{}, ErrNotInvoice
	}
	on, err := time.Parse("02/01/2006", d[1])
	total, err2 := cents(t[1])
	if err != nil || err2 != nil {
		return Invoice{}, ErrNotInvoice
	}
	return Invoice{Number: n[1], Date: on, TotalCents: total, Description: firstLine(text)}, nil
}

// firstLine is the description on the first line under the table's English titles ("Description … Total Net Value").
func firstLine(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if !strings.HasPrefix(strings.TrimSpace(l), "Description") {
			continue
		}
		for _, next := range lines[i+1:] {
			if s := strings.TrimSpace(next); s != "" {
				if at := invoiceValues.FindStringIndex(s); at != nil {
					return strings.TrimSpace(s[:at[0]])
				}
				return ""
			}
		}
	}
	return ""
}
