// Package stock is the dealer's statutory stock register for fertilizers and
// seeds: products, the source certificates they are bought under, the lots
// (batches) that come in, and every movement of stock in and out of those lots.
//
// It is pure: no files, no clock, no network. The caller passes "today" in.
package stock

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

// Kind separates the two registers a dual-licensed shop keeps. They are kept
// under different instruments and an inspector of one will not want the other.
type Kind string

const (
	Fertilizer Kind = "fertilizer"
	Seed       Kind = "seed"
)

func (k Kind) valid() bool { return k == Fertilizer || k == Seed }

// Label is the register heading for the kind.
func (k Kind) Label() string {
	if k == Seed {
		return "Seed"
	}
	return "Fertilizer"
}

// TxnType is what happened to the stock. The direction is fixed by the type,
// so a quantity is always written as a positive number, as in a paper book.
type TxnType string

const (
	Receipt        TxnType = "receipt"         // bought in against an invoice
	SalesReturn    TxnType = "sales-return"    // a farmer brought it back
	Excess         TxnType = "excess"          // found on physical verification
	Sale           TxnType = "sale"            // sold against a cash or credit memo
	SupplierReturn TxnType = "supplier-return" // sent back to the supplier
	TransferOut    TxnType = "transfer-out"    // to another godown or dealer
	Damaged        TxnType = "damaged"         // written off: damaged or expired, destroyed
	Shortage       TxnType = "shortage"        // missing on physical verification
)

// AllTxnTypes lists the types in the order the interface offers them.
func AllTxnTypes() []TxnType {
	return []TxnType{Receipt, SalesReturn, Excess, Sale, SupplierReturn, TransferOut, Damaged, Shortage}
}

// In reports whether the type adds to stock.
func (t TxnType) In() bool { return t == Receipt || t == SalesReturn || t == Excess }

func (t TxnType) valid() bool {
	for _, v := range AllTxnTypes() {
		if v == t {
			return true
		}
	}
	return false
}

// Label is the wording the printed register uses.
func (t TxnType) Label() string {
	switch t {
	case Receipt:
		return "Receipt"
	case SalesReturn:
		return "Sales return"
	case Excess:
		return "Excess on verification"
	case Sale:
		return "Sale"
	case SupplierReturn:
		return "Return to supplier"
	case TransferOut:
		return "Transfer out"
	case Damaged:
		return "Damaged / written off"
	case Shortage:
		return "Shortage on verification"
	}
	return string(t)
}

// Business is the dealer, as the register's title page needs them.
type Business struct {
	Name    string `json:"name"`
	Address string `json:"address"`
	// The authorisation numbers and their validity. Empty means not held.
	FertLicenceNo      string `json:"fertLicenceNo"`
	FertLicenceValidTo string `json:"fertLicenceValidTo"`
	SeedLicenceNo      string `json:"seedLicenceNo"`
	SeedLicenceValidTo string `json:"seedLicenceValidTo"`
}

// Settings are the owner's thresholds. Defaults are this tool's convention.
type Settings struct {
	ExpiryWarnDays int `json:"expiryWarnDays"`
	CertWarnDays   int `json:"certWarnDays"`
}

// Default warning windows — a convention of this tool, not of any rule.
const (
	DefaultExpiryWarnDays = 30
	DefaultCertWarnDays   = 30
	MaxWarnDays           = 365
)

// Product is one line of the register: a fertilizer grade from one maker, or a
// seed variety of one class.
type Product struct {
	ID   string `json:"id"`
	Kind Kind   `json:"kind"`
	// Name is the fertilizer or the crop: "Urea", "DAP", "Paddy".
	Name string `json:"name"`
	// Grade is the fertilizer grade or the seed variety: "46-0-0", "MTU 1010".
	Grade string `json:"grade"`
	// Maker is the manufacturer, importer or seed producer.
	Maker string `json:"maker"`
	// Class is the seed class as printed on the tag: certified, truthfully
	// labelled, foundation. Free text; fertilizers leave it empty.
	Class string `json:"class"`
	// Unit is what one quantity means: "bag (45 kg)", "kg", "packet (1 kg)".
	Unit string `json:"unit"`
	// Rate is the selling price per unit shown on the price board.
	Rate Paise `json:"rate"`
}

