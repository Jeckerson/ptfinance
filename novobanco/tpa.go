package novobanco

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// TPAOperation is one operation of a detailed report.
type TPAOperation struct {
	ID          string    `json:"id"` // the bank's "ID MOV"
	At          time.Time `json:"at"` // to the minute
	Operation   string    `json:"operation"`
	Product     string    `json:"product"`
	AmountCents int64     `json:"amount"`
	TSCCents    int64     `json:"tsc"` // the bank's commission
	IFCents     int64     `json:"if"`  // the interbank fee, which the bank pays and not the shop
	NetCents    int64     `json:"net"`
}

// TPAClosing is one closing of the terminal ("período contabilístico") in a detailed report.
type TPAClosing struct {
	Terminal   string         `json:"terminal"` // without its leading zeros
	Period     int            `json:"period"`
	At         time.Time      `json:"at"`
	Operations []TPAOperation `json:"operations,omitempty"`
}

// TPASummaryClosing is one row of the summary's "Detalhe por fecho de TPA".
type TPASummaryClosing struct {
	Terminal        string    `json:"terminal"`
	Period          int       `json:"period"`
	At              time.Time `json:"at"`
	MultibancoCents int64     `json:"multibanco"` // the bank's own network, before its commission
	TSCCents        int64     `json:"tsc"`
	IFCents         int64     `json:"if"`
	OthersCents     int64     `json:"others"`   // the other brands, after their commission
	CreditedCents   int64     `json:"credited"` // what the bank pays into the account
	MultibancoCount int       `json:"multibanco_count"`
	OthersCount     int       `json:"others_count"`
	Complete        bool      `json:"complete"` // false: the row was cut short, and only MultibancoCents was read
}

// TPAFee is one of the bank's charges for the terminal, such as the monthly one.
type TPAFee struct {
	Name       string `json:"name"`
	Quantity   int    `json:"quantity"`
	NetCents   int64  `json:"net"`
	VATRate    int    `json:"vat_rate"` // %
	VATCents   int64  `json:"vat"`
	TotalCents int64  `json:"total"`
}

// TPASummary is a month of the terminals.
type TPASummary struct {
	Month    time.Time           `json:"month,omitzero"` // its first day, UTC; zero when the text doesn't say
	Closings []TPASummaryClosing `json:"closings,omitempty"`
	Fees     []TPAFee            `json:"fees,omitempty"`
}

var (
	terminalLine = regexp.MustCompile(`COMERCIANTE/ESTABELECIMENTO/TPA\s*:\s*\d+/\d+/(\d+)`)
	periodLine   = regexp.MustCompile(`PERIODO CONTABILISTICO\s*:\s*(\d+)\s*\((\d{4}-\d{2}-\d{2})(?:\s+(\d{2}:\d{2}:\d{2}))?`)
	// "000101 05/06/2031 09:30 COMPRA             MULTIBANCO             10,00      0,10      0,02        9,90"
	operationLine = regexp.MustCompile(`^\s*(\d{3,})\s+(\d{2}/\d{2}/\d{4})\s+(\d{2}:\d{2})\s+(\S+(?: \S+)*?)\s{2,}(\S+(?: \S+)*?)\s{2,}(` +
		amount + `)\s+(` + amount + `)\s+(` + amount + `)\s+(` + amount + `)\s*$`)
	monthLine = regexp.MustCompile(`Mês de:\s*(\p{L}+)\s+de\s+(\d{4})`)
	// "7654321 06/06/2031 08:09:10   7   10,00   0,10   0,02   50,00   59,90   1   3   -   4": the terminal, only on its
	// first closing; the date, the time and the period; five amounts; how many operations (the bank's, others, all).
	summaryLine = regexp.MustCompile(`(?m)^\s*(?:(\d{5,})\s+)?(\d{2}/\d{2}/\d{4})\s+(\d{2}:\d{2}:\d{2})\s+(\d+)((?:\s+` + amount +
		`){1,5})(?:\s+(\d+)\s+(\d+)\s+(?:\S+)\s+(\d+))?`)
	amounts = regexp.MustCompile(amount)
	// "Comissão de Gestão Mensal   IVA   7,00   2   14,00   23%   3,22   17,22": the charge, its tax, the price of one,
	// how many, the net value, the VAT rate, the VAT and the total.
	feeLine = regexp.MustCompile(`(?m)^\s*(Comiss\S*(?: \S+)*?)\s{2,}\S+\s+` + amount + `\s+(\d+)\s+(` + amount + `)\s+(\d+)%\s+(` + amount + `)\s+(` + amount + `)\s*$`)

	months = []string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}
)

