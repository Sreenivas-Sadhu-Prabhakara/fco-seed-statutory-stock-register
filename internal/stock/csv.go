package stock

import (
	"encoding/csv"
	"io"
	"strings"
)

// safeCell stops a spreadsheet treating a typed name as a formula.
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// WritePageCSV writes one product's register page in its printed columns.
func WritePageCSV(w io.Writer, page Page) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Product", safeCell(page.Product.Title()), "Unit", safeCell(page.Product.Unit)})
	_ = out.Write([]string{"Date", "Particulars", "Lot / batch", "Valid up to", "Source certificate",
		"Received from / issued to", "Village / address", "Invoice / memo no.", "Doc date",
		"Opening", "Received", "Total", "Issued", "Closing", "Lot closing", "Rate", "Amount", "Remarks"})
	for _, r := range page.Rows {
		in, issued := "", ""
		if r.In > 0 {
			in = r.In.String()
		}
		if r.Out > 0 {
			issued = r.Out.String()
		}
		_ = out.Write([]string{r.Date, r.TypeLabel, safeCell(r.LotNo), r.Expiry, safeCell(r.Source),
			safeCell(r.Party), safeCell(r.Place), safeCell(r.DocNo), r.DocDate,
			r.Opening.String(), in, r.Total.String(), issued, r.Closing.String(), r.LotClosing.String(),
			r.Rate.String(), r.Amount.String(), safeCell(r.Remarks)})
	}
	out.Flush()
	return out.Error()
}

// WriteBookCSV writes every entry, all products, in book order — a backup a
// spreadsheet can open.
func (r *Register) WriteBookCSV(w io.Writer) error {
	out := csv.NewWriter(w)
	_ = out.Write([]string{"Date", "Kind", "Product", "Unit", "Lot / batch", "Valid up to", "Type", "Quantity",
		"Party", "Village / address", "Document no.", "Document date", "Rate", "Amount", "Remarks"})
	for _, t := range r.sorted() {
		lot, _ := r.Lot(t.LotID)
		p, _ := r.Product(lot.ProductID)
		_ = out.Write([]string{t.Date, string(p.Kind), safeCell(p.Title()), safeCell(p.Unit), safeCell(lot.LotNo), lot.Expiry,
			t.Type.Label(), t.Qty.String(), safeCell(t.Party), safeCell(t.Place), safeCell(t.DocNo), t.DocDate,
			t.Rate.String(), t.Rate.Times(t.Qty).String(), safeCell(t.Remarks)})
	}
	out.Flush()
	return out.Error()
}
