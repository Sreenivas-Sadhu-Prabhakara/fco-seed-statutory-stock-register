package stock

import (
	"fmt"
	"sort"
)

// Severity of an inspection finding.
type Severity string

const (
	// Objection: an inspector could reasonably record this against the shop.
	Objection Severity = "objection"
	// Warning: not wrong yet, or a gap in the paperwork worth closing.
	Warning Severity = "warning"
)

// Finding is one thing to put right before an inspector walks in.
type Finding struct {
	Severity Severity `json:"severity"`
	Code     string   `json:"code"`
	What     string   `json:"what"`
	Action   string   `json:"action"`
	Ref      string   `json:"ref"` // the lot, certificate or entry concerned
}

// Readiness is the inspection check on a day.
type Readiness struct {
	AsOf       string    `json:"asOf"`
	Objections int       `json:"objections"`
	Warnings   int       `json:"warnings"`
	Findings   []Finding `json:"findings"`
}

// Inspect looks at the book the way an inspector would on the day: stock past
// its date still on the shelf, goods bought in without a certificate that
// covers them, licences running out, and entries with no document behind them.
//
// It finds only what the book can show. A bag on the shelf that was never
// entered, or a date typed wrongly, is invisible to it.
func (r *Register) Inspect(asOf string) Readiness {
	out := Readiness{AsOf: asOf, Findings: []Finding{}}
	add := func(sev Severity, code, ref, what, action string) {
		out.Findings = append(out.Findings, Finding{Severity: sev, Code: code, What: what, Action: action, Ref: ref})
	}

	// The dealer's own authorisations.
	needs := map[Kind]bool{}
	for _, p := range r.Products {
		needs[p.Kind] = true
	}
	licences := []struct {
		kind      Kind
		no, until string
	}{
		{Fertilizer, r.Business.FertLicenceNo, r.Business.FertLicenceValidTo},
		{Seed, r.Business.SeedLicenceNo, r.Business.SeedLicenceValidTo},
	}
	for _, lic := range licences {
		if !needs[lic.kind] {
			continue
		}
		name := lic.kind.Label() + " dealer licence"
		switch {
		case lic.no == "":
			add(Warning, "licence-missing", name, name+" number is not recorded", "Enter it under Dealer details so it prints on every register page.")
		case lic.until != "" && asOf > lic.until:
			add(Objection, "licence-expired", lic.no, fmt.Sprintf("%s %s expired on %s", name, lic.no, lic.until), "Stop selling these products until the licence is renewed, and keep the renewal acknowledgement with the register.")
		case lic.until != "" && DaysBetween(asOf, lic.until) <= r.Settings.CertWarnDays:
			add(Warning, "licence-expiring", lic.no, fmt.Sprintf("%s %s runs out on %s (%d days)", name, lic.no, lic.until, DaysBetween(asOf, lic.until)), "Apply for renewal now.")
		}
	}

	// Stock on hand, lot by lot.
	heldFrom := map[string]bool{}
	for _, ps := range r.StockPosition(asOf, "") {
		for _, ls := range ps.Lots {
			if ls.Qty < 0 {
				add(Objection, "negative-stock", ls.Lot.LotNo, fmt.Sprintf("%s lot %s shows %s in the book", ps.Product.Title(), ls.Lot.LotNo, ls.Qty), "The book is wrong: find the missing receipt or the duplicated issue.")
				continue
			}
			heldFrom[ls.Lot.SourceID] = true
			switch {
			case ls.Expired:
				add(Objection, "expired-on-hand", ls.Lot.LotNo, fmt.Sprintf("%s %s of %s lot %s is past its last day of sale (%s)", ls.Qty, ps.Product.Unit, ps.Product.Title(), ls.Lot.LotNo, ls.Lot.Expiry), "Move it off the sale floor, mark it not for sale, and book it out as returned to supplier or written off.")
			case ls.DaysToExpiry != nil && *ls.DaysToExpiry <= r.Settings.ExpiryWarnDays:
				add(Warning, "expiring", ls.Lot.LotNo, fmt.Sprintf("%s %s of %s lot %s expires on %s (%d days)", ls.Qty, ps.Product.Unit, ps.Product.Title(), ls.Lot.LotNo, ls.Lot.Expiry, *ls.DaysToExpiry), "Sell it first, or arrange a return to the supplier before the date.")
			}
		}
		if ps.Saleable > 0 && ps.Product.Rate == 0 {
			add(Warning, "no-rate", ps.Product.ID, ps.Product.Title()+" is in stock with no selling rate", "Enter the rate so the stock and price board is complete.")
		}
	}

	// Every receipt against the certificate it came under.
	for _, t := range r.sorted() {
		if t.Date > asOf {
			break
		}
		lot, ok := r.Lot(t.LotID)
		if !ok {
			continue
		}
		p, _ := r.Product(lot.ProductID)
		where := fmt.Sprintf("%s lot %s, %s on %s", p.Title(), lot.LotNo, t.Type.Label(), t.Date)
		if t.Type == Receipt {
			if t.DocNo == "" {
				add(Warning, "receipt-no-invoice", t.ID, where+": no supplier invoice number", "Write in the invoice number and date; it is what ties the receipt to the supplier.")
			}
			s, has := r.Source(lot.SourceID)
			switch {
			case !has:
				add(Objection, "receipt-no-source", t.ID, where+": no source certificate recorded", "Record the O-form or principal certificate it was bought under, or return the stock if there is none.")
			case !s.ValidOn(t.Date):
				add(Objection, "receipt-source-lapsed", t.ID, fmt.Sprintf("%s: certificate %s from %s was not in force on that day", where, s.CertNo, s.Principal), "Check the certificate dates against the invoice, and correct whichever is wrong.")
			case len(s.ProductIDs) > 0 && !s.Covers(p.ID):
				add(Objection, "receipt-not-covered", t.ID, fmt.Sprintf("%s: certificate %s does not name this product", where, s.CertNo), "Get the product added to the certificate, or correct the lot's source.")
			case len(s.ProductIDs) == 0:
				add(Warning, "source-products-unknown", t.ID, fmt.Sprintf("%s: the products certificate %s covers are not recorded", where, s.CertNo), "Tick the products named on the certificate.")
			}
		}
		if t.Type == Sale {
			if t.DocNo == "" {
				add(Warning, "sale-no-memo", t.ID, where+": no cash or credit memo number", "Every sale should carry the memo number it was billed on.")
			}
			if t.Party == "" {
				add(Warning, "sale-no-buyer", t.ID, where+": purchaser not named", "Record the purchaser's name and village.")
			}
		}
	}

	// Certificates that stock is still held under.
	for _, s := range r.Sources {
		if !heldFrom[s.ID] {
			continue
		}
		label := s.Principal
		if s.CertNo != "" {
			label += " " + s.CertNo
		}
		if !s.Endorsed {
			add(Warning, "source-not-endorsed", s.ID, "Certificate "+label+" is not marked as entered on the dealer licence", "Have it endorsed on the licence, then tick Endorsed.")
		}
		if s.ValidTo != "" && asOf > s.ValidTo {
			add(Warning, "source-expired", s.ID, fmt.Sprintf("Certificate %s expired on %s while its stock is still held", label, s.ValidTo), "Renew it before buying in again; check whether the remaining stock may still be sold.")
		} else if s.ValidTo != "" && DaysBetween(asOf, s.ValidTo) <= r.Settings.CertWarnDays {
			add(Warning, "source-expiring", s.ID, fmt.Sprintf("Certificate %s runs out on %s (%d days)", label, s.ValidTo, DaysBetween(asOf, s.ValidTo)), "Ask the principal for a renewed certificate.")
		}
	}

	sort.SliceStable(out.Findings, func(i, j int) bool {
		return out.Findings[i].Severity == Objection && out.Findings[j].Severity != Objection
	})
	for _, f := range out.Findings {
		if f.Severity == Objection {
			out.Objections++
		} else {
			out.Warnings++
		}
	}
	return out
}