const (
	tpaMinute = "02/01/2006 15:04"
	tpaSecond = "02/01/2006 15:04:05"
)

// ParseTPADetail reads the closings of a detailed report ("Extrato Detalhado TPA"), none when the text isn't one. The
// report lists only what went through Multibanco: national cards, MB WAY, and the foreign cards the terminal took that
// way. For the other brands there is the summary.
//
// loc is the time zone of the times printed, Europe/Lisbon for the bank's (nil: UTC). A row that doesn't read is left
// out: the closing's own total in the summary shows it.
func ParseTPADetail(text string, loc *time.Location) []TPAClosing {
	if loc == nil {
		loc = time.UTC
	}
	var out []TPAClosing
	terminal := ""
	for _, line := range strings.Split(text, "\n") {
		if m := terminalLine.FindStringSubmatch(line); m != nil {
			terminal = strings.TrimLeft(m[1], "0")
			continue
		}
		if m := periodLine.FindStringSubmatch(line); m != nil {
			clock := m[3]
			if clock == "" {
				clock = "00:00:00"
			}
			n, err := strconv.Atoi(m[1])
			at, err2 := time.ParseInLocation(time.DateTime, m[2]+" "+clock, loc)
			if err == nil && err2 == nil {
				out = append(out, TPAClosing{Terminal: terminal, Period: n, At: at})
			}
			continue
		}
		m := operationLine.FindStringSubmatch(line)
		if m == nil || len(out) == 0 {
			continue
		}
		at, err := time.ParseInLocation(tpaMinute, m[2]+" "+m[3], loc)
		v, ok := allCents(m[6:10])
		if err != nil || !ok {
			continue
		}
		last := &out[len(out)-1]
		last.Operations = append(last.Operations, TPAOperation{ID: m[1], At: at, Operation: m[4], Product: m[5],
			AmountCents: v[0], TSCCents: v[1], IFCents: v[2], NetCents: v[3]})
	}
	return out
}

// ParseTPASummary reads a month's summary ("Extrato de TPAs"): each closing once, all the brands together, and the bank's
// charges. It is empty when the text isn't one. loc is as in ParseTPADetail.
func ParseTPASummary(text string, loc *time.Location) TPASummary {
	if loc == nil {
		loc = time.UTC
	}
	var s TPASummary
	if m := monthLine.FindStringSubmatch(text); m != nil {
		i := slices.Index(months, strings.ToLower(m[1]))
		if y, err := strconv.Atoi(m[2]); i >= 0 && err == nil {
			s.Month = time.Date(y, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC)
		}
	}
	seen := map[int]bool{}
	terminal := ""
	for _, m := range summaryLine.FindAllStringSubmatch(text, -1) {
		if m[1] != "" {
			terminal = strings.TrimLeft(m[1], "0")
		}
		at, err := time.ParseInLocation(tpaSecond, m[2]+" "+m[3], loc)
		n, err2 := strconv.Atoi(m[4])
		v, ok := allCents(amounts.FindAllString(m[5], -1))
		if err != nil || err2 != nil || !ok || seen[n] {
			continue
		}
		seen[n] = true
		c := TPASummaryClosing{Terminal: terminal, Period: n, At: at, MultibancoCents: v[0]}
		if len(v) == 5 && m[6] != "" {
			c.TSCCents, c.IFCents, c.OthersCents, c.CreditedCents = v[1], v[2], v[3], v[4]
			c.MultibancoCount, _ = strconv.Atoi(m[6])
			c.OthersCount, _ = strconv.Atoi(m[7])
			c.Complete = true
		}
		s.Closings = append(s.Closings, c)
	}
	for _, m := range feeLine.FindAllStringSubmatch(text, -1) {
		quantity, err := strconv.Atoi(m[2])
		rate, err2 := strconv.Atoi(m[4])
		v, ok := allCents([]string{m[3], m[5], m[6]})
		if err == nil && err2 == nil && ok {
			s.Fees = append(s.Fees, TPAFee{Name: m[1], Quantity: quantity, NetCents: v[0], VATRate: rate, VATCents: v[1], TotalCents: v[2]})
		}
	}
	return s
}

// allCents reads amounts, all of them or none.
func allCents(in []string) ([]int64, bool) {
	out := make([]int64, len(in))
	for i, s := range in {
		c, err := cents(s)
		if err != nil {
			return nil, false
		}
		out[i] = c
	}
	return out, len(out) > 0
}