// Title is how the product is named on a register page.
func (p Product) Title() string {
	parts := []string{p.Name}
	if p.Grade != "" {
		parts = append(parts, p.Grade)
	}
	t := strings.Join(parts, " · ")
	if p.Maker != "" {
		t += " (" + p.Maker + ")"
	}
	return t
}

// Source is a certificate that lets the dealer sell a principal's goods: the
// O-form (certificate of source) for fertilizer, or the principal certificate
// for seed.
type Source struct {
	ID        string `json:"id"`
	Kind      Kind   `json:"kind"`
	Principal string `json:"principal"`
	CertNo    string `json:"certNo"`
	ValidFrom string `json:"validFrom"`
	// ValidTo empty means no expiry is written on the certificate.
	ValidTo string `json:"validTo"`
	// ProductIDs are the products the certificate names. Empty means the
	// owner has not recorded them, which the inspection check reports.
	ProductIDs []string `json:"productIds"`
	// Endorsed records that the certificate has been entered on the dealer's
	// own registration or licence.
	Endorsed bool   `json:"endorsed"`
	Notes    string `json:"notes"`
}

// Covers reports whether the certificate names the product.
func (s Source) Covers(productID string) bool {
	for _, id := range s.ProductIDs {
		if id == productID {
			return true
		}
	}
	return false
}

// ValidOn reports whether the certificate was in force on the day.
func (s Source) ValidOn(day string) bool {
	if s.ValidFrom != "" && day < s.ValidFrom {
		return false
	}
	return s.ValidTo == "" || day <= s.ValidTo
}

// Lot is one batch or seed lot of one product, as printed on the bag or tag.
type Lot struct {
	ID        string `json:"id"`
	ProductID string `json:"productId"`
	LotNo     string `json:"lotNo"`
	SourceID  string `json:"sourceId"`
	MfgDate   string `json:"mfgDate"`
	// TestDate is the seed lot's date of test from the tag.
	TestDate string `json:"testDate"`
	// Expiry is the last day the lot may be sold: "valid up to" on a seed tag,
	// or the expiry on a bag that carries one. Empty means none printed.
	Expiry string `json:"expiry"`
	Notes  string `json:"notes"`
}

// ExpiredOn reports whether the lot is past its last day of sale.
func (l Lot) ExpiredOn(day string) bool { return l.Expiry != "" && day > l.Expiry }

// Txn is one line of the book.
type Txn struct {
	ID    string  `json:"id"`
	Seq   int     `json:"seq"`
	Date  string  `json:"date"`
	Type  TxnType `json:"type"`
	LotID string  `json:"lotId"`
	Qty   Qty     `json:"qty"`
	// Party is who it came from or went to: supplier, farmer, godown.
	Party string `json:"party"`
	// Place is the purchaser's village or address.
	Place string `json:"place"`
	// DocNo and DocDate are the supplier invoice for a receipt, the cash or
	// credit memo for a sale, the challan for a transfer.
	DocNo   string `json:"docNo"`
	DocDate string `json:"docDate"`
	Rate    Paise  `json:"rate"`
	Remarks string `json:"remarks"`
}

// Register is everything the dealer keeps.
type Register struct {
	Business Business  `json:"business"`
	Settings Settings  `json:"settings"`
	Products []Product `json:"products"`
	Sources  []Source  `json:"sources"`
	Lots     []Lot     `json:"lots"`
	Txns     []Txn     `json:"txns"`
	NextSeq  int       `json:"nextSeq"`
}

// New is an empty register with the default settings.
func New() *Register {
	r := &Register{}
	r.Normalise()
	return r
}

