// Package server is the HTTP layer: a small JSON API plus the embedded web app.
package server

import (
	"embed"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strconv"

	"github.com/Zalameri/water-watch/internal/analysis"
	"github.com/Zalameri/water-watch/internal/store"
)

//go:embed web
var webFS embed.FS

const maxBody = 4 << 10 // 4 KB is plenty for one reading

// New builds the handler for a store.
func New(st *store.Store) http.Handler {
	s := &server{st: st}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/readings", s.list)
	mux.HandleFunc("GET /api/readings.csv", s.exportCSV)
	mux.HandleFunc("POST /api/readings", s.add)
	mux.HandleFunc("DELETE /api/readings/{id}", s.remove)
	mux.HandleFunc("GET /api/analysis", s.analyze)
	mux.HandleFunc("POST /api/demo", s.seedDemo)
	mux.HandleFunc("DELETE /api/demo", s.clearDemo)
	sub, _ := fs.Sub(webFS, "web")
	mux.Handle("GET /", http.FileServerFS(sub))
	return secure(mux)
}

type server struct{ st *store.Store }

// secure adds browser security headers to every response.
func secure(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if len(r.URL.Path) >= 4 && r.URL.Path[:4] == "/api" {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

type apiError struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

// fail maps store errors to a status and a stable code the UI can translate.
func fail(w http.ResponseWriter, err error) {
	table := []struct {
		err    error
		status int
		code   string
	}{
		{store.ErrBadDate, 400, "bad_date"},
		{store.ErrFutureDate, 400, "future_date"},
		{store.ErrBadValue, 400, "bad_value"},
		{store.ErrNotMonotone, 422, "not_monotone"},
		{store.ErrDuplicate, 409, "duplicate"},
		{store.ErrNotFound, 404, "not_found"},
		{store.ErrNotEmpty, 409, "not_empty"},
	}
	for _, e := range table {
		if errors.Is(err, e.err) {
			writeJSON(w, e.status, apiError{Error: err.Error(), Code: e.code})
			return
		}
	}
	writeJSON(w, 500, apiError{Error: "internal error", Code: "internal"}) // details stay out of the response
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	rs, err := s.st.List()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, rs)
}

func (s *server) add(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Date  string  `json:"date"`
		Value float64 `json:"value"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeJSON(w, 400, apiError{Error: "body must be JSON like {\"date\":\"2026-01-31\",\"value\":123.4}", Code: "bad_json"})
		return
	}
	rd, err := s.st.Add(in.Date, in.Value)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, rd)
}

func (s *server) remove(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		writeJSON(w, 400, apiError{Error: "id must be a number", Code: "bad_id"})
		return
	}
	if err := s.st.Delete(id); err != nil {
		fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type analysisResponse struct {
	analysis.Result
	Demo        bool     `json:"demo"`
	MonthlyCost *float64 `json:"monthlyCost,omitempty"`
}

// analyze returns usage, findings and (when ?price= is given) a monthly cost estimate.
func (s *server) analyze(w http.ResponseWriter, r *http.Request) {
	rs, err := s.st.List()
	if err != nil {
		fail(w, err)
		return
	}
	in := make([]analysis.Reading, len(rs))
	demo := len(rs) > 0
	for i, x := range rs {
		in[i] = analysis.Reading{Date: x.Date, Value: x.Value}
		demo = demo && x.Demo
	}
	out := analysisResponse{Result: analysis.Analyze(in), Demo: demo}
	if p := r.URL.Query().Get("price"); p != "" {
		price, err := strconv.ParseFloat(p, 64)
		if err != nil || price < 0 || price > 10000 {
			writeJSON(w, 400, apiError{Error: "price must be a number between 0 and 10000", Code: "bad_price"})
			return
		}
		cost := float64(int(out.Summary.MonthlyEstimate*price*100+0.5)) / 100
		out.MonthlyCost = &cost
	}
	writeJSON(w, 200, out)
}

func (s *server) seedDemo(w http.ResponseWriter, r *http.Request) {
	n, err := s.st.SeedDemo()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 201, map[string]int{"added": n})
}

func (s *server) clearDemo(w http.ResponseWriter, r *http.Request) {
	n, err := s.st.ClearDemo()
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, map[string]int64{"removed": n})
}

// exportCSV downloads all readings as date,value so the owner keeps a backup in a spreadsheet.
// Only a date and a number are written, so a cell can never start with = + - @ (formula injection).
func (s *server) exportCSV(w http.ResponseWriter, r *http.Request) {
	rs, err := s.st.List()
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="water-readings.csv"`)
	cw := csv.NewWriter(w)
	cw.Write([]string{"date", "value_m3"})
	for _, x := range rs {
		cw.Write([]string{x.Date, strconv.FormatFloat(x.Value, 'f', -1, 64)})
	}
	cw.Flush()
}
