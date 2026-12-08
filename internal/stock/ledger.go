package stock

import (
	"fmt"
	"sort"
)

// Balance is the lot's stock at the close of the day.
func (r *Register) Balance(lotID, asOf string) Qty {
	var bal Qty
	for _, t := range r.Txns {
		if t.LotID == lotID && t.Date <= asOf {
			bal += signed(t)
		}
	}
	return bal
}

func signed(t Txn) Qty {
	if t.Type.In() {
		return t.Qty
	}
	return -t.Qty
}

// Available is how much can be taken out of the lot on the day without any
// later line in the book going below nothing. For a book written in date order
// it is simply the balance; for a back-dated entry it is less if the stock was
// already spoken for afterwards.
func (r *Register) Available(lotID, day string) Qty {
	var bal Qty
	avail := Qty(-1)
	for _, t := range r.sorted() {
		if t.LotID != lotID {
			continue
		}
		if t.Date > day && avail < 0 {
			avail = bal
		}
		bal += signed(t)
		if avail >= 0 && bal < avail {
			avail = bal
		}
	}
	if avail < 0 || bal < avail {
		avail = bal
	}
	if avail < 0 {
		return 0
	}
	return avail
}

// Allocation is part of an issue drawn on one lot.
type Allocation struct {
	LotID  string `json:"lotId"`
	LotNo  string `json:"lotNo"`
	Expiry string `json:"expiry"`
	Qty    Qty    `json:"qty"`
}

// fefoLots is the product's lots, first to expire first. Lots with no expiry
// printed come after every dated lot, oldest receipt first.
func (r *Register) fefoLots(productID string) []Lot {
	first := map[string]string{}
	for _, t := range r.Txns {
		if f, ok := first[t.LotID]; !ok || t.Date < f {
			first[t.LotID] = t.Date
		}
	}
	var lots []Lot
	for _, l := range r.Lots {
		if l.ProductID == productID {
			lots = append(lots, l)
		}
	}
	sort.SliceStable(lots, func(i, j int) bool {
		a, b := lots[i], lots[j]
		if (a.Expiry == "") != (b.Expiry == "") {
			return a.Expiry != ""
		}
		if a.Expiry != b.Expiry {
			return a.Expiry < b.Expiry
		}
		if first[a.ID] != first[b.ID] {
			return first[a.ID] < first[b.ID]
		}
		return a.LotNo < b.LotNo
	})
	return lots
}

// AllocateFEFO splits a quantity across the product's lots, earliest expiry
// first. A sale skips lots already past their last day of sale; a write-off
// or return takes them first, which is where expired stock should go.
func (r *Register) AllocateFEFO(productID, day string, qty Qty, forSale bool) ([]Allocation, error) {
	p, ok := r.Product(productID)
	if !ok {
		return nil, fmt.Errorf("choose the product")
	}
	if qty <= 0 {
		return nil, fmt.Errorf("the quantity must be more than nothing")
	}
	var out []Allocation
	left := qty
	var expiredHeld Qty
	for _, l := range r.fefoLots(productID) {
		avail := r.Available(l.ID, day)
		if avail <= 0 {
			continue
		}
		if forSale && l.ExpiredOn(day) {
			expiredHeld += avail
			continue
		}
		take := min(avail, left)
		out = append(out, Allocation{LotID: l.ID, LotNo: l.LotNo, Expiry: l.Expiry, Qty: take})
		left -= take
		if left == 0 {
			return out, nil
		}
	}
	msg := fmt.Sprintf("only %s %s of %s is available to issue on %s", (qty - left).String(), p.Unit, p.Title(), day)
	if expiredHeld > 0 {
		msg += fmt.Sprintf("; another %s is past its last day of sale and cannot be sold", expiredHeld.String())
	}
	return nil, fmt.Errorf("%s", msg)
}

// ---------- the register page ----------

// Row is one line of the printed register, in the columns of a paper stock
// book: opening, received, total, issued, closing.
type Row struct {
	TxnID      string  `json:"txnId"`
	Date       string  `json:"date"`
	Type       TxnType `json:"type"`
	TypeLabel  string  `json:"typeLabel"`
	LotNo      string  `json:"lotNo"`
	Expiry     string  `json:"expiry"`
	Source     string  `json:"source"`
	Party      string  `json:"party"`
	Place      string  `json:"place"`
	DocNo      string  `json:"docNo"`
	DocDate    string  `json:"docDate"`
	Opening    Qty     `json:"opening"`
	In         Qty     `json:"in"`
	Total      Qty     `json:"total"`
	Out        Qty     `json:"out"`
	Closing    Qty     `json:"closing"`
	LotClosing Qty     `json:"lotClosing"`
	Rate       Paise   `json:"rate"`
	Amount     Paise   `json:"amount"`
	Remarks    string  `json:"remarks"`
}

