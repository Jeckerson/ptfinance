// Package atqr reads the QR code every Portuguese invoice carries (Portaria 195/2020): the issuer's and buyer's NIF,
// the document's type, date, number and ATCUD, the VAT per tax area and the totals.
//
// A Reader finds the code in a photo, a scan or a PDF and returns its text. Parse turns the text into an Invoice and
// checks that its amounts add up; Read does the same without the checks, for codes that carry only part of them.
// Amounts are whole cents.
package atqr

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Errors.
var (
	ErrNotAT  = errors.New("atqr: not a Portuguese invoice code")
	ErrNIF    = errors.New("atqr: the issuer's NIF isn't valid")
	ErrDate   = errors.New("atqr: the date isn't valid")
	ErrAmount = errors.New("atqr: an amount isn't valid")
	ErrTotals = errors.New("atqr: the totals don't add up")
)

// ConsumerFinal is the buyer's NIF on an invoice to someone who gave none.
const ConsumerFinal = "999999990"

// VATBreakdown is one tax area's bases and VAT, in cents.
type VATBreakdown struct {
	Region           string `json:"region"` // PT, PT-AC, PT-MA, or "0" without VAT
	ExemptBase       int64  `json:"exempt_base,omitempty"`
	ReducedBase      int64  `json:"reduced_base,omitempty"`
	ReducedVAT       int64  `json:"reduced_vat,omitempty"`
	IntermediateBase int64  `json:"intermediate_base,omitempty"`
	IntermediateVAT  int64  `json:"intermediate_vat,omitempty"`
	NormalBase       int64  `json:"normal_base,omitempty"`
	NormalVAT        int64  `json:"normal_vat,omitempty"`
}

func (b VATBreakdown) bases() int64 {
	return b.ExemptBase + b.ReducedBase + b.IntermediateBase + b.NormalBase
}

// Invoice is what the code says. Each field's letter is its key in the code. The JSON names are part of the API: they
// don't change within a major version.
type Invoice struct {
	IssuerNIF        string         `json:"issuer_nif"`              // A
	BuyerNIF         string         `json:"buyer_nif"`               // B: ConsumerFinal when the buyer gave none
	BuyerCountry     string         `json:"buyer_country,omitempty"` // C
	DocType          string         `json:"doc_type"`                // D: FT, FS, FR, NC, ND, RG…
	Status           string         `json:"status,omitempty"`        // E: N normal, A cancelled…
	Date             time.Time      `json:"date"`                    // F
	DocID            string         `json:"doc_id"`                  // G: "FT A/123"
	ATCUD            string         `json:"atcud"`                   // H
	Regions          []VATBreakdown `json:"regions,omitempty"`       // I*, J*, K*
	NonTaxableCents  int64          `json:"non_taxable,omitempty"`   // L
	StampDutyCents   int64          `json:"stamp_duty,omitempty"`    // M
	VATCents         int64          `json:"vat"`                     // N
	TotalCents       int64          `json:"total"`                   // O
	WithholdingCents int64          `json:"withholding,omitempty"`   // P
	Hash             string         `json:"hash,omitempty"`          // Q
	CertNo           string         `json:"cert_no,omitempty"`       // R
	Other            string         `json:"other,omitempty"`         // S
	Raw              string         `json:"raw"`
	hasTotal         bool           // O was there (Parse needs it)
}

// NetCents is the total without VAT: every base plus the non-taxable amount.
func (i Invoice) NetCents() int64 {
	n := i.NonTaxableCents
	for _, r := range i.Regions {
		n += r.bases()
	}
	return n
}

// Cancelled reports an invoice the issuer cancelled.
func (i Invoice) Cancelled() bool { return i.Status == "A" }

// CreditNote reports a credit note (money back).
func (i Invoice) CreditNote() bool { return i.DocType == "NC" }

