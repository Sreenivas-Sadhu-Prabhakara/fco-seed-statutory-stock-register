package stock

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func q(s string) Qty {
	v, err := ParseQty(s)
	if err != nil {
		panic(err)
	}
	return v
}

func rs(s string) Paise {
	v, err := ParsePaise(s)
	if err != nil {
		panic(err)
	}
	return v
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// fixture is a small dual-licensed shop: urea under an O-form, paddy seed
// under a principal certificate, two seed lots with different validity.
type fixture struct {
	r                   *Register
	urea, paddy         string
	oform, principal    string
	ureaLot             string
	seedEarly, seedLate string
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	r := New()
	f := fixture{r: r}
	must(0, r.PutBusiness(Business{Name: "Sri Lakshmi Agro", FertLicenceNo: "FL/2025/17", FertLicenceValidTo: "2027-03-31", SeedLicenceNo: "SL/2024/9", SeedLicenceValidTo: "2026-12-31"}))
	f.urea = must(r.PutProduct(Product{Kind: Fertilizer, Name: "Urea", Grade: "46-0-0", Maker: "Example Fertilizers Ltd", Unit: "bag (45 kg)", Rate: rs("266.50")}))
	f.paddy = must(r.PutProduct(Product{Kind: Seed, Name: "Paddy", Grade: "MTU 1010", Maker: "Example Seeds", Class: "Certified", Unit: "kg", Rate: rs("48")}))
	f.oform = must(r.PutSource(Source{Kind: Fertilizer, Principal: "Example Fertilizers Ltd", CertNo: "OF-123", ValidFrom: "2026-01-01", ValidTo: "2026-12-31", ProductIDs: []string{f.urea}, Endorsed: true}))
	f.principal = must(r.PutSource(Source{Kind: Seed, Principal: "Example Seeds", CertNo: "PC-77", ProductIDs: []string{f.paddy}, Endorsed: true}))

	tx := must(r.Receive(ReceiptInput{
		Txn:    Txn{Date: "2026-06-01", Qty: q("100"), Party: "Example Fertilizers Ltd", DocNo: "INV-1", DocDate: "2026-05-30", Rate: rs("242.00")},
		NewLot: Lot{ProductID: f.urea, LotNo: "U-0601", SourceID: f.oform},
	}))
	f.ureaLot = tx.LotID
	tx = must(r.Receive(ReceiptInput{
		Txn:    Txn{Date: "2026-06-02", Qty: q("500"), Party: "Example Seeds", DocNo: "S-9"},
		NewLot: Lot{ProductID: f.paddy, LotNo: "LATE-1", SourceID: f.principal, TestDate: "2026-04-01", Expiry: "2026-12-31"},
	}))
	f.seedLate = tx.LotID
	tx = must(r.Receive(ReceiptInput{
		Txn:    Txn{Date: "2026-06-03", Qty: q("200"), Party: "Example Seeds", DocNo: "S-10"},
		NewLot: Lot{ProductID: f.paddy, LotNo: "EARLY-1", SourceID: f.principal, TestDate: "2026-01-10", Expiry: "2026-07-31"},
	}))
	f.seedEarly = tx.LotID
	return f
}

func TestQtyAndPaise(t *testing.T) {
	cases := []struct {
		in   string
		want Qty
		err  bool
	}{
		{"12.5", 12500, false},
		{"0.001", 1, false},
		{"1,000", 1000000, false},
		{"", 0, false},
		{"1.2345", 0, true},
		{"-1", 0, true},
		{"abc", 0, true},
		{"1e3", 0, true},
	}
	for _, c := range cases {
		got, err := ParseQty(c.in)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("ParseQty(%q) = %v, %v; want %v, err=%v", c.in, got, err, c.want, c.err)
		}
	}
	if s := q("40.250").String(); s != "40.25" {
		t.Errorf("trim: %s", s)
	}
	if s := rs("266.5").String(); s != "266.50" {
		t.Errorf("paise: %s", s)
	}
	// 3 bags at ₹266.50 = ₹799.50 exactly; 0.333 kg at ₹48 = ₹15.984 → ₹15.98.
	if got := rs("266.50").Times(q("3")); got != rs("799.50") {
		t.Errorf("Times: %s", got)
	}
	if got := rs("48").Times(q("0.333")); got != rs("15.98") {
		t.Errorf("Times rounding: %s", got)
	}
	if got := rs("0.01").Times(q("0.5")); got != 1 {
		t.Errorf("half a paisa rounds up: %d", got)
	}
	var back struct{ A Qty }
	if err := json.Unmarshal([]byte(`{"A":"-2.5"}`), &back); err != nil || back.A != -2500 {
		t.Errorf("json round trip: %v %v", back.A, err)
	}
	if err := json.Unmarshal([]byte(`{"A":7}`), &back); err != nil || back.A != 7000 {
		t.Errorf("json number: %v %v", back.A, err)
	}
}

