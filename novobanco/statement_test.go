package novobanco_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Jeckerson/ptfinance/bank"
	"github.com/Jeckerson/ptfinance/novobanco"
)

// An invented statement in the bank's layout: a summary first (its TOTAL isn't the account's), one account over two
// pages (the header comes again, with a page's foot between), a movement's second line and the page's small print, a
// movement with no amount whose description ends in what looks like one, and then another account.
const statement = `                             POSIÇÃO FINANCEIRA
                             TOTAL                                                                       500,00          TOTAL     0,00
                            Novo Banco, S.A.
                                                                                  Extrato Integrado nº 2/2031            Página 1|4
                            MOVIMENTOS DE CONTA
                            CONTA EXEMPLO DO nº 0000 0000 4321 de 01.02.2031 a 28.02.2031
                                     Data
                              Data Valor                         Descritivo                        Débito             Crédito          Saldo (Euros)
                            01.02.31          SALDO ANTERIOR                                                                                    500,00
                            03.02.31 03.02.31 Fecho Tpa 0000000009 Período N° 007                                                       500,00
                            04.02.31 04.02.31 Cobrança Sdd Seguradora Inventada Adc                     40,10                                   459,90
                                              00000000
                            05.02.31 05.02.31 Trf Imediata Sepa+ De Cliente Inventado                                   1.200,00              1.659,90
                                                                                  Extrato Integrado nº 2/2031            Página 2|4
                            CONTA EXEMPLO DO nº 0000 0000 4321 de 01.02.2031 a 28.02.2031
                              Data Valor                         Descritivo                        Débito             Crédito          Saldo (Euros)
                            10.02.31 10.02.31 Compra Mb Cartão **** 000* Papelaria Inventada            12,35                                 1.647,55
                                              Terra   De Ninguém
                            O texto pequeno da página, que é mais comprido do que a segunda linha de um movimento
                            13.02.31 12.02.31 Programa Exemplo 10,00 USD Cartão ****000*                                                      1.647,55
                            14.02.31 14.02.31 Devolução Exemplo 10,00                                                                         1.647,55
                                                                                        TOTAL                 52,45            1.200,00
                            28.02.31          SALDO CONTABILÍSTICO                                                                            1.647,55
                                              SALDO DISPONÍVEL                                                                                1.647,55
                            CONTA EXEMPLO PP nº 0000 0000 8765 de 01.02.2031 a 28.02.2031
                            01.02.31          SALDO ANTERIOR                                                                                    -7,00
                            06.02.31 06.02.31 Movimento Da Outra Conta                                                      9,00                  2,00
                                                                                        TOTAL                  0,00                9,00
                            28.02.31          SALDO CONTABILÍSTICO                                                                                2,00
`

func date(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func TestParseStatement(t *testing.T) {
	st, err := novobanco.ParseStatement(statement, "4321")
	if err != nil {
		t.Fatal(err)
	}
	if st.Number != "2/2031" || st.Account != "000000004321" || !st.From.Equal(date("2031-02-01")) || !st.To.Equal(date("2031-02-28")) ||
		st.OpeningCents != 50000 || st.ClosingCents != 164755 {
		t.Errorf("statement = %+v", st)
	}
	want := []struct {
		booked, value, desc, detail string
		cents, after                int64
	}{
		{"2031-02-03", "2031-02-03", "Fecho Tpa 0000000009 Período N° 007", "", 0, 50000},
		{"2031-02-04", "2031-02-04", "Cobrança Sdd Seguradora Inventada Adc", "00000000", -4010, 45990},
		{"2031-02-05", "2031-02-05", "Trf Imediata Sepa+ De Cliente Inventado", "", 120000, 165990},
		{"2031-02-10", "2031-02-10", "Compra Mb Cartão **** 000* Papelaria Inventada", "Terra De Ninguém", -1235, 164755},
		{"2031-02-13", "2031-02-12", "Programa Exemplo 10,00 USD Cartão ****000*", "", 0, 164755},
		{"2031-02-14", "2031-02-14", "Devolução Exemplo 10,00", "", 0, 164755}, // the number is the description's: the balance didn't move
	}
	if len(st.Movements) != len(want) {
		t.Fatalf("%d movements, want %d: %+v", len(st.Movements), len(want), st.Movements)
	}
	for i, w := range want {
		m := st.Movements[i]
		if !m.BookedOn.Equal(date(w.booked)) || !m.ValueOn.Equal(date(w.value)) || m.Description != w.desc || m.Detail != w.detail ||
			m.AmountCents != w.cents || m.BalanceAfterCents == nil || *m.BalanceAfterCents != w.after {
			t.Errorf("movement %d = %+v, want %+v", i, m, w)
		}
	}
	if st, err := novobanco.ParseStatement(statement, "0000 0000 8765"); err != nil || st.OpeningCents != -700 || st.ClosingCents != 200 || len(st.Movements) != 1 {
		t.Errorf("the other account, by its whole number = %+v, %v", st, err)
	}
	if n := novobanco.StatementNumber(statement); n != "2/2031" {
		t.Errorf("number = %q", n)
	}
	if n := novobanco.StatementNumber("FATURA Nº/INVOICE Nº 1"); n != "" {
		t.Errorf("an invoice's statement number = %q", n)
	}
}

func TestAccounts(t *testing.T) {
	got := novobanco.Accounts(statement)
	if want := []string{"000000004321", "000000008765"}; !slices.Equal(got, want) {
		t.Errorf("accounts = %q, want %q", got, want)
	}
	for _, a := range got {
		if _, err := novobanco.ParseStatement(statement, a); err != nil {
			t.Errorf("account %s is found, yet not read: %v", a, err)
		}
	}
	for name, text := range map[string]string{
		"not a statement":       "just text",
		"no statement's number": strings.ReplaceAll(statement, "Extrato Integrado nº 2/2031", "Extrato"),
		"nothing":               "",
	} {
		if got := novobanco.Accounts(text); got != nil {
			t.Errorf("%s: accounts = %q", name, got)
		}
	}
}

func TestParseStatementRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		text, account string
		want          error
		says          string
	}{
		"not a statement":      {"just text", "4321", bank.ErrNotStatement, ""},
		"another account":      {statement, "5555", bank.ErrNoAccount, ""},
		"no account":           {statement, "", bank.ErrNoAccount, ""},
		"a balance changed":    {strings.Replace(statement, "459,90", "450,00", 1), "4321", bank.ErrBalances, "line 11"},
		"a movement missing":   {without(statement, "Trf Imediata"), "4321", bank.ErrBalances, "line 16"},
		"an amount missing":    {strings.Replace(statement, "40,10 ", "      ", 1), "4321", bank.ErrBalances, "line 11"},
		"its last page gone":   {without(without(statement, "52,45"), "1.647,55"), "4321", bank.ErrBalances, "no SALDO CONTABILÍSTICO"}, // the next account's lines aren't its own
		"the last one missing": {without(statement, "Movimento Da Outra"), "8765", bank.ErrBalances, "closes"},
		"no closing balance":   {without(statement, "SALDO CONTABILÍSTICO"), "4321", bank.ErrBalances, "SALDO CONTABILÍSTICO"},
		"an impossible day":    {strings.Replace(statement, "04.02.31 04.02.31", "31.02.31 31.02.31", 1), "4321", bank.ErrMalformed, "line 11"},
		"an endless amount":    {strings.Replace(statement, "1.659,90", "1"+strings.Repeat(".659", 9)+",90", 1), "4321", bank.ErrMalformed, "line 13"},
	} {
		st, err := novobanco.ParseStatement(tc.text, tc.account)
		if !errors.Is(err, tc.want) || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%s: %v, want %v saying %q", name, err, tc.want, tc.says)
		}
		if st.Movements != nil {
			t.Errorf("%s: refused, yet %d movements came back", name, len(st.Movements))
		}
	}
	// A refusal may end up in a log: it names the line, not what the customer bought.
	_, err := novobanco.ParseStatement(strings.Replace(statement, "459,90", "450,00", 1), "4321")
	if err == nil || strings.Contains(err.Error(), "Seguradora") {
		t.Errorf("the refusal tells the description: %v", err)
	}
}