// cents reads "123.45" (dot decimals, as the code writes them).
func cents(field, s string) (int64, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if whole == "" || len(frac) > 2 || strings.ContainsAny(s, ", ") {
		return 0, fmt.Errorf("%w (%s:%s)", ErrAmount, field, s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	n, err := strconv.ParseInt(whole+frac, 10, 64)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%w (%s:%s)", ErrAmount, field, s)
	}
	return n, nil
}

// Read reads a code's fields ("*"-separated KEY:value pairs) without checking that they add up: it needs the
// issuer (A), the number (G) and the ATCUD (H), and every date and amount present must read. It is for the codes
// Parse refuses with ErrTotals, such as a shop receipt's that gives its tax area and totals but not its bases.
func Read(s string) (Invoice, error) {
	inv := Invoice{Raw: strings.TrimSpace(s)}
	f := map[string]string{}
	for _, part := range strings.Split(inv.Raw, "*") {
		if part == "" {
			continue
		}
		k, v, ok := strings.Cut(part, ":")
		if !ok {
			return inv, ErrNotAT
		}
		f[k] = v
	}
	if f["A"] == "" || f["G"] == "" || f["H"] == "" {
		return inv, ErrNotAT
	}
	inv.IssuerNIF, inv.BuyerNIF, inv.BuyerCountry = f["A"], f["B"], f["C"]
	inv.DocType, inv.Status, inv.DocID, inv.ATCUD = f["D"], f["E"], f["G"], f["H"]
	inv.Hash, inv.CertNo, inv.Other = f["Q"], f["R"], f["S"]
	if v, ok := f["F"]; ok {
		d, err := time.Parse("20060102", v)
		if err != nil {
			return inv, fmt.Errorf("%w (F:%s)", ErrDate, v)
		}
		inv.Date = d
	}
	var err error
	for _, area := range []string{"I", "J", "K"} {
		region, ok := f[area+"1"]
		if !ok {
			continue
		}
		b := VATBreakdown{Region: region}
		for i, dst := range []*int64{&b.ExemptBase, &b.ReducedBase, &b.ReducedVAT, &b.IntermediateBase, &b.IntermediateVAT, &b.NormalBase, &b.NormalVAT} {
			k := area + strconv.Itoa(i+2)
			if v, ok := f[k]; ok {
				if *dst, err = cents(k, v); err != nil {
					return inv, err
				}
			}
		}
		inv.Regions = append(inv.Regions, b)
	}
	for _, a := range []struct {
		k   string
		dst *int64
	}{{"L", &inv.NonTaxableCents}, {"M", &inv.StampDutyCents}, {"N", &inv.VATCents}, {"O", &inv.TotalCents}, {"P", &inv.WithholdingCents}} {
		if v, ok := f[a.k]; ok {
			if *a.dst, err = cents(a.k, v); err != nil {
				return inv, err
			}
		}
	}
	_, inv.hasTotal = f["O"]
	return inv, nil
}

// Parse reads an invoice's code and checks it: a valid issuer NIF, the date, the total, at least one tax area, and
// bases + VAT + stamp duty making the total (to the cent).
func Parse(s string) (Invoice, error) {
	inv, err := Read(s)
	if err != nil {
		return inv, err
	}
	if !inv.hasTotal || len(inv.Regions) == 0 {
		return inv, ErrNotAT
	}
	if !ValidNIF(inv.IssuerNIF) {
		return inv, fmt.Errorf("%w (A:%s)", ErrNIF, inv.IssuerNIF)
	}
	if inv.Date.IsZero() {
		return inv, fmt.Errorf("%w (no F)", ErrDate)
	}
	sum := inv.NetCents() + inv.VATCents + inv.StampDutyCents
	if d := sum - inv.TotalCents; d > 1 || d < -1 {
		return inv, fmt.Errorf("%w (%d ≠ %d)", ErrTotals, sum, inv.TotalCents)
	}
	return inv, nil
}

// IsATCode reports whether a decoded QR text is an invoice's code (to tell it apart from the other QR codes on a
// page): one Parse reads, or one it refuses for its contents rather than its form.
func IsATCode(s string) bool {
	_, err := Parse(s)
	return err == nil || !errors.Is(err, ErrNotAT)
}

// ValidNIF checks a Portuguese NIF/NIPC: nine digits and the mod-11 check digit.
func ValidNIF(s string) bool {
	if len(s) != 9 {
		return false
	}
	sum := 0
	for i := 0; i < 8; i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
		sum += int(c-'0') * (9 - i)
	}
	if s[8] < '0' || s[8] > '9' {
		return false
	}
	check := 11 - sum%11
	if check >= 10 {
		check = 0
	}
	return int(s[8]-'0') == check
}