func TestValidation(t *testing.T) {
	f := newFixture(t)
	r := f.r
	if _, err := r.PutProduct(Product{Kind: "pesticide", Name: "X", Unit: "kg"}); err == nil {
		t.Error("unknown kind accepted")
	}
	if _, err := r.PutProduct(Product{Kind: Seed, Name: "X"}); err == nil {
		t.Error("product with no unit accepted")
	}
	if _, err := r.PutProduct(Product{Kind: Fertilizer, Name: "urea", Grade: "46-0-0", Maker: "Example Fertilizers Ltd", Unit: "Bag (45 kg)"}); err == nil {
		t.Error("duplicate product accepted")
	}
	if _, err := r.PutSource(Source{Kind: Fertilizer, Principal: "P", ProductIDs: []string{f.paddy}}); err == nil {
		t.Error("fertilizer certificate covering seed accepted")
	}
	if _, err := r.PutSource(Source{Kind: Seed, Principal: "P", ValidFrom: "2026-05-01", ValidTo: "2026-04-01"}); err == nil {
		t.Error("backwards certificate accepted")
	}
	if _, err := r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-05", Qty: q("1")}, NewLot: Lot{ProductID: f.urea, LotNo: "u-0601"}}); err == nil {
		t.Error("duplicate lot number accepted")
	}
	if _, err := r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-05", Qty: q("1")}, NewLot: Lot{ProductID: f.urea, LotNo: "X", SourceID: f.principal}}); err == nil {
		t.Error("seed certificate on a fertilizer lot accepted")
	}
	n := len(r.Lots)
	if _, err := r.Receive(ReceiptInput{Txn: Txn{Date: "26-06-05", Qty: q("1")}, NewLot: Lot{ProductID: f.urea, LotNo: "NEW"}}); err == nil {
		t.Error("bad date accepted")
	}
	if len(r.Lots) != n {
		t.Error("a refused receipt left its new lot behind")
	}
	if _, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-06-05", Type: Receipt, LotID: f.ureaLot, Qty: q("1")}}); err == nil {
		t.Error("receipt through Issue accepted")
	}
	if err := r.DeleteProduct(f.urea); err == nil {
		t.Error("deleted a product with stock")
	}
	if err := r.DeleteSource(f.oform); err == nil {
		t.Error("deleted a certificate stock was received under")
	}
	if err := r.PutSettings(Settings{ExpiryWarnDays: 0, CertWarnDays: 30}); err == nil {
		t.Error("zero warning window accepted")
	}
}

func TestNoNegativeStock(t *testing.T) {
	f := newFixture(t)
	r := f.r
	if _, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-06-10", Type: Sale, LotID: f.ureaLot, Qty: q("60"), DocNo: "CM-1", Party: "Ramesh"}}); err != nil {
		t.Fatal(err)
	}
	_, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-06-11", Type: Sale, LotID: f.ureaLot, Qty: q("41"), DocNo: "CM-2"}})
	if err == nil || !strings.Contains(err.Error(), "below nothing") {
		t.Fatalf("oversale: %v", err)
	}
	// A back-dated sale before the receipt cannot be booked either.
	if _, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-05-31", Type: Sale, LotID: f.ureaLot, Qty: q("1")}}); err == nil {
		t.Fatal("sale before the stock arrived accepted")
	}
	// A back-dated sale that fits on its day but starves a later one is refused.
	if _, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-06-05", Type: Sale, LotID: f.ureaLot, Qty: q("41")}}); err == nil {
		t.Fatal("back-dated sale that breaks a later line accepted")
	}
	if got := r.Available(f.ureaLot, "2026-06-05"); got != q("40") {
		t.Fatalf("available back-dated: %s", got)
	}
	// Deleting the receipt would leave the sale with nothing behind it.
	var receiptID string
	for _, tx := range r.Txns {
		if tx.LotID == f.ureaLot && tx.Type == Receipt {
			receiptID = tx.ID
		}
	}
	if err := r.DeleteTxn(receiptID); err == nil {
		t.Fatal("deleted the receipt a sale depends on")
	}
	if len(r.Txns) != 4 {
		t.Fatalf("a refused delete changed the book: %d lines", len(r.Txns))
	}
}

