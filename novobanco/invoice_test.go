package novobanco_test

import (
	"errors"
	"testing"

	"github.com/Jeckerson/ptfinance/novobanco"
)

// An invented invoice in the layout of the bank's "Faturas Avulso".
const feeInvoice = `
                                                       ATCUD: AAAA0000-7777777
                                                       FATURA Nº/INVOICE Nº                           7777777
                                                       Data/Date:                                     02/07/2031
     N/Nº Contribuinte/Fiscal Number:   500000000
     Conta Nº/Account Nº:               0000 0000 0000
     V/Nº Contribuinte/Fiscal Number:   509999999                      EMPRESA INVENTADA LDA
     Moeda/Currency EUR
     Descrição                                                         Taxa Imposto (%)          Valor Total Líquido
     Description                                                       Tax Rate (%)              Total Net Value
     Comissão Exemplo -ESTAB.0000 - 06/2031                                       23,00                 1.000,00
     Apoio Comercial: 000 000 000
     Taxa Imposto       Base Tributável       Valor Imposto            Valor Total Líquido/
     Tax Rate           Tax Base              Tax Value                Total Net Value                         1.000,00
     23,00%                    1.000,00              230,00            Valor Imposto/Tax Value                   230,00
     Total                     1.000,00              230,00            Valor Total/Total Value                 1.230,00
`

func TestParseInvoice(t *testing.T) {
	inv, err := novobanco.ParseInvoice(feeInvoice)
	if err != nil || inv != (novobanco.Invoice{Number: "7777777", Date: date("2031-07-02"), TotalCents: 123000, Description: "Comissão Exemplo -ESTAB.0000 - 06/2031"}) {
		t.Errorf("invoice = %+v, %v", inv, err)
	}
	inv, err = novobanco.ParseInvoice("FATURA Nº/INVOICE Nº 42\nData/Date: 01/02/2031\nValor Total/Total Value   8,61\n")
	if err != nil || inv.TotalCents != 861 || inv.Description != "" {
		t.Errorf("an invoice with no lines = %+v, %v", inv, err)
	}
	for _, s := range []string{"", "Extrato de conta\nSaldo 12,00", "FATURA Nº/INVOICE Nº 42\nData/Date: 01/02/2031\n",
		"FATURA Nº/INVOICE Nº 42\nData/Date: 31/02/2031\nValor Total/Total Value   8,61\n"} {
		if inv, err := novobanco.ParseInvoice(s); !errors.Is(err, novobanco.ErrNotInvoice) {
			t.Errorf("%q read as %+v, %v", s, inv, err)
		}
	}
}
