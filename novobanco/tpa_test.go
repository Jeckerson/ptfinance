package novobanco_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/Jeckerson/ptfinance/novobanco"
)

var lisbon = func() *time.Location {
	l, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		panic(err)
	}
	return l
}()

// Invented reports in the layouts of the bank's card terminal documents.
const tpaDetail = `EXTTPAD:DOC
 MOVTPA1 - NB                       NOVO BANCO                               08/06/2031 00:00:00 PAG.0001

 X00/00                        MOVIMENTOS DE POS ENTRE 05/06/2031 E 07/06/2031                        00X
                                      DATA DE FECHO DE TPA: 08/06/2031
 NIF: 000 000 000                                                                   CONTA: 0000 0000 0000


 :. COMERCIANTE/ESTABELECIMENTO/TPA : 0000000/0000/0007654321

 :.. PERIODO CONTABILISTICO : 7 (2031-06-06 08:09:10)

 ID MOV DATA MOVIMENTO   OPERAÇÃO           PRODUTO FINANCEIRO IMPORTÂNCIA     TSC      IF       LIQUIDO
 ========================================================================================================
 000101 05/06/2031 09:30 COMPRA             MULTIBANCO             10,00      0,10      0,02        9,90

 :.. PERIODO CONTABILISTICO : 8 (2031-06-07)

 ID MOV DATA MOVIMENTO   OPERAÇÃO           PRODUTO FINANCEIRO IMPORTÂNCIA     TSC      IF       LIQUIDO
 ========================================================================================================
 000102 07/06/2031 10:45 COMPRA             MULTIBANCO              5,00      0,00      0,01        5,00
 000103 07/06/2031 11:15 DEVOLUCAO COMPRA   MB WAY             -2.000,00      0,00      0,00   -2.000,00

 INFORMAÇÃO COMPLEMENTAR :
 -IF - CUSTO INTERBANCÁRIO A PAGAR PELO NOVO BANCO AO BANCO TITULAR DO CARTÃO
`

const tpaSummary = `        Extrato Nº 06/2031
        Mês de: junho de 2031
        Data de Emissão: 01-07-2031
                                                                                  DETALHE POR ESTABELECIMENTO
                         Comissão                              Imposto            Valor Unitário          Quantidade                Valor Bruto            Taxa Imposto Valor Imposto                          Valor Total
        Comissão de Gestão Mensal                                 IVA                    7,00                        2                           14,00             23%                                3,22                    17,22
         Valor em Euros
                                                                                        DETALHE POR FECHO DE TPA
           TPA           Data de          Hora         Nº                                                                        Outros              Valor                               Pagam./
                          Fecho                      Período      Movimento              TSC                   IF*              Valor Liq.        Creditado          Banco      Outros Carreg.**    TOTAL
          7654321 06/06/2031            08:09:10        7                 10,00                 0,10                 0,02               50,00             59,90                 1                 3                   -            4
                       07/06/2031       20:00:00        8                  5,00                 0,00                 0,01            1.100,25          1.105,25                 1                 2                   -            3
                       06/06/2031       08:09:10        7                 10,00                 0,10                 0,02               50,00             59,90                 1                 3                   -            4
`

func TestParseTPADetail(t *testing.T) {
	got := novobanco.ParseTPADetail(tpaDetail, lisbon)
	want := []novobanco.TPAClosing{
		{Terminal: "7654321", Period: 7, At: time.Date(2031, 6, 6, 8, 9, 10, 0, lisbon), Operations: []novobanco.TPAOperation{
			{ID: "000101", At: time.Date(2031, 6, 5, 9, 30, 0, 0, lisbon), Operation: "COMPRA", Product: "MULTIBANCO", AmountCents: 1000, TSCCents: 10, IFCents: 2, NetCents: 990},
		}},
		{Terminal: "7654321", Period: 8, At: time.Date(2031, 6, 7, 0, 0, 0, 0, lisbon), Operations: []novobanco.TPAOperation{ // a closing with no time on it
			{ID: "000102", At: time.Date(2031, 6, 7, 10, 45, 0, 0, lisbon), Operation: "COMPRA", Product: "MULTIBANCO", AmountCents: 500, IFCents: 1, NetCents: 500},
			{ID: "000103", At: time.Date(2031, 6, 7, 11, 15, 0, 0, lisbon), Operation: "DEVOLUCAO COMPRA", Product: "MB WAY", AmountCents: -200000, NetCents: -200000},
		}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("closings = %+v\nwant %+v", got, want)
	}
	if got := novobanco.ParseTPADetail(tpaSummary, lisbon); len(got) != 0 {
		t.Errorf("a summary read as a detail: %+v", got)
	}
	if got := novobanco.ParseTPADetail(tpaDetail, nil); len(got) != 2 || got[0].At.Location() != time.UTC {
		t.Errorf("with no location = %+v", got)
	}
}

func TestParseTPASummary(t *testing.T) {
	got := novobanco.ParseTPASummary(tpaSummary, lisbon)
	want := novobanco.TPASummary{
		Month: date("2031-06-01"),
		Closings: []novobanco.TPASummaryClosing{ // the row printed twice comes once
			{Terminal: "7654321", Period: 7, At: time.Date(2031, 6, 6, 8, 9, 10, 0, lisbon), MultibancoCents: 1000, TSCCents: 10, IFCents: 2,
				OthersCents: 5000, CreditedCents: 5990, MultibancoCount: 1, OthersCount: 3, Complete: true},
			{Terminal: "7654321", Period: 8, At: time.Date(2031, 6, 7, 20, 0, 0, 0, lisbon), MultibancoCents: 500, IFCents: 1,
				OthersCents: 110025, CreditedCents: 110525, MultibancoCount: 1, OthersCount: 2, Complete: true},
		},
		Fees: []novobanco.TPAFee{{Name: "Comissão de Gestão Mensal", Quantity: 2, NetCents: 1400, VATRate: 23, VATCents: 322, TotalCents: 1722}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("summary = %+v\nwant %+v", got, want)
	}
	// A row cut short still gives its Multibanco amount.
	short := novobanco.ParseTPASummary("  7654321 20/06/2031 10:00:00   9    12,00   0,00\n", nil)
	if len(short.Closings) != 1 || short.Closings[0].MultibancoCents != 1200 || short.Closings[0].Complete || !short.Month.IsZero() {
		t.Errorf("a short row = %+v", short)
	}
	uncounted := novobanco.ParseTPASummary("  7654321 20/06/2031 10:00:00   9    12,00   0,00   0,00   1,00   13,00\n", nil)
	if len(uncounted.Closings) != 1 || uncounted.Closings[0].Complete || uncounted.Closings[0].CreditedCents != 0 {
		t.Errorf("a row with no counts = %+v", uncounted)
	}
	if s := novobanco.ParseTPASummary("just text", lisbon); !reflect.DeepEqual(s, novobanco.TPASummary{}) {
		t.Errorf("text = %+v", s)
	}
}