func TestFEFOAllocation(t *testing.T) {
	f := newFixture(t)
	r := f.r
	lines, err := r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-07-01", Type: Sale, Qty: q("250"), DocNo: "CM-5", Party: "Lakshmamma", Place: "Hosahalli", Rate: rs("48")}})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || lines[0].LotID != f.seedEarly || lines[0].Qty != q("200") || lines[1].LotID != f.seedLate || lines[1].Qty != q("50") {
		t.Fatalf("FEFO split wrong: %+v", lines)
	}
	if lines[0].DocNo != "CM-5" || lines[1].Party != "Lakshmamma" {
		t.Fatal("split lines lost the memo details")
	}
	if r.Balance(f.seedEarly, "2026-07-01") != 0 || r.Balance(f.seedLate, "2026-07-01") != q("450") {
		t.Fatal("balances after FEFO wrong")
	}
	// Too much: nothing is written.
	n := len(r.Txns)
	if _, err := r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-07-02", Type: Sale, Qty: q("451")}}); err == nil {
		t.Fatal("over-allocation accepted")
	}
	if len(r.Txns) != n {
		t.Fatal("refused allocation wrote lines")
	}
}

func TestExpiredLotCannotBeSoldButCanBeWrittenOff(t *testing.T) {
	f := newFixture(t)
	r := f.r
	// The last day of sale is still a selling day.
	if _, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-07-31", Type: Sale, LotID: f.seedEarly, Qty: q("10")}}); err != nil {
		t.Fatalf("sale on the last valid day: %v", err)
	}
	_, err := r.Issue(IssueInput{Txn: Txn{Date: "2026-08-01", Type: Sale, LotID: f.seedEarly, Qty: q("10")}})
	if err == nil || !strings.Contains(err.Error(), "last day of sale") {
		t.Fatalf("sale of an expired lot: %v", err)
	}
	// FEFO for a sale skips the expired lot and says so when short.
	lines, err := r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-08-01", Type: Sale, Qty: q("20")}})
	if err != nil || len(lines) != 1 || lines[0].LotID != f.seedLate {
		t.Fatalf("FEFO took expired stock: %+v %v", lines, err)
	}
	_, err = r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-08-01", Type: Sale, Qty: q("481")}})
	if err == nil || !strings.Contains(err.Error(), "190 is past its last day") {
		t.Fatalf("short message should name the expired stock: %v", err)
	}
	// A return to the supplier takes the expired lot first.
	lines, err = r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-08-02", Type: SupplierReturn, Qty: q("190")}})
	if err != nil || len(lines) != 1 || lines[0].LotID != f.seedEarly {
		t.Fatalf("return did not clear expired lot: %+v %v", lines, err)
	}
	// Moving the expiry earlier than a sale already in the book is refused.
	lot, _ := r.Lot(f.seedLate)
	lot.Expiry = "2026-07-15"
	if err := r.PutLot(lot); err == nil {
		t.Fatal("expiry moved before an existing sale")
	}
	if l, _ := r.Lot(f.seedLate); l.Expiry != "2026-12-31" {
		t.Fatal("refused lot edit stuck")
	}
}

func TestRegisterPage(t *testing.T) {
	f := newFixture(t)
	r := f.r
	must(r.Issue(IssueInput{Txn: Txn{Date: "2026-06-10", Type: Sale, LotID: f.ureaLot, Qty: q("30"), Party: "Ramesh", Place: "Kolar", DocNo: "CM-1", Rate: rs("266.50")}}))
	must(r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-12", Type: SalesReturn, LotID: f.ureaLot, Qty: q("2"), Party: "Ramesh"}}))
	must(r.Issue(IssueInput{Txn: Txn{Date: "2026-07-01", Type: Damaged, LotID: f.ureaLot, Qty: q("1"), Remarks: "torn bag"}}))

	page := must(r.RegisterPage(f.urea, "", ""))
	if len(page.Rows) != 4 || page.Opening != 0 || page.Closing != q("71") || page.Received != q("102") || page.Issued != q("31") {
		t.Fatalf("page totals: %+v", page)
	}
	sale := page.Rows[1]
	if sale.Opening != q("100") || sale.Total != q("100") || sale.Out != q("30") || sale.Closing != q("70") || sale.Amount != rs("7995.00") {
		t.Fatalf("sale row: %+v", sale)
	}
	if page.Rows[0].Source != "Example Fertilizers Ltd — OF-123" {
		t.Fatalf("receipt row should cite the O-form: %q", page.Rows[0].Source)
	}
	// Each row's closing is the next row's opening.
	for i := 1; i < len(page.Rows); i++ {
		if page.Rows[i].Opening != page.Rows[i-1].Closing {
			t.Fatalf("row %d does not carry forward", i)
		}
	}
	// A period page carries the balance brought forward.
	july := must(r.RegisterPage(f.urea, "2026-07-01", "2026-07-31"))
	if july.Opening != q("72") || len(july.Rows) != 1 || july.Closing != q("71") {
		t.Fatalf("July page: %+v", july)
	}
	if _, err := r.RegisterPage(f.urea, "2026-07-31", "2026-07-01"); err == nil {
		t.Fatal("backwards period accepted")
	}

	var buf bytes.Buffer
	if err := WritePageCSV(&buf, page); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "2026-06-10,Sale,U-0601") {
		t.Fatalf("csv: %s", buf.String())
	}
}

