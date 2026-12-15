package atqr_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Jeckerson/ptfinance/atqr"
)

// Synthetic codes in the Portaria 195/2020 format (made-up NIFs that pass the check digit).
const (
	standard = "A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:FT A/123*H:ABCD2345-123*I1:PT*I7:100.00*I8:23.00*N:23.00*O:123.00*Q:AbCd*R:1234"
	mixed    = "A:500000000*B:123456789*C:PT*D:FS*E:N*F:20260201*G:FS 1/9*H:0*I1:PT*I3:10.00*I4:0.60*I5:20.00*I6:2.60*I7:50.00*I8:11.50*N:14.70*O:94.70*Q:xYz1*R:9"
	exempt   = "A:500000000*B:123456789*C:PT*D:FR*E:N*F:20260301*G:FR A/1*H:0*I1:PT*I2:40.00*N:0.00*O:40.00*Q:aaaa*R:1"
	noVAT    = "A:500000000*B:123456789*C:PT*D:FT*E:N*F:20260301*G:FT B/7*H:0*I1:0*L:15.00*N:0.00*O:15.00*Q:bbbb*R:1"
	credit   = "A:500000000*B:123456789*C:PT*D:NC*E:N*F:20260310*G:NC A/2*H:0*I1:PT*I7:10.00*I8:2.30*N:2.30*O:12.30*Q:cccc*R:1"
	madeira  = "A:500000000*B:123456789*C:PT*D:FT*E:N*F:20260310*G:FT M/2*H:0*I1:PT-MA*I7:100.00*I8:22.00*N:22.00*O:122.00*Q:dddd*R:1"
	twoAreas = "A:500000000*B:123456789*C:PT*D:FT*E:N*F:20260310*G:FT X/3*H:0*I1:PT*I7:100.00*I8:23.00*J1:PT-AC*J7:50.00*J8:8.00*N:31.00*O:181.00*Q:eeee*R:1"
	stamp    = "A:500000000*B:123456789*C:PT*D:FT*E:N*F:20260310*G:FT S/4*H:0*I1:PT*I7:100.00*I8:23.00*M:0.50*N:23.00*O:123.50*P:25.00*Q:ffff*R:1*S:obs"
	voided   = "A:500000000*B:123456789*C:PT*D:FT*E:A*F:20260310*G:FT A/9*H:0*I1:PT*I7:10.00*I8:2.30*N:2.30*O:12.30*Q:gggg*R:1"
)

func TestParse(t *testing.T) {
	inv, err := atqr.Parse(standard)
	if err != nil {
		t.Fatal(err)
	}
	if inv.IssuerNIF != "500000000" || inv.BuyerNIF != "999999990" || inv.DocType != "FT" || inv.DocID != "FT A/123" || inv.ATCUD != "ABCD2345-123" ||
		inv.Date.Format("2006-01-02") != "2026-01-15" || inv.TotalCents != 12300 || inv.VATCents != 2300 || inv.NetCents() != 10000 ||
		len(inv.Regions) != 1 || inv.Regions[0].Region != "PT" || inv.Regions[0].NormalBase != 10000 || inv.Hash != "AbCd" || inv.CertNo != "1234" ||
		inv.Raw != standard {
		t.Errorf("standard = %+v", inv)
	}
	for name, tc := range map[string]struct {
		code         string
		total, vat   int64
		net          int64
		region       string
		credit, void bool
	}{
		"mixed rates":     {mixed, 9470, 1470, 8000, "PT", false, false},
		"exempt":          {exempt, 4000, 0, 4000, "PT", false, false},
		"no VAT (I1:0)":   {noVAT, 1500, 0, 1500, "0", false, false},
		"credit note":     {credit, 1230, 230, 1000, "PT", true, false},
		"Madeira":         {madeira, 12200, 2200, 10000, "PT-MA", false, false},
		"two areas":       {twoAreas, 18100, 3100, 15000, "PT", false, false},
		"stamp duty":      {stamp, 12350, 2300, 10000, "PT", false, false},
		"cancelled (E:A)": {voided, 1230, 230, 1000, "PT", false, true},
	} {
		inv, err := atqr.Parse(tc.code)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if inv.TotalCents != tc.total || inv.VATCents != tc.vat || inv.NetCents() != tc.net || inv.Regions[0].Region != tc.region ||
			inv.CreditNote() != tc.credit || inv.Cancelled() != tc.void {
			t.Errorf("%s = %+v (net %d)", name, inv, inv.NetCents())
		}
	}
	two, _ := atqr.Parse(twoAreas)
	if len(two.Regions) != 2 || two.Regions[1].Region != "PT-AC" || two.Regions[1].NormalVAT != 800 {
		t.Errorf("Azores = %+v", two.Regions)
	}
	st, _ := atqr.Parse(stamp)
	if st.StampDutyCents != 50 || st.WithholdingCents != 2500 || st.Other != "obs" {
		t.Errorf("stamp/withholding = %+v", st)
	}
	// A trailing "*" or spaces around the code change nothing.
	if inv, err := atqr.Parse(" " + standard + "*\n"); err != nil || inv.TotalCents != 12300 {
		t.Errorf("trailing star: %+v, %v", inv, err)
	}
}

