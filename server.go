package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"github.com/sreenivas-sadhu-prabhakara/fco-seed-statutory-stock-register/internal/stock"
)

// maxBodyBytes caps every request body; the interface never sends much.
const maxBodyBytes = 1 << 20

// Server wires the local web interface and the JSON API over one Store.
// Everything is same-origin on the loopback address; nothing goes out.
type Server struct {
	store *Store
	ui    fs.FS
	mux   *http.ServeMux
	today func() string
}

// NewServer builds the router.
func NewServer(store *Store, ui fs.FS) *Server {
	s := &Server{store: store, ui: ui, mux: http.NewServeMux(),
		today: func() string { return time.Now().Format(time.DateOnly) }}
	s.routes()
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.Handle("GET /", http.FileServerFS(s.ui))

	s.mux.HandleFunc("GET /api/state", s.handleState)
	s.mux.HandleFunc("GET /api/register", s.handleRegister)
	s.mux.HandleFunc("GET /api/register.csv", s.handleRegisterCSV)
	s.mux.HandleFunc("GET /api/book.csv", s.handleBookCSV)
	s.mux.HandleFunc("GET /api/stock", s.handleStock)
	s.mux.HandleFunc("GET /api/abstract", s.handleAbstract)
	s.mux.HandleFunc("GET /api/inspect", s.handleInspect)
	s.mux.HandleFunc("GET /api/allocate", s.handleAllocate)

	s.mux.HandleFunc("PUT /api/business", s.handleBusiness)
	s.mux.HandleFunc("PUT /api/settings", s.handleSettings)
	s.mux.HandleFunc("PUT /api/product", s.handlePutProduct)
	s.mux.HandleFunc("DELETE /api/product", s.handleDeleteProduct)
	s.mux.HandleFunc("PUT /api/source", s.handlePutSource)
	s.mux.HandleFunc("DELETE /api/source", s.handleDeleteSource)
	s.mux.HandleFunc("PUT /api/lot", s.handlePutLot)
	s.mux.HandleFunc("POST /api/receipt", s.handleReceipt)
	s.mux.HandleFunc("POST /api/issue", s.handleIssue)
	s.mux.HandleFunc("DELETE /api/txn", s.handleDeleteTxn)
	s.mux.HandleFunc("POST /api/variance", s.handleVariance)
	s.mux.HandleFunc("POST /api/variance/apply", s.handleApplyVariance)
}

// ---------- reads ----------

type txnTypeInfo struct {
	Code  stock.TxnType `json:"code"`
	Label string        `json:"label"`
	In    bool          `json:"in"`
}

type stateResponse struct {
	Today    string               `json:"today"`
	DataFile string               `json:"dataFile"`
	Business stock.Business       `json:"business"`
	Settings stock.Settings       `json:"settings"`
	Products []stock.Product      `json:"products"`
	Sources  []stock.Source       `json:"sources"`
	Lots     []stock.Lot          `json:"lots"`
	Balances map[string]stock.Qty `json:"balances"`
	Types    []txnTypeInfo        `json:"types"`
	Entries  int                  `json:"entries"`
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	out := stateResponse{Today: s.today(), DataFile: s.store.Path(), Balances: map[string]stock.Qty{}}
	for _, t := range stock.AllTxnTypes() {
		out.Types = append(out.Types, txnTypeInfo{Code: t, Label: t.Label(), In: t.In()})
	}
	s.store.Read(func(reg *stock.Register) {
		out.Business, out.Settings = reg.Business, reg.Settings
		out.Products = append([]stock.Product{}, reg.Products...)
		out.Sources = append([]stock.Source{}, reg.Sources...)
		out.Lots = append([]stock.Lot{}, reg.Lots...)
		for _, l := range reg.Lots {
			out.Balances[l.ID] = reg.Balance(l.ID, "9999-12-31")
		}
		out.Entries = len(reg.Txns)
	})
	writeJSON(w, http.StatusOK, out)
}

type registerResponse struct {
	Business stock.Business `json:"business"`
	Page     stock.Page     `json:"page"`
}

func (s *Server) page(r *http.Request) (stock.Page, stock.Business, error) {
	q := r.URL.Query()
	from, to := strings.TrimSpace(q.Get("from")), strings.TrimSpace(q.Get("to"))
	if err := stock.CheckDate("from", from); err != nil {
		return stock.Page{}, stock.Business{}, err
	}
	if err := stock.CheckDate("to", to); err != nil {
		return stock.Page{}, stock.Business{}, err
	}
	var page stock.Page
	var biz stock.Business
	var err error
	s.store.Read(func(reg *stock.Register) {
		page, err = reg.RegisterPage(q.Get("product"), from, to)
		biz = reg.Business
	})
	return page, biz, err
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	page, biz, err := s.page(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, registerResponse{Business: biz, Page: page})
}

