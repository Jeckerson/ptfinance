# ptfinance

Go packages for Portuguese business paperwork.

| Package | What it does |
|---|---|
| [`atqr`](atqr) | Finds the QR code every Portuguese invoice carries (Portaria 195/2020) in a photo, a scan or a PDF, reads it, and checks that its amounts add up |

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
- **Hard photos:** it tries more contrast, the four directions, other sizes and parts of the page, for up to 2.5
  seconds an image (`Reader.Budget`).
- **Several invoices in one file:** `DecodeAll` returns every code.
- **Codes that don't add up:** `Parse` refuses them with `ErrTotals`, `ErrNIF`, `ErrDate` or `ErrAmount`. `Read` gives
  the fields without those checks: some shops' receipts leave the bases out.
- **Files from strangers:** images over 50 megapixels are refused before they are decoded, and `pdftoppm` runs without
  your environment variables. It still runs as your user: to parse PDFs in a sandbox, set `Reader.PDF`.

It reads what the code says. It doesn't ask the tax authority whether the invoice exists.

## Something doesn't read?

Open an issue with the code's text, its numbers changed, or a made-up file that fails the same way. **Please don't post
a real invoice:** it holds people's tax numbers.

## Licence

[Apache-2.0](LICENSE). This project isn't affiliated with the Autoridade Tributária e Aduaneira.
