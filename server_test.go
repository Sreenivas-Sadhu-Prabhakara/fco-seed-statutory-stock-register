package main

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type harness struct {
	t    *testing.T
	srv  *Server
	path string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	ui, err := fs.Sub(webFiles, "web")
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer(store, ui)
	srv.today = func() string { return "2026-07-15" }
	return &harness{t: t, srv: srv, path: path}
}

func (h *harness) do(method, target, body string, wantStatus int) *httptest.ResponseRecorder {
	h.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.srv.ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		h.t.Fatalf("%s %s: status %d, want %d: %s", method, target, rec.Code, wantStatus, rec.Body.String())
	}
	return rec
}

func (h *harness) json(method, target, body string, out any) {
	h.t.Helper()
	rec := h.do(method, target, body, http.StatusOK)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %v", method, target, err)
		}
	}
}

func TestEndToEnd(t *testing.T) {
	h := newHarness(t)

	page := h.do("GET", "/", "", http.StatusOK).Body.String()
	if !strings.Contains(page, "<title>FCO &amp; Seed Statutory Stock Register") {
		t.Fatal("interface not served")
	}

	h.json("PUT", "/api/business", `{"name":"Sri Lakshmi Agro","seedLicenceNo":"SL-9","seedLicenceValidTo":"2027-03-31"}`, nil)
	var id struct{ ID string }
	h.json("PUT", "/api/product", `{"kind":"seed","name":"Paddy","grade":"MTU 1010","unit":"kg","rate":"48.00"}`, &id)
	paddy := id.ID
	h.json("PUT", "/api/source", `{"kind":"seed","principal":"Example Seeds","certNo":"PC-1","productIds":["`+paddy+`"],"endorsed":true}`, &id)
	src := id.ID

	var tx struct {
		LotID string `json:"lotId"`
	}
	h.json("POST", "/api/receipt", `{"txn":{"date":"2026-06-01","qty":"100","docNo":"S-1","party":"Example Seeds"},"newLot":{"productId":"`+paddy+`","lotNo":"B","sourceId":"`+src+`","expiry":"2026-12-31"}}`, &tx)
	lotB := tx.LotID
	h.json("POST", "/api/receipt", `{"txn":{"date":"2026-06-02","qty":"40","docNo":"S-2","party":"Example Seeds"},"newLot":{"productId":"`+paddy+`","lotNo":"A","sourceId":"`+src+`","expiry":"2026-08-31"}}`, &tx)
	lotA := tx.LotID

	var alloc []struct {
		LotNo string `json:"lotNo"`
		Qty   string `json:"qty"`
	}
	h.json("GET", "/api/allocate?product="+paddy+"&qty=50&type=sale&asOf=2026-07-01", "", &alloc)
	if len(alloc) != 2 || alloc[0].LotNo != "A" || alloc[0].Qty != "40" || alloc[1].Qty != "10" {
		t.Fatalf("allocation preview: %+v", alloc)
	}

	var lines []struct{ LotID string }
	h.json("POST", "/api/issue", `{"productId":"`+paddy+`","txn":{"date":"2026-07-01","type":"sale","qty":"50","party":"Ravi","place":"Hosur","docNo":"CM-1","rate":"48"}}`, &lines)
	if len(lines) != 2 {
		t.Fatalf("FEFO lines: %+v", lines)
	}
	h.do("POST", "/api/issue", `{"txn":{"date":"2026-07-02","type":"sale","lotId":"`+lotB+`","qty":"91"}}`, http.StatusBadRequest)

	var reg struct {
		Page struct {
			Closing string `json:"closing"`
			Rows    []struct {
				Closing string `json:"closing"`
				Amount  string `json:"amount"`
			} `json:"rows"`
		} `json:"page"`
	}
	h.json("GET", "/api/register?product="+paddy, "", &reg)
	if reg.Page.Closing != "90" || len(reg.Page.Rows) != 4 || reg.Page.Rows[2].Amount != "1920.00" {
		t.Fatalf("register: %+v", reg.Page)
	}
	csv := h.do("GET", "/api/register.csv?product="+paddy, "", http.StatusOK)
	if !strings.HasPrefix(csv.Header().Get("Content-Type"), "text/csv") || !strings.Contains(csv.Body.String(), "CM-1") {
		t.Fatal("register csv")
	}
	if !strings.Contains(h.do("GET", "/api/book.csv", "", http.StatusOK).Body.String(), "Ravi") {
		t.Fatal("book csv")
	}

	var st struct {
		AsOf     string `json:"asOf"`
		Products []struct {
			Saleable string `json:"saleable"`
		} `json:"products"`
	}
	h.json("GET", "/api/stock", "", &st)
	if st.AsOf != "2026-07-15" || st.Products[0].Saleable != "90" {
		t.Fatalf("stock: %+v", st)
	}

	var ab struct {
		Lines []struct {
			Sold string `json:"sold"`
		} `json:"lines"`
	}
	h.json("GET", "/api/abstract?month=2026-07", "", &ab)
	if ab.Lines[0].Sold != "50" {
		t.Fatalf("abstract: %+v", ab)
	}

	var insp struct {
		Objections int
		Findings   []struct{ Code string }
	}
	h.json("GET", "/api/inspect?asOf=2026-07-15", "", &insp)
	if insp.Objections != 0 {
		t.Fatalf("clean book: %+v", insp)
	}

	var variance []struct{ Diff string }
	h.json("POST", "/api/variance", `{"asOf":"2026-07-15","counts":[{"lotId":"`+lotB+`","counted":"88"}]}`, &variance)
	if variance[0].Diff != "-2" {
		t.Fatalf("variance: %+v", variance)
	}
	h.json("POST", "/api/variance/apply", `{"asOf":"2026-07-15","counts":[{"lotId":"`+lotB+`","counted":"88"}]}`, nil)

	var state struct {
		Balances map[string]string `json:"balances"`
		Entries  int               `json:"entries"`
	}
	h.json("GET", "/api/state", "", &state)
	if state.Balances[lotB] != "88" || state.Balances[lotA] != "0" || state.Entries != 5 {
		t.Fatalf("state: %+v", state)
	}

	// Refusals come back as 400 with a message and change nothing.
	h.do("PUT", "/api/product", `{"kind":"seed","name":"X"}`, http.StatusBadRequest)
	h.do("PUT", "/api/product", `{"kind":"seed","name":"X","unit":"kg","bogus":1}`, http.StatusBadRequest)
	h.do("DELETE", "/api/product?id="+paddy, "", http.StatusBadRequest)
	h.do("DELETE", "/api/txn", "", http.StatusBadRequest)
	h.do("GET", "/api/stock?asOf=yesterday", "", http.StatusBadRequest)
	h.do("GET", "/api/stock?kind=pesticide", "", http.StatusBadRequest)
	h.do("GET", "/api/abstract?month=July", "", http.StatusBadRequest)
	h.do("PUT", "/api/settings", `{"expiryWarnDays":0,"certWarnDays":30}`, http.StatusBadRequest)

	// The file on disk is owner-only and reopens to the same book.
	info, err := os.Stat(h.path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("data file mode %v", info.Mode().Perm())
	}
	again, err := OpenStore(h.path)
	if err != nil {
		t.Fatal(err)
	}
	h2 := &harness{t: t, srv: NewServer(again, h.srv.ui), path: h.path}
	h2.json("GET", "/api/state", "", &state)
	if state.Entries != 5 || state.Balances[lotB] != "88" {
		t.Fatalf("reopened: %+v", state)
	}
	if rec := h.do("GET", "/api/state", "", http.StatusOK); rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("security headers missing")
	}
}

func TestOpenStoreRefusesGarbage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenStore(path); err == nil {
		t.Fatal("garbage data file accepted")
	}
	empty := filepath.Join(t.TempDir(), "none.json")
	s, err := OpenStore(empty)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(empty); err == nil {
		t.Fatal("opening created a file")
	}
	_ = s
}