func (s *Server) handleRegisterCSV(w http.ResponseWriter, r *http.Request) {
	page, _, err := s.page(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var buf bytes.Buffer
	if err := stock.WritePageCSV(&buf, page); err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeCSV(w, "stock-register.csv", buf.Bytes())
}

func (s *Server) handleBookCSV(w http.ResponseWriter, r *http.Request) {
	var buf bytes.Buffer
	var err error
	s.store.Read(func(reg *stock.Register) { err = reg.WriteBookCSV(&buf) })
	if err != nil {
		writeError(w, http.StatusInternalServerError, err)
		return
	}
	writeCSV(w, "stock-book.csv", buf.Bytes())
}

func (s *Server) handleStock(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	kind, err := kindParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []stock.ProductStock
	var biz stock.Business
	s.store.Read(func(reg *stock.Register) {
		out = reg.StockPosition(asOf, kind)
		biz = reg.Business
	})
	writeJSON(w, http.StatusOK, map[string]any{"asOf": asOf, "business": biz, "products": out})
}

func (s *Server) handleAbstract(w http.ResponseWriter, r *http.Request) {
	kind, err := kindParam(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	month := r.URL.Query().Get("month")
	if month == "" {
		month = s.today()[:7]
	}
	var out []stock.AbstractLine
	var biz stock.Business
	s.store.Read(func(reg *stock.Register) {
		out, err = reg.MonthlyAbstract(month, kind)
		biz = reg.Business
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"month": month, "business": biz, "lines": out})
}

func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	asOf, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out stock.Readiness
	s.store.Read(func(reg *stock.Register) { out = reg.Inspect(asOf) })
	writeJSON(w, http.StatusOK, out)
}

// handleAllocate previews which lots an unpinned issue would draw on.
func (s *Server) handleAllocate(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	qty, err := stock.ParseQty(q.Get("qty"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	day, err := s.asOf(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []stock.Allocation
	s.store.Read(func(reg *stock.Register) {
		out, err = reg.AllocateFEFO(q.Get("product"), day, qty, q.Get("type") == string(stock.Sale))
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// ---------- writes ----------

// write decodes the body into T, runs fn under the store's write lock and
// answers with whatever fn returns.
func write[T any](s *Server, w http.ResponseWriter, r *http.Request, fn func(reg *stock.Register, in T) (any, error)) {
	var in T
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out any
	err := s.store.Write(func(reg *stock.Register) error {
		var err error
		out, err = fn(reg, in)
		return err
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleBusiness(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.Business) (any, error) {
		return in, reg.PutBusiness(in)
	})
}

func (s *Server) handleSettings(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.Settings) (any, error) {
		return in, reg.PutSettings(in)
	})
}

func (s *Server) handlePutProduct(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.Product) (any, error) {
		id, err := reg.PutProduct(in)
		return map[string]string{"id": id}, err
	})
}

func (s *Server) handlePutSource(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.Source) (any, error) {
		id, err := reg.PutSource(in)
		return map[string]string{"id": id}, err
	})
}

func (s *Server) handlePutLot(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.Lot) (any, error) {
		return in, reg.PutLot(in)
	})
}

func (s *Server) handleReceipt(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.ReceiptInput) (any, error) {
		return reg.Receive(in)
	})
}

func (s *Server) handleIssue(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in stock.IssueInput) (any, error) {
		return reg.Issue(in)
	})
}

type varianceInput struct {
	AsOf    string        `json:"asOf"`
	Counts  []stock.Count `json:"counts"`
	Remarks string        `json:"remarks"`
}

func (s *Server) handleVariance(w http.ResponseWriter, r *http.Request) {
	var in varianceInput
	if err := decodeBody(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	var out []stock.VarianceLine
	var err error
	s.store.Read(func(reg *stock.Register) { out, err = reg.Variance(in.AsOf, in.Counts) })
	if err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleApplyVariance(w http.ResponseWriter, r *http.Request) {
	write(s, w, r, func(reg *stock.Register, in varianceInput) (any, error) {
		return reg.ApplyVariance(in.AsOf, in.Counts, strings.TrimSpace(in.Remarks))
	})
}

func (s *Server) deleteByID(w http.ResponseWriter, r *http.Request, fn func(reg *stock.Register, id string) error) {
	id := strings.TrimSpace(r.URL.Query().Get("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, fmt.Errorf("which one? id is missing"))
		return
	}
	if err := s.store.Write(func(reg *stock.Register) error { return fn(reg, id) }); err != nil {
		writeError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": id})
}

func (s *Server) handleDeleteProduct(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, (*stock.Register).DeleteProduct)
}

func (s *Server) handleDeleteSource(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, (*stock.Register).DeleteSource)
}

func (s *Server) handleDeleteTxn(w http.ResponseWriter, r *http.Request) {
	s.deleteByID(w, r, (*stock.Register).DeleteTxn)
}

// ---------- plumbing ----------

func (s *Server) asOf(r *http.Request) (string, error) {
	raw := strings.TrimSpace(r.URL.Query().Get("asOf"))
	if raw == "" {
		return s.today(), nil
	}
	return raw, stock.CheckDate("as of", raw)
}

func kindParam(r *http.Request) (stock.Kind, error) {
	k := stock.Kind(r.URL.Query().Get("kind"))
	if k != "" && k != stock.Fertilizer && k != stock.Seed {
		return "", fmt.Errorf("kind must be fertilizer or seed")
	}
	return k, nil
}

func decodeBody(r *http.Request, target any) error {
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodyBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("could not read the request: %w", err)
	}
	return nil
}

func writeCSV(w http.ResponseWriter, name string, body []byte) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
	_, _ = w.Write(body)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(true)
	_ = encoder.Encode(payload)
}

func writeError(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
