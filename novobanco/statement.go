package novobanco

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Jeckerson/ptfinance/bank"
)

var (
	statementNumber = regexp.MustCompile(`Extrato Integrado nº\s*(\d+/\d{4})`)
	// "CONTA EXEMPLO DO nº 0000 0000 4321 de 01.02.2031 a 28.02.2031": an account's section, on each of its pages.
	accountLine  = regexp.MustCompile(`^\s*(.+?)\s+nº\s+([0-9 ]{8,}?)\s+de\s+(\d\d\.\d\d\.\d{4})\s+a\s+(\d\d\.\d\d\.\d{4})\s*$`)
	openingLine  = regexp.MustCompile(`^\s*\d\d\.\d\d\.\d\d\s+SALDO ANTERIOR\s+(` + amount + `)\s*$`)
	closingLine  = regexp.MustCompile(`^\s*\d\d\.\d\d\.\d\d\s+SALDO CONTABIL[ÍI]STICO\s+(` + amount + `)\s*$`)
	totalLine    = regexp.MustCompile(`^\s+TOTAL\s+` + amount)
	movementLine = regexp.MustCompile(`^\s*(\d\d\.\d\d\.\d\d)\s+(?:(\d\d\.\d\d\.\d\d)\s+)?(.+?)\s+(?:(` + amount + `)\s+)?(` + amount + `)\s*$`)
	// Lines between movements that aren't a movement's second line: a page's foot and head, and the column titles.
	pageLine = regexp.MustCompile(`Extrato Integrado|Página|^\s*Data\s*$|Data Valor|Descritivo|MOVIMENTOS DE CONTA|Novo Banco, S\.A\.|Linha Direta|capital social|Taguspark|pessoa coletiva|Atendimento|Processado por`)
)

// maxDetail is the longest line taken as a movement's second one. A longer one is the page's small print.
const maxDetail = 60

// StatementNumber is a statement's number ("5/2026"), or "" when the text isn't a statement's.
func StatementNumber(text string) string {
	if m := statementNumber.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return ""
}

// Accounts are the accounts a statement holds, as it prints their numbers: digits only, in order, each once. Any of them
// can be given to ParseStatement. They are nil when the text isn't a statement.
func Accounts(text string) []string {
	if StatementNumber(text) == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if h := accountLine.FindStringSubmatch(line); h != nil {
			if digits := strings.ReplaceAll(h[2], " ", ""); !slices.Contains(out, digits) {
				out = append(out, digits)
			}
		}
	}
	return out
}