// Normalise fills defaults and nil slices after a load.
func (r *Register) Normalise() {
	if r.Settings.ExpiryWarnDays <= 0 {
		r.Settings.ExpiryWarnDays = DefaultExpiryWarnDays
	}
	if r.Settings.CertWarnDays <= 0 {
		r.Settings.CertWarnDays = DefaultCertWarnDays
	}
	if r.Products == nil {
		r.Products = []Product{}
	}
	if r.Sources == nil {
		r.Sources = []Source{}
	}
	if r.Lots == nil {
		r.Lots = []Lot{}
	}
	if r.Txns == nil {
		r.Txns = []Txn{}
	}
	for _, t := range r.Txns {
		if t.Seq >= r.NextSeq {
			r.NextSeq = t.Seq + 1
		}
	}
}

// NewID is a short random identifier.
func NewID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return hex.EncodeToString(b)
}

// ---------- dates ----------

// CheckDate accepts an ISO date or nothing.
func CheckDate(field, s string) error {
	if s == "" {
		return nil
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return fmt.Errorf("%s: %q is not a date (use YYYY-MM-DD)", field, s)
	}
	if t.Year() < 1990 || t.Year() > 2100 {
		return fmt.Errorf("%s: the year %d looks like a typing slip", field, t.Year())
	}
	return nil
}

// AddDays moves an ISO date by n days. The input must be valid.
func AddDays(day string, n int) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return day
	}
	return t.AddDate(0, 0, n).Format(time.DateOnly)
}

// DaysBetween is to minus from, in whole days.
func DaysBetween(from, to string) int {
	a, err1 := time.Parse(time.DateOnly, from)
	b, err2 := time.Parse(time.DateOnly, to)
	if err1 != nil || err2 != nil {
		return 0
	}
	return int(b.Sub(a).Hours() / 24)
}

// ---------- lookups ----------

func (r *Register) Product(id string) (Product, bool) {
	for _, p := range r.Products {
		if p.ID == id {
			return p, true
		}
	}
	return Product{}, false
}