func TestCSVFormulaGuard(t *testing.T) {
	f := newFixture(t)
	must(f.r.Issue(IssueInput{Txn: Txn{Date: "2026-06-10", Type: Sale, LotID: f.ureaLot, Qty: q("1"), Party: "=HYPERLINK(1)"}}))
	var buf bytes.Buffer
	if err := f.r.WriteBookCSV(&buf); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "'=HYPERLINK") {
		t.Fatal("formula not neutralised")
	}
}

func TestStockPositionAndAbstract(t *testing.T) {
	f := newFixture(t)
	r := f.r
	must(r.Issue(IssueInput{ProductID: f.paddy, Txn: Txn{Date: "2026-07-05", Type: Sale, Qty: q("150"), Rate: rs("48")}}))
	must(r.Issue(IssueInput{Txn: Txn{Date: "2026-07-06", Type: TransferOut, LotID: f.ureaLot, Qty: q("10")}}))

	pos := r.StockPosition("2026-08-01", "")
	if len(pos) != 2 {
		t.Fatalf("positions: %d", len(pos))
	}
	paddy := pos[1] // fertilizer sorts first
	if paddy.Product.ID != f.paddy || paddy.Total != q("550") || paddy.Expired != q("50") || paddy.Saleable != q("500") {
		t.Fatalf("paddy position: %+v", paddy)
	}
	if paddy.Value != rs("24000") {
		t.Fatalf("value counts only saleable stock: %s", paddy.Value)
	}
	if !paddy.Lots[0].Expired || *paddy.Lots[0].DaysToExpiry != -1 {
		t.Fatalf("expired lot first: %+v", paddy.Lots[0])
	}
	if got := r.StockPosition("2026-08-01", Seed); len(got) != 1 {
		t.Fatal("kind filter")
	}

	ab := must(r.MonthlyAbstract("2026-07", ""))
	urea, seed := ab[0], ab[1]
	if urea.Opening != q("100") || urea.OtherOut != q("10") || urea.Closing != q("90") {
		t.Fatalf("urea abstract: %+v", urea)
	}
	if seed.Opening != q("700") || seed.Sold != q("150") || seed.Closing != q("550") || seed.SaleAmt != rs("7200") {
		t.Fatalf("seed abstract: %+v", seed)
	}
	june := must(r.MonthlyAbstract("2026-06", Seed))
	if june[0].Received != q("700") || june[0].Opening != 0 {
		t.Fatalf("june: %+v", june[0])
	}
	if _, err := r.MonthlyAbstract("2026-13", ""); err == nil {
		t.Fatal("bad month accepted")
	}
	if a, b, _ := MonthBounds("2028-02"); a != "2028-02-01" || b != "2028-02-29" {
		t.Fatalf("leap February: %s %s", a, b)
	}
	if _, b, _ := MonthBounds("2026-12"); b != "2026-12-31" {
		t.Fatalf("December: %s", b)
	}
}

func TestVariance(t *testing.T) {
	f := newFixture(t)
	r := f.r
	counts := []Count{{LotID: f.ureaLot, Counted: q("98")}, {LotID: f.seedLate, Counted: q("501")}, {LotID: f.seedEarly, Counted: q("200")}}
	lines := must(r.Variance("2026-06-30", counts))
	if lines[0].Diff != -q("2") {
		t.Fatalf("shortage diff: %s", lines[0].Diff)
	}
	if lines[1].Diff != q("1") || lines[2].Diff != 0 {
		t.Fatalf("diffs: %+v", lines)
	}
	written := must(r.ApplyVariance("2026-06-30", counts, ""))
	if len(written) != 2 || written[0].Type != Shortage || written[1].Type != Excess {
		t.Fatalf("adjustments: %+v", written)
	}
	if r.Balance(f.ureaLot, "2026-06-30") != q("98") || r.Balance(f.seedLate, "2026-06-30") != q("501") {
		t.Fatal("book does not match count after adjusting")
	}
	// All or nothing: a bad lot in the list writes nothing.
	n := len(r.Txns)
	if _, err := r.ApplyVariance("2026-06-30", []Count{{LotID: f.ureaLot, Counted: q("1")}, {LotID: "nope"}}, ""); err == nil || len(r.Txns) != n {
		t.Fatal("partial adjustment written")
	}
}