// Page is the register for one product over a period.
type Page struct {
	Product  Product `json:"product"`
	From     string  `json:"from"`
	To       string  `json:"to"`
	Opening  Qty     `json:"opening"`
	Received Qty     `json:"received"`
	Issued   Qty     `json:"issued"`
	Closing  Qty     `json:"closing"`
	Rows     []Row   `json:"rows"`
}

// sourceLabel is the certificate a lot came under, as the register cites it.
func (r *Register) sourceLabel(lot Lot) string {
	s, ok := r.Source(lot.SourceID)
	if !ok {
		return ""
	}
	if s.CertNo == "" {
		return s.Principal
	}
	return s.Principal + " — " + s.CertNo
}

// RegisterPage builds the register for one product between two dates, both
// inclusive. Either may be empty for "from the start" or "to the end".
func (r *Register) RegisterPage(productID, from, to string) (Page, error) {
	p, ok := r.Product(productID)
	if !ok {
		return Page{}, fmt.Errorf("no product %s", productID)
	}
	if from != "" && to != "" && to < from {
		return Page{}, fmt.Errorf("the period ends before it starts")
	}
	page := Page{Product: p, From: from, To: to, Rows: []Row{}}
	lots := map[string]Lot{}
	for _, l := range r.Lots {
		if l.ProductID == productID {
			lots[l.ID] = l
		}
	}
	var bal Qty
	lotBal := map[string]Qty{}
	for _, t := range r.sorted() {
		lot, mine := lots[t.LotID]
		if !mine {
			continue
		}
		if to != "" && t.Date > to {
			break
		}
		if from != "" && t.Date < from {
			bal += signed(t)
			lotBal[t.LotID] += signed(t)
			continue
		}
		row := Row{
			TxnID: t.ID, Date: t.Date, Type: t.Type, TypeLabel: t.Type.Label(),
			LotNo: lot.LotNo, Expiry: lot.Expiry,
			Party: t.Party, Place: t.Place, DocNo: t.DocNo, DocDate: t.DocDate,
			Opening: bal, Rate: t.Rate, Amount: t.Rate.Times(t.Qty), Remarks: t.Remarks,
		}
		if t.Type == Receipt {
			row.Source = r.sourceLabel(lot)
		}
		if t.Type.In() {
			row.In = t.Qty
			page.Received += t.Qty
		} else {
			row.Out = t.Qty
			page.Issued += t.Qty
		}
		row.Total = bal + row.In
		bal = row.Total - row.Out
		lotBal[t.LotID] += signed(t)
		row.Closing = bal
		row.LotClosing = lotBal[t.LotID]
		page.Rows = append(page.Rows, row)
	}
	page.Closing = bal
	page.Opening = bal - page.Received + page.Issued
	return page, nil
}

// ---------- stock position ----------

// LotStock is one lot with stock on hand.
type LotStock struct {
	Lot          Lot    `json:"lot"`
	Source       string `json:"source"`
	Qty          Qty    `json:"qty"`
	Expired      bool   `json:"expired"`
	DaysToExpiry *int   `json:"daysToExpiry"`
}

// ProductStock is one product's position on a day.
type ProductStock struct {
	Product  Product    `json:"product"`
	Total    Qty        `json:"total"`
	Saleable Qty        `json:"saleable"`
	Expired  Qty        `json:"expired"`
	Value    Paise      `json:"value"`
	Lots     []LotStock `json:"lots"`
}

// StockPosition is every product of the kind (or both, if kind is empty) with
// its lots on hand at the close of the day — the stock board.
func (r *Register) StockPosition(asOf string, kind Kind) []ProductStock {
	out := []ProductStock{}
	for _, p := range r.Products {
		if kind != "" && p.Kind != kind {
			continue
		}
		ps := ProductStock{Product: p, Lots: []LotStock{}}
		for _, l := range r.fefoLots(p.ID) {
			q := r.Balance(l.ID, asOf)
			if q == 0 {
				continue
			}
			ls := LotStock{Lot: l, Source: r.sourceLabel(l), Qty: q, Expired: l.ExpiredOn(asOf)}
			if l.Expiry != "" {
				d := DaysBetween(asOf, l.Expiry)
				ls.DaysToExpiry = &d
			}
			ps.Total += q
			if ls.Expired {
				ps.Expired += q
			} else {
				ps.Saleable += q
			}
			ps.Lots = append(ps.Lots, ls)
		}
		ps.Value = p.Rate.Times(ps.Saleable)
		out = append(out, ps)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Product.Kind != out[j].Product.Kind {
			return out[i].Product.Kind < out[j].Product.Kind
		}
		return out[i].Product.Title() < out[j].Product.Title()
	})
	return out
}

// ---------- monthly abstract ----------

// AbstractLine is one product's month.
type AbstractLine struct {
	Product  Product `json:"product"`
	Opening  Qty     `json:"opening"`
	Received Qty     `json:"received"`
	OtherIn  Qty     `json:"otherIn"`
	Sold     Qty     `json:"sold"`
	OtherOut Qty     `json:"otherOut"`
	Closing  Qty     `json:"closing"`
	SaleAmt  Paise   `json:"saleAmount"`
}