// ParseStatement reads one account of a monthly statement ("Extrato Integrado"), which may hold several. account is the
// account's number as the statement prints it, or the end of it: its last 4 digits will do.
//
// The text doesn't say whether an amount was in the debit or the credit column, so each movement's sign comes from the
// balances around it. A statement whose balances don't follow from each other, from the opening one to the closing one,
// is refused whole with bank.ErrBalances. The other refusals are bank.ErrNotStatement, bank.ErrNoAccount and
// bank.ErrMalformed. The error gives the text's line and the balances, never a description.
func ParseStatement(text, account string) (bank.Statement, error) {
	st := bank.Statement{Number: StatementNumber(text)}
	if st.Number == "" {
		return bank.Statement{}, fmt.Errorf("novobanco: %w", bank.ErrNotStatement)
	}
	refuse := func(err error) (bank.Statement, error) {
		return bank.Statement{}, fmt.Errorf("novobanco: statement %s: %w", st.Number, err)
	}
	account = strings.ReplaceAll(account, " ", "")
	if account == "" {
		return refuse(bank.ErrNoAccount)
	}

	const (
		outside = iota
		before  // in the account's section, before SALDO ANTERIOR
		within  // between SALDO ANTERIOR and TOTAL
		after   // after TOTAL, before SALDO CONTABILÍSTICO
	)
	at := outside
	found, closed := false, false
	var balance int64
	var detail []string // the lines so far under the last movement
	endMovement := func() {
		if len(detail) > 0 {
			st.Movements[len(st.Movements)-1].Detail = strings.Join(detail, " ")
			detail = nil
		}
	}
	for i, line := range strings.Split(text, "\n") {
		fail := func(err error) (bank.Statement, error) { return refuse(fmt.Errorf("line %d: %w", i+1, err)) }
		if h := accountLine.FindStringSubmatch(line); h != nil {
			digits := strings.ReplaceAll(h[2], " ", "")
			switch {
			case !strings.HasSuffix(digits, account):
				at = outside
			case !found:
				found, at, st.Account = true, before, digits
				var err, err2 error
				st.From, err = day("02.01.2006", h[3])
				st.To, err2 = day("02.01.2006", h[4])
				if err != nil || err2 != nil {
					return fail(bank.ErrMalformed)
				}
			} // else the account's next page
			continue
		}
		if at == outside || strings.TrimSpace(line) == "" {
			continue
		}
		switch {
		case at == before:
			if m := openingLine.FindStringSubmatch(line); m != nil {
				c, err := cents(m[1])
				if err != nil {
					return fail(bank.ErrMalformed)
				}
				st.OpeningCents, balance, at = c, c, within
			}
		case at == after:
			if m := closingLine.FindStringSubmatch(line); m != nil {
				c, err := cents(m[1])
				if err != nil {
					return fail(bank.ErrMalformed)
				}
				st.ClosingCents, closed, at = c, true, outside
			}
		case totalLine.MatchString(line):
			at = after
		case movementLine.MatchString(line):
			m, err := movement(movementLine.FindStringSubmatch(line), balance)
			if err != nil {
				return fail(err)
			}
			endMovement()
			balance = *m.BalanceAfterCents
			st.Movements = append(st.Movements, m)
		case pageLine.MatchString(line):
		default:
			if t := words(line); len(t) <= maxDetail && len(st.Movements) > 0 {
				detail = append(detail, t)
			}
		}
	}
	endMovement()
	switch {
	case !found:
		return refuse(bank.ErrNoAccount)
	case !closed:
		return refuse(fmt.Errorf("%w: no SALDO CONTABILÍSTICO", bank.ErrBalances))
	case balance != st.ClosingCents:
		return refuse(fmt.Errorf("%w: the movements end at %d cents, the statement closes at %d", bank.ErrBalances, balance, st.ClosingCents))
	}
	return st, nil
}

// movement reads what movementLine matched. Its sign comes from the balance before it.
func movement(m []string, before int64) (bank.Movement, error) {
	mv := bank.Movement{Description: words(m[3])}
	var err error
	if mv.BookedOn, err = day("02.01.06", m[1]); err != nil {
		return mv, bank.ErrMalformed
	}
	if m[2] != "" {
		if mv.ValueOn, err = day("02.01.06", m[2]); err != nil {
			return mv, bank.ErrMalformed
		}
	}
	after, err := cents(m[5])
	if err != nil {
		return mv, bank.ErrMalformed
	}
	mv.BalanceAfterCents = &after
	if m[4] == "" {
		if after != before {
			return mv, fmt.Errorf("%w: %d cents before and %d after, with no amount", bank.ErrBalances, before, after)
		}
		return mv, nil
	}
	a, err := cents(m[4])
	if err != nil {
		return mv, bank.ErrMalformed
	}
	switch after {
	case before - a:
		mv.AmountCents = -a
	case before + a:
		mv.AmountCents = a
	case before: // no amount: the description ends in a number that looks like one
		mv.Description = words(m[3] + " " + m[4])
	default:
		return mv, fmt.Errorf("%w: %d cents before, an amount of %d, %d after", bank.ErrBalances, before, a, after)
	}
	return mv, nil
}

func day(layout, s string) (time.Time, error) { return time.Parse(layout, s) }

// words is s with one space between its words.
func words(s string) string { return strings.Join(strings.Fields(s), " ") }