func (r *Register) Source(id string) (Source, bool) {
	for _, s := range r.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

func (r *Register) Lot(id string) (Lot, bool) {
	for _, l := range r.Lots {
		if l.ID == id {
			return l, true
		}
	}
	return Lot{}, false
}

// ---------- edits ----------

func trimAll(ps ...*string) {
	for _, p := range ps {
		*p = strings.TrimSpace(*p)
	}
}

// PutBusiness replaces the dealer details.
func (r *Register) PutBusiness(b Business) error {
	trimAll(&b.Name, &b.Address, &b.FertLicenceNo, &b.FertLicenceValidTo, &b.SeedLicenceNo, &b.SeedLicenceValidTo)
	if err := CheckDate("fertilizer licence valid to", b.FertLicenceValidTo); err != nil {
		return err
	}
	if err := CheckDate("seed licence valid to", b.SeedLicenceValidTo); err != nil {
		return err
	}
	r.Business = b
	return nil
}

// PutSettings replaces the warning windows.
func (r *Register) PutSettings(s Settings) error {
	if s.ExpiryWarnDays < 1 || s.ExpiryWarnDays > MaxWarnDays || s.CertWarnDays < 1 || s.CertWarnDays > MaxWarnDays {
		return fmt.Errorf("warning windows must be between 1 and %d days", MaxWarnDays)
	}
	r.Settings = s
	return nil
}

// PutProduct adds a product (empty ID) or replaces one. It returns the ID.
func (r *Register) PutProduct(p Product) (string, error) {
	trimAll(&p.Name, &p.Grade, &p.Maker, &p.Class, &p.Unit)
	if !p.Kind.valid() {
		return "", fmt.Errorf("kind must be fertilizer or seed")
	}
	if p.Name == "" {
		return "", fmt.Errorf("give the product a name")
	}
	if p.Unit == "" {
		return "", fmt.Errorf("give the unit the register counts in, such as bag (45 kg) or kg")
	}
	if p.Rate < 0 {
		return "", fmt.Errorf("rate cannot be negative")
	}
	for _, other := range r.Products {
		if other.ID != p.ID && other.Kind == p.Kind && strings.EqualFold(other.Title(), p.Title()) && strings.EqualFold(other.Unit, p.Unit) {
			return "", fmt.Errorf("%s is already in the register", p.Title())
		}
	}
	if p.ID == "" {
		p.ID = NewID()
		r.Products = append(r.Products, p)
		return p.ID, nil
	}
	for i := range r.Products {
		if r.Products[i].ID == p.ID {
			if r.Products[i].Kind != p.Kind && r.productHasLots(p.ID) {
				return "", fmt.Errorf("this product already has stock; its kind cannot change")
			}
			r.Products[i] = p
			return p.ID, nil
		}
	}
	return "", fmt.Errorf("no product %s", p.ID)
}

func (r *Register) productHasLots(id string) bool {
	for _, l := range r.Lots {
		if l.ProductID == id {
			return true
		}
	}
	return false
}

// DeleteProduct removes a product that has never had stock.
func (r *Register) DeleteProduct(id string) error {
	if r.productHasLots(id) {
		return fmt.Errorf("this product has lots in the book; a statutory register keeps them")
	}
	for i := range r.Products {
		if r.Products[i].ID == id {
			r.Products = append(r.Products[:i], r.Products[i+1:]...)
			for j := range r.Sources {
				r.Sources[j].ProductIDs = without(r.Sources[j].ProductIDs, id)
			}
			return nil
		}
	}
	return fmt.Errorf("no product %s", id)
}

func without(ids []string, id string) []string {
	out := ids[:0:0]
	for _, v := range ids {
		if v != id {
			out = append(out, v)
		}
	}
	return out
}

// PutSource adds or replaces a source certificate.
func (r *Register) PutSource(s Source) (string, error) {
	trimAll(&s.Principal, &s.CertNo, &s.ValidFrom, &s.ValidTo, &s.Notes)
	if !s.Kind.valid() {
		return "", fmt.Errorf("kind must be fertilizer or seed")
	}
	if s.Principal == "" {
		return "", fmt.Errorf("name the principal: the manufacturer, importer or producer")
	}
	if err := CheckDate("valid from", s.ValidFrom); err != nil {
		return "", err
	}
	if err := CheckDate("valid to", s.ValidTo); err != nil {
		return "", err
	}
	if s.ValidFrom != "" && s.ValidTo != "" && s.ValidTo < s.ValidFrom {
		return "", fmt.Errorf("the certificate ends before it starts")
	}
	if s.ProductIDs == nil {
		s.ProductIDs = []string{}
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range s.ProductIDs {
		p, ok := r.Product(id)
		if !ok {
			return "", fmt.Errorf("no product %s", id)
		}
		if p.Kind != s.Kind {
			return "", fmt.Errorf("%s is a %s; this is a %s certificate", p.Title(), p.Kind, s.Kind)
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	s.ProductIDs = ids
	if s.ID == "" {
		s.ID = NewID()
		r.Sources = append(r.Sources, s)
		return s.ID, nil
	}
	for i := range r.Sources {
		if r.Sources[i].ID == s.ID {
			r.Sources[i] = s
			return s.ID, nil
		}
	}
	return "", fmt.Errorf("no source %s", s.ID)
}

// DeleteSource removes a certificate no lot was received under.
func (r *Register) DeleteSource(id string) error {
	for _, l := range r.Lots {
		if l.SourceID == id {
			return fmt.Errorf("lot %s was received under this certificate; keep it on record", l.LotNo)
		}
	}
	for i := range r.Sources {
		if r.Sources[i].ID == id {
			r.Sources = append(r.Sources[:i], r.Sources[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("no source %s", id)
}

func (r *Register) checkLot(l Lot) error {
	if err := CheckDate("manufacture date", l.MfgDate); err != nil {
		return err
	}
	if err := CheckDate("date of test", l.TestDate); err != nil {
		return err
	}
	if err := CheckDate("expiry / valid up to", l.Expiry); err != nil {
		return err
	}
	if l.MfgDate != "" && l.Expiry != "" && l.Expiry < l.MfgDate {
		return fmt.Errorf("lot %s expires before it was made", l.LotNo)
	}
	p, ok := r.Product(l.ProductID)
	if !ok {
		return fmt.Errorf("choose the product")
	}
	if l.LotNo == "" {
		return fmt.Errorf("give the batch or lot number printed on the bag or tag")
	}
	if l.SourceID != "" {
		s, ok := r.Source(l.SourceID)
		if !ok {
			return fmt.Errorf("no source certificate %s", l.SourceID)
		}
		if s.Kind != p.Kind {
			return fmt.Errorf("a %s certificate cannot cover %s", s.Kind, p.Title())
		}
	}
	for _, other := range r.Lots {
		if other.ID != l.ID && other.ProductID == l.ProductID && strings.EqualFold(other.LotNo, l.LotNo) {
			return fmt.Errorf("lot %s of %s is already in the register; add the receipt to it", l.LotNo, p.Title())
		}
	}
	return nil
}

// PutLot edits an existing lot's details. Lots are created by a receipt.
func (r *Register) PutLot(l Lot) error {
	trimAll(&l.LotNo, &l.MfgDate, &l.TestDate, &l.Expiry, &l.Notes)
	for i := range r.Lots {
		if r.Lots[i].ID == l.ID {
			if r.Lots[i].ProductID != l.ProductID {
				return fmt.Errorf("a lot cannot move to another product")
			}
			if err := r.checkLot(l); err != nil {
				return err
			}
			// A new expiry can make earlier sales sales of expired stock.
			old := r.Lots[i]
			r.Lots[i] = l
			if err := r.replayLot(l.ID); err != nil {
				r.Lots[i] = old
				return err
			}
			return nil
		}
	}
	return fmt.Errorf("no lot %s", l.ID)
}

// ---------- the book ----------

// sorted returns the transactions in book order: by date, then by entry.
func (r *Register) sorted() []Txn {
	out := append([]Txn(nil), r.Txns...)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Date != out[j].Date {
			return out[i].Date < out[j].Date
		}
		return out[i].Seq < out[j].Seq
	})
	return out
}

// replayLot walks one lot's movements in book order and refuses a book in
// which it goes below nothing or is sold after its last day of sale.
func (r *Register) replayLot(lotID string) error {
	lot, _ := r.Lot(lotID)
	var bal Qty
	for _, t := range r.sorted() {
		if t.LotID != lotID {
			continue
		}
		if t.Type.In() {
			bal += t.Qty
			continue
		}
		if t.Type == Sale && lot.ExpiredOn(t.Date) {
			return fmt.Errorf("lot %s is past its last day of sale (%s) on %s; it may be written off or returned, not sold", lot.LotNo, lot.Expiry, t.Date)
		}
		bal -= t.Qty
		if bal < 0 {
			return fmt.Errorf("lot %s would go %s below nothing on %s", lot.LotNo, (-bal).String(), t.Date)
		}
	}
	return nil
}

func (r *Register) checkTxn(t *Txn) error {
	trimAll(&t.Date, &t.Party, &t.Place, &t.DocNo, &t.DocDate, &t.Remarks)
	if !t.Type.valid() {
		return fmt.Errorf("%q is not a movement type", t.Type)
	}
	if t.Date == "" {
		return fmt.Errorf("give the date")
	}
	if err := CheckDate("date", t.Date); err != nil {
		return err
	}
	if err := CheckDate("document date", t.DocDate); err != nil {
		return err
	}
	if t.Qty <= 0 {
		return fmt.Errorf("the quantity must be more than nothing")
	}
	if t.Rate < 0 {
		return fmt.Errorf("rate cannot be negative")
	}
	if _, ok := r.Lot(t.LotID); !ok {
		return fmt.Errorf("choose the lot")
	}
	return nil
}

// ReceiptInput is a receipt against either an existing lot or a new one.
type ReceiptInput struct {
	Txn Txn `json:"txn"`
	// NewLot is used when Txn.LotID is empty.
	NewLot Lot `json:"newLot"`
}

// Receive books stock in. A receipt into a lot number not seen before opens
// the lot. It returns the transaction.
func (r *Register) Receive(in ReceiptInput) (Txn, error) {
	t := in.Txn
	if t.Type == "" {
		t.Type = Receipt
	}
	if !t.Type.In() {
		return Txn{}, fmt.Errorf("%s takes stock out; use an issue", t.Type.Label())
	}
	created := false
	if t.LotID == "" {
		l := in.NewLot
		trimAll(&l.LotNo, &l.MfgDate, &l.TestDate, &l.Expiry, &l.Notes)
		l.ID = NewID()
		if err := r.checkLot(l); err != nil {
			return Txn{}, err
		}
		r.Lots = append(r.Lots, l)
		t.LotID = l.ID
		created = true
	}
	if err := r.checkTxn(&t); err != nil {
		if created {
			r.Lots = r.Lots[:len(r.Lots)-1]
		}
		return Txn{}, err
	}
	t.ID = NewID()
	t.Seq = r.NextSeq
	r.NextSeq++
	r.Txns = append(r.Txns, t)
	return t, nil
}

// IssueInput takes stock out of a product. With LotID empty the quantity is
// drawn from the lots in first-expiry-first-out order.
type IssueInput struct {
	ProductID string `json:"productId"`
	Txn       Txn    `json:"txn"`
}

// Issue books stock out and returns the lines written — more than one when an
// unpinned sale draws on several lots.
func (r *Register) Issue(in IssueInput) ([]Txn, error) {
	t := in.Txn
	if t.Type.In() {
		return nil, fmt.Errorf("%s brings stock in; use a receipt", t.Type.Label())
	}
	var lines []Txn
	if t.LotID != "" {
		lines = []Txn{t}
	} else {
		if t.Type == "" {
			return nil, fmt.Errorf("choose the movement type")
		}
		if err := CheckDate("date", t.Date); err != nil || t.Date == "" {
			return nil, fmt.Errorf("give the date")
		}
		plan, err := r.AllocateFEFO(in.ProductID, t.Date, t.Qty, t.Type == Sale)
		if err != nil {
			return nil, err
		}
		for _, a := range plan {
			line := t
			line.LotID, line.Qty = a.LotID, a.Qty
			lines = append(lines, line)
		}
	}
	before := len(r.Txns)
	for i := range lines {
		if err := r.checkTxn(&lines[i]); err != nil {
			r.Txns = r.Txns[:before]
			return nil, err
		}
		lines[i].ID = NewID()
		lines[i].Seq = r.NextSeq + i
		r.Txns = append(r.Txns, lines[i])
	}
	for _, l := range lines {
		if err := r.replayLot(l.LotID); err != nil {
			r.Txns = r.Txns[:before]
			return nil, err
		}
	}
	r.NextSeq += len(lines)
	return lines, nil
}

// DeleteTxn removes a line, refusing if the book would no longer balance.
func (r *Register) DeleteTxn(id string) error {
	for i, t := range r.Txns {
		if t.ID != id {
			continue
		}
		old := append([]Txn(nil), r.Txns...)
		r.Txns = append(r.Txns[:i:i], r.Txns[i+1:]...)
		if err := r.replayLot(t.LotID); err != nil {
			r.Txns = old
			return fmt.Errorf("cannot remove this line: %w", err)
		}
		// A lot whose only receipt is gone leaves the book with it.
		used := false
		for _, other := range r.Txns {
			if other.LotID == t.LotID {
				used = true
				break
			}
		}
		if !used {
			for j, l := range r.Lots {
				if l.ID == t.LotID {
					r.Lots = append(r.Lots[:j:j], r.Lots[j+1:]...)
					break
				}
			}
		}
		return nil
	}
	return fmt.Errorf("no entry %s", id)
}