func TestParseRejects(t *testing.T) {
	for name, tc := range map[string]struct {
		code string
		want error
	}{
		"not an AT code":  {"https://example.com", atqr.ErrNotAT},
		"no issuer":       {"B:999999990*D:FT*F:20260115*G:x*H:0*O:1.00", atqr.ErrNotAT},
		"no total":        {"A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23", atqr.ErrNotAT},
		"no tax area":     {"A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*N:0.23*O:1.23", atqr.ErrNotAT},
		"bad issuer NIF":  {"A:500000001*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23*O:1.23", atqr.ErrNIF},
		"bad date":        {"A:500000000*B:999999990*C:PT*D:FT*E:N*F:20261315*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23*O:1.23", atqr.ErrDate},
		"no date":         {"A:500000000*B:999999990*C:PT*D:FT*E:N*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23*O:1.23", atqr.ErrDate},
		"bad amount":      {"A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*I1:PT*I7:1,00*I8:0.23*N:0.23*O:1.23", atqr.ErrAmount},
		"totals disagree": {"A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23*O:9.99", atqr.ErrTotals},
	} {
		if _, err := atqr.Parse(tc.code); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

// Read takes a code whose sums aren't there (a till's receipt that prints only the tax area and the totals) but still
// refuses what isn't a code, or an amount or date that doesn't read.
func TestReadIsLenientAboutSums(t *testing.T) {
	till := "A:500000000*B:123456789*C:PT*D:FS*E:N*F:20260402*G:FS T1/42*H:ABCD2345-42*I1:PT*N:0.79*O:7.32*Q:abcd*R:1"
	inv, err := atqr.Read(till)
	if err != nil || inv.TotalCents != 732 || inv.ATCUD != "ABCD2345-42" || inv.DocID != "FS T1/42" ||
		inv.Date.Format("20060102") != "20260402" {
		t.Fatalf("Read = %+v, %v", inv, err)
	}
	if _, err := atqr.Parse(till); !errors.Is(err, atqr.ErrTotals) {
		t.Errorf("Parse of the same = %v, want the totals refused", err)
	}
	for name, tc := range map[string]struct {
		code string
		want error
	}{
		"no ATCUD":   {"A:500000000*G:FS 1/2*O:1.00", atqr.ErrNotAT},
		"no number":  {"A:500000000*H:ABC-1*O:1.00", atqr.ErrNotAT},
		"a URL":      {"https://example.com/pay", atqr.ErrNotAT},
		"bad total":  {"A:500000000*G:FS 1/2*H:ABC-1*O:1,00", atqr.ErrAmount},
		"bad date":   {"A:500000000*G:FS 1/2*H:ABC-1*F:2026-12-02", atqr.ErrDate},
		"stray part": {"A:500000000*G:FS 1/2*H:ABC-1*nonsense", atqr.ErrNotAT},
	} {
		if _, err := atqr.Read(tc.code); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
}

func TestValidNIF(t *testing.T) {
	for nif, want := range map[string]bool{
		"500000000": true, "123456789": true, "999999990": true, "509999999": true,
		"500000001": false, "12345678": false, "1234567890": false, "12345678X": false, "": false,
	} {
		if got := atqr.ValidNIF(nif); got != want {
			t.Errorf("ValidNIF(%q) = %v, want %v", nif, got, want)
		}
	}
}

func TestIsATCode(t *testing.T) {
	for code, want := range map[string]bool{
		standard: true,
		// Refused for its contents, but an invoice's code all the same: Parse then says what's wrong with it.
		"A:500000001*B:999999990*C:PT*D:FT*E:N*F:20260115*G:x*H:0*I1:PT*I7:1.00*I8:0.23*N:0.23*O:1.23": true,
		"https://example.com/pay":  false,
		"WIFI:S:guest;T:WPA;P:x;;": false,
	} {
		if got := atqr.IsATCode(code); got != want {
			t.Errorf("IsATCode(%q) = %v, want %v", code, got, want)
		}
	}
}

// Whatever a QR code holds, reading it never panics, and what Parse takes adds up.
func FuzzParse(f *testing.F) {
	for _, s := range []string{standard, mixed, noVAT, twoAreas, stamp, "", "*", "A:", "A:1*G:2*H:3*I1:PT*I7:."} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		inv, err := atqr.Parse(s)
		if err != nil {
			return
		}
		if d := inv.NetCents() + inv.VATCents + inv.StampDutyCents - inv.TotalCents; d < -1 || d > 1 || !atqr.ValidNIF(inv.IssuerNIF) {
			t.Errorf("Parse(%q) took %+v", s, inv)
		}
	})
}

// The JSON names are kept by callers in their own files: they don't change.
func TestJSONNames(t *testing.T) {
	inv, err := atqr.Parse(stamp)
	if err != nil {
		t.Fatal(err)
	}
	inv.Raw = ""
	b, err := json.Marshal(inv)
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"issuer_nif":"500000000","buyer_nif":"123456789","buyer_country":"PT","doc_type":"FT","status":"N",` +
		`"date":"2026-03-10T00:00:00Z","doc_id":"FT S/4","atcud":"0","regions":[{"region":"PT","normal_base":10000,"normal_vat":2300}],` +
		`"stamp_duty":50,"vat":2300,"total":12350,"withholding":2500,"hash":"ffff","cert_no":"1","other":"obs","raw":""}`
	if string(b) != want {
		t.Errorf("JSON = %s\nwant   %s", b, want)
	}
}
