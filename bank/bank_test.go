package bank_test

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/Jeckerson/ptfinance/bank"
)

// A program may read a statement in one place and use it in another: the JSON names stay.
func TestJSON(t *testing.T) {
	day := time.Date(2031, 2, 3, 0, 0, 0, 0, time.UTC)
	zero := int64(0)
	st := bank.Statement{Number: "2/2031", Account: "000000004321", From: day, To: day, OpeningCents: 1000, Movements: []bank.Movement{
		{BookedOn: day, ValueOn: day, Description: "Venda", Detail: "loja", AmountCents: -1000, BalanceAfterCents: &zero, Number: "7"},
		{BookedOn: day, Description: "Sem saldo"},
	}}
	const want = `{"number":"2/2031","account":"000000004321","from":"2031-02-03T00:00:00Z","to":"2031-02-03T00:00:00Z","opening":1000,"closing":0,"movements":[` +
		`{"booked_on":"2031-02-03T00:00:00Z","value_on":"2031-02-03T00:00:00Z","description":"Venda","detail":"loja","amount":-1000,"balance_after":0,"number":"7"},` +
		`{"booked_on":"2031-02-03T00:00:00Z","description":"Sem saldo","amount":0}]}`
	got, err := json.Marshal(st)
	if err != nil || string(got) != want {
		t.Fatalf("JSON = %s, %v\nwant %s", got, err, want)
	}
	var back bank.Statement
	if err := json.Unmarshal(got, &back); err != nil || !reflect.DeepEqual(back, st) {
		t.Errorf("back = %+v, %v", back, err)
	}
}
