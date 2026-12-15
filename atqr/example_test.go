package atqr_test

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/Jeckerson/ptfinance/atqr"
)

func ExampleParse() {
	inv, err := atqr.Parse("A:500000000*B:999999990*C:PT*D:FT*E:N*F:20260115*G:FT A/123*H:ABCD2345-123*" +
		"I1:PT*I7:100.00*I8:23.00*N:23.00*O:123.00*Q:AbCd*R:1234")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(inv.IssuerNIF, inv.DocID, inv.Date.Format("2006-01-02"))
	fmt.Printf("total %d.%02d €, VAT %d.%02d €\n", inv.TotalCents/100, inv.TotalCents%100, inv.VATCents/100, inv.VATCents%100)
	// Output:
	// 500000000 FT A/123 2026-01-15
	// total 123.00 €, VAT 23.00 €
}

func ExampleReader() {
	file, err := os.ReadFile("invoice.pdf")
	if err != nil {
		return
	}
	text, err := atqr.Reader{}.Decode(context.Background(), file)
	if errors.Is(err, atqr.ErrNoCode) {
		fmt.Println("no invoice code on it")
		return
	}
	if err != nil {
		fmt.Println(err)
		return
	}
	inv, err := atqr.Parse(text)
	fmt.Println(inv.DocID, err)
}
