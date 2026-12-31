# ptfinance

Go packages for Portuguese business paperwork.

| Package | What it does |
|---|---|
| [`atqr`](atqr) | Finds the QR code every Portuguese invoice carries (Portaria 195/2020) in a photo, a scan or a PDF, reads it, and checks that its amounts add up |
| [`novobanco`](novobanco) | Reads Novo Banco's monthly statement, its card terminal (TPA) reports and its fee invoices |
| [`bank`](bank) | What a bank's statement says: the same types and errors for every bank |
| [`pdftext`](pdftext) | Takes the text out of a PDF, for the packages that read text |

More may follow. The API can change until v1.0.0.

## atqr

```sh
go get github.com/Jeckerson/ptfinance/atqr
```

```go
file, err := os.ReadFile("invoice.pdf") // or .jpg, .png, .webp
if err != nil {
	return err
}
text, err := atqr.Reader{}.Decode(ctx, file) // atqr.ErrNoCode when there is none
if err != nil {
	return err
}
inv, err := atqr.Parse(text)
if err != nil {
	return err
}
fmt.Println(inv.IssuerNIF, inv.DocID, inv.ATCUD, inv.TotalCents, inv.VATCents)
```

- **Files:** JPEG, PNG and WebP are read in Go. PDFs need `pdftoppm` (Debian and Ubuntu: `poppler-utils`), and their
  first two pages are read. For an iPhone's HEIC photos, give `Reader.HEIC` a converter.
- **Hard photos:** it tries more contrast, a softened copy (a receipt printer's specks), the four directions, other sizes
  and parts of the page, for up to 2.5 seconds an image (`Reader.Budget`).
- **Several invoices in one file:** `DecodeAll` returns every code.
- **Codes that don't add up:** `Parse` refuses them with `ErrTotals`, `ErrNIF`, `ErrDate` or `ErrAmount`. `Read` gives
  the fields without those checks: some shops' receipts leave the bases out.
- **Files from strangers:** images over 50 megapixels are refused before they are decoded, and `pdftoppm` runs without
  your environment variables. It still runs as your user: to parse PDFs in a sandbox, set `Reader.PDF`.

It reads what the code says. It doesn't ask the tax authority whether the invoice exists.

## novobanco

```sh
go get github.com/Jeckerson/ptfinance/novobanco
```

```go
file, err := os.ReadFile("extrato.pdf")
if err != nil {
	return err
}
text, err := pdftext.Reader{MaxPages: 50}.Layout(ctx, file) // a longer file is refused before it is read
if err != nil {
	return err
}
st, err := novobanco.ParseStatement(text, "4321") // the account, or its last digits
if err != nil {
	return err // bank.ErrNotStatement, ErrNoAccount, ErrMalformed or ErrBalances
}
for _, m := range st.Movements {
	fmt.Println(m.BookedOn.Format(time.DateOnly), m.Description, m.AmountCents)
}
```

- **One statement, several accounts:** `Accounts` gives the numbers of those it holds, for `ParseStatement`.
- **A statement that doesn't add up is refused whole.** The text doesn't say whether an amount was a debit or a credit,
  so each sign comes from the balances around it, and a missing line or page shows.
- **Card terminal:** `ParseTPADetail` reads the detailed report, operation by operation. `ParseTPASummary` reads the
  month's summary, with the other brands and the bank's charges.
- **Fees:** `ParseInvoice` reads the bank's invoices for them.
- **The text comes from you.** `pdftext` needs `pdftotext` (Debian and Ubuntu: `poppler-utils`) and gives it none of
  your environment variables. It still runs as your user: to parse strangers' PDFs in a sandbox, run `pdftotext` there.
- A scan has no text to read, so it is refused.

This project isn't affiliated with Novo Banco.

## Something doesn't read?

Open an issue with the text, its names and numbers changed, or a made-up file that fails the same way. **Please don't
post a real invoice or statement:** it holds people's tax numbers and who they pay.

## Licence

[Apache-2.0](LICENSE). This project isn't affiliated with the Autoridade Tributária e Aduaneira.
