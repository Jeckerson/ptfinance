// Package bank is what a bank's statement says, the same for every bank. Each bank's reader (novobanco) returns it.
//
// Amounts are whole cents of the account's currency. Days are at 00:00 UTC. The JSON names are part of the API: they
// don't change within a major version.
package bank

import (
	"errors"
	"time"
)

// Why a reader refuses a statement. It is refused whole: no movement comes back.
var (
	ErrNotStatement = errors.New("not one of the bank's statements")
	ErrNoAccount    = errors.New("the account isn't in the statement")
	ErrMalformed    = errors.New("a date or an amount can't be read")
	ErrBalances     = errors.New("the balances don't add up") // a line or a page is missing, or was read wrong
)

// Movement is one line of an account.
type Movement struct {
	BookedOn          time.Time `json:"booked_on"`
	ValueOn           time.Time `json:"value_on,omitzero"`       // zero: the bank gives none
	Description       string    `json:"description"`             // as the bank writes it, with one space between words
	Detail            string    `json:"detail,omitempty"`        // the lines under the description
	AmountCents       int64     `json:"amount"`                  // negative: money out
	BalanceAfterCents *int64    `json:"balance_after,omitempty"` // nil: the bank gives none
	Number            string    `json:"number,omitempty"`        // the bank's own number for it
}

// Statement is one account from one day to another, both included. A reader returns it only when the movements lead from
// the opening balance to the closing one.
type Statement struct {
	Number       string     `json:"number,omitempty"` // the bank's: "5/2026"
	Account      string     `json:"account"`          // its digits, as the statement gives them
	From         time.Time  `json:"from"`
	To           time.Time  `json:"to"`
	OpeningCents int64      `json:"opening"`
	ClosingCents int64      `json:"closing"`
	Movements    []Movement `json:"movements"` // oldest first
}