// MonthBounds turns "2026-07" into its first and last day.
func MonthBounds(month string) (string, string, error) {
	first := month + "-01"
	if len(month) != 7 || CheckDate("month", first) != nil {
		return "", "", fmt.Errorf("month %q: use YYYY-MM", month)
	}
	return first, AddDays(AddDays(first, 32)[:8]+"01", -1), nil
}

// MonthlyAbstract sums each product's movements in a month: the figures a
// monthly stock statement asks for.
func (r *Register) MonthlyAbstract(month string, kind Kind) ([]AbstractLine, error) {
	from, to, err := MonthBounds(month)
	if err != nil {
		return nil, err
	}
	lotProduct := map[string]string{}
	for _, l := range r.Lots {
		lotProduct[l.ID] = l.ProductID
	}
	lines := map[string]*AbstractLine{}
	var order []string
	for _, p := range r.Products {
		if kind != "" && p.Kind != kind {
			continue
		}
		lines[p.ID] = &AbstractLine{Product: p}
		order = append(order, p.ID)
	}
	for _, t := range r.Txns {
		a := lines[lotProduct[t.LotID]]
		if a == nil || t.Date > to {
			continue
		}
		if t.Date < from {
			a.Opening += signed(t)
			continue
		}
		switch {
		case t.Type == Receipt:
			a.Received += t.Qty
		case t.Type.In():
			a.OtherIn += t.Qty
		case t.Type == Sale:
			a.Sold += t.Qty
			a.SaleAmt += t.Rate.Times(t.Qty)
		default:
			a.OtherOut += t.Qty
		}
	}
	out := []AbstractLine{}
	for _, id := range order {
		a := lines[id]
		a.Closing = a.Opening + a.Received + a.OtherIn - a.Sold - a.OtherOut
		out = append(out, *a)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Product.Kind != out[j].Product.Kind {
			return out[i].Product.Kind < out[j].Product.Kind
		}
		return out[i].Product.Title() < out[j].Product.Title()
	})
	return out, nil
}

// ---------- physical verification ----------

// Count is a physical count of one lot.
type Count struct {
	LotID   string `json:"lotId"`
	Counted Qty    `json:"counted"`
}

// VarianceLine compares the book with the count.
type VarianceLine struct {
	LotID   string `json:"lotId"`
	LotNo   string `json:"lotNo"`
	Product string `json:"product"`
	Book    Qty    `json:"book"`
	Counted Qty    `json:"counted"`
	Diff    Qty    `json:"diff"` // counted minus book: positive is excess
}

// Variance compares counts with the book at the close of the day. Only lots
// that were counted are compared.
func (r *Register) Variance(asOf string, counts []Count) ([]VarianceLine, error) {
	if err := CheckDate("verification date", asOf); err != nil || asOf == "" {
		return nil, fmt.Errorf("give the verification date")
	}
	out := []VarianceLine{}
	for _, c := range counts {
		l, ok := r.Lot(c.LotID)
		if !ok {
			return nil, fmt.Errorf("no lot %s", c.LotID)
		}
		if c.Counted < 0 {
			return nil, fmt.Errorf("lot %s: a count cannot be negative", l.LotNo)
		}
		p, _ := r.Product(l.ProductID)
		book := r.Balance(l.ID, asOf)
		out = append(out, VarianceLine{LotID: l.ID, LotNo: l.LotNo, Product: p.Title(), Book: book, Counted: c.Counted, Diff: c.Counted - book})
	}
	return out, nil
}

// ApplyVariance books each difference as an excess or a shortage on the day,
// all or nothing.
func (r *Register) ApplyVariance(asOf string, counts []Count, remarks string) ([]Txn, error) {
	lines, err := r.Variance(asOf, counts)
	if err != nil {
		return nil, err
	}
	if remarks == "" {
		remarks = "Physical verification"
	}
	savedTxns, savedLots, savedSeq := append([]Txn(nil), r.Txns...), append([]Lot(nil), r.Lots...), r.NextSeq
	var written []Txn
	for _, v := range lines {
		if v.Diff == 0 {
			continue
		}
		var got []Txn
		if v.Diff > 0 {
			var t Txn
			t, err = r.Receive(ReceiptInput{Txn: Txn{Date: asOf, Type: Excess, LotID: v.LotID, Qty: v.Diff, Remarks: remarks}})
			got = []Txn{t}
		} else {
			got, err = r.Issue(IssueInput{Txn: Txn{Date: asOf, Type: Shortage, LotID: v.LotID, Qty: -v.Diff, Remarks: remarks}})
		}
		if err != nil {
			r.Txns, r.Lots, r.NextSeq = savedTxns, savedLots, savedSeq
			return nil, err
		}
		written = append(written, got...)
	}
	return written, nil
}