func TestInspect(t *testing.T) {
	f := newFixture(t)
	r := f.r
	clean := r.Inspect("2026-06-15")
	if clean.Objections != 0 {
		t.Fatalf("clean book has objections: %+v", clean.Findings)
	}

	// A lot bought in with no certificate, a sale with no memo, and the clock
	// moved past the early seed lot's date.
	must(r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-20", Qty: q("5")}, NewLot: Lot{ProductID: f.urea, LotNo: "NOCERT"}}))
	must(r.Issue(IssueInput{Txn: Txn{Date: "2026-06-21", Type: Sale, LotID: f.ureaLot, Qty: q("1")}}))
	got := r.Inspect("2026-08-05")
	codes := map[string]int{}
	for _, fd := range got.Findings {
		codes[fd.Code]++
	}
	for _, want := range []string{"expired-on-hand", "receipt-no-source", "receipt-no-invoice", "sale-no-memo", "sale-no-buyer"} {
		if codes[want] == 0 {
			t.Errorf("missing finding %s in %v", want, codes)
		}
	}
	if got.Findings[0].Severity != Objection {
		t.Error("objections should come first")
	}

	// A receipt dated before the O-form was in force, and a certificate that
	// does not name the product.
	r2 := newFixture(t)
	src := must(r2.r.PutSource(Source{Kind: Fertilizer, Principal: "Other Co", CertNo: "OF-9", ValidFrom: "2026-09-01", ProductIDs: []string{}}))
	dap := must(r2.r.PutProduct(Product{Kind: Fertilizer, Name: "DAP", Unit: "bag (50 kg)"}))
	must(r2.r.Receive(ReceiptInput{Txn: Txn{Date: "2026-08-01", Qty: q("5"), DocNo: "I"}, NewLot: Lot{ProductID: dap, LotNo: "D1", SourceID: src}}))
	must(r2.r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-20", Qty: q("5"), DocNo: "I"}, NewLot: Lot{ProductID: dap, LotNo: "D2", SourceID: r2.oform}}))
	codes = map[string]int{}
	for _, fd := range r2.r.Inspect("2026-12-20").Findings {
		codes[fd.Code]++
	}
	for _, want := range []string{"receipt-source-lapsed", "receipt-not-covered", "source-not-endorsed", "source-expiring", "licence-expiring", "no-rate"} {
		if codes[want] == 0 {
			t.Errorf("missing finding %s in %v", want, codes)
		}
	}
	// Seed licence expired by the new year.
	codes = map[string]int{}
	for _, fd := range r2.r.Inspect("2027-01-02").Findings {
		codes[fd.Code]++
	}
	if codes["licence-expired"] != 1 || codes["source-expired"] == 0 {
		t.Errorf("year-end findings: %v", codes)
	}
	// Entries after the inspection day are not looked at.
	early := r2.r.Inspect("2026-06-01")
	for _, fd := range early.Findings {
		if fd.Code == "receipt-source-lapsed" {
			t.Error("future receipt inspected")
		}
	}
}

func TestDeleteTxnRemovesEmptyLot(t *testing.T) {
	f := newFixture(t)
	tx := must(f.r.Receive(ReceiptInput{Txn: Txn{Date: "2026-06-20", Qty: q("5")}, NewLot: Lot{ProductID: f.urea, LotNo: "TYPO"}}))
	if err := f.r.DeleteTxn(tx.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.r.Lot(tx.LotID); ok {
		t.Fatal("empty lot left behind")
	}
	if err := f.r.DeleteTxn("missing"); err == nil {
		t.Fatal("deleted nothing without complaint")
	}
}

func TestRegisterSurvivesJSON(t *testing.T) {
	f := newFixture(t)
	raw, err := json.Marshal(f.r)
	if err != nil {
		t.Fatal(err)
	}
	back := &Register{}
	if err := json.Unmarshal(raw, back); err != nil {
		t.Fatal(err)
	}
	back.Normalise()
	if back.NextSeq != f.r.NextSeq || back.Balance(f.seedLate, "2026-12-31") != q("500") {
		t.Fatal("register did not survive a round trip")
	}
}