func without(text, part string) string {
	var out []string
	for _, l := range strings.Split(text, "\n") {
		if !strings.Contains(l, part) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// The text may come from a stranger's file: the time to read it grows with its length, not with its square.
func TestParseStatementIsQuickOnALongText(t *testing.T) {
	head := "Extrato Integrado nº 1/2031\n X nº 0000 0000 1 de 01.02.2031 a 01.02.2031\n01.02.31 SALDO ANTERIOR 0,00\n01.02.31 A 0,00\n"
	text := head + strings.Repeat("a line under the movement\n", 40_000) // 1 MB: 4 minutes when each line joined the rest again
	start := time.Now()
	if _, err := novobanco.ParseStatement(text, "1"); !errors.Is(err, bank.ErrBalances) {
		t.Errorf("no closing balance: %v", err)
	}
	if got := novobanco.Accounts(text); len(got) != 1 {
		t.Errorf("accounts = %q", got)
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Errorf("1 MB took %v", d)
	}
}

// Whatever the text, a statement that is read adds up.
func FuzzParseStatement(f *testing.F) {
	f.Add(statement, "4321")
	f.Add(statement, "8765")
	f.Add("Extrato Integrado nº 1/2031\n X nº 0000 0000 1 de 01.02.2031 a 01.02.2031\n01.02.31 SALDO ANTERIOR 0,00\n01.02.31 A 1,00 1,00\n TOTAL 0,00\n01.02.31 SALDO CONTABILISTICO 1,00", "1")
	f.Fuzz(func(t *testing.T, text, account string) {
		st, err := novobanco.ParseStatement(text, account)
		if err != nil {
			return
		}
		balance := st.OpeningCents
		for i, m := range st.Movements {
			if balance += m.AmountCents; balance != *m.BalanceAfterCents {
				t.Fatalf("movement %d leaves %d, it says %d", i, balance, *m.BalanceAfterCents)
			}
		}
		if balance != st.ClosingCents {
			t.Fatalf("the movements leave %d, the statement closes at %d", balance, st.ClosingCents)
		}
	})
}

func ExampleParseStatement() {
	text := `Extrato Integrado nº 1/2031
CONTA EXEMPLO DO nº 0000 0000 4321 de 01.01.2031 a 31.01.2031
01.01.31           SALDO ANTERIOR                    100,00
02.01.31 02.01.31  Renda Exemplo            60,00     40,00
09.01.31 09.01.31  Venda Exemplo            25,50     65,50
                   TOTAL                    60,00     25,50
31.01.31           SALDO CONTABILÍSTICO               65,50`
	st, err := novobanco.ParseStatement(text, "4321")
	if err != nil {
		fmt.Println(err)
		return
	}
	for _, m := range st.Movements {
		fmt.Println(m.BookedOn.Format(time.DateOnly), m.Description, m.AmountCents)
	}
	// Output:
	// 2031-01-02 Renda Exemplo -6000
	// 2031-01-09 Venda Exemplo 2550
}
