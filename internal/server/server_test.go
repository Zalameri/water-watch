package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Zalameri/water-watch/internal/analysis"
	"github.com/Zalameri/water-watch/internal/store"
)

func newServer(t *testing.T) http.Handler {
	t.Helper()
	st, err := store.Open(":memory:", func() time.Time { return time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return New(st)
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAddAndList(t *testing.T) {
	h := newServer(t)
	if rec := do(h, "POST", "/api/readings", `{"date":"2026-12-01","value":100.5}`); rec.Code != 201 {
		t.Fatalf("add: %d %s", rec.Code, rec.Body)
	}
	rec := do(h, "GET", "/api/readings", "")
	var got []store.Reading
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || len(got) != 1 || got[0].Value != 100.5 {
		t.Fatalf("list: %v %s", err, rec.Body)
	}
}

func TestAddErrorsHaveStableCodes(t *testing.T) {
	h := newServer(t)
	do(h, "POST", "/api/readings", `{"date":"2026-12-05","value":100}`)
	cases := []struct {
		name, body string
		status     int
		code       string
	}{
		{"not json", `hello`, 400, "bad_json"},
		{"unknown field", `{"date":"2026-12-06","value":1,"admin":true}`, 400, "bad_json"},
		{"bad date", `{"date":"yesterday","value":101}`, 400, "bad_date"},
		{"future", `{"date":"2027-05-01","value":101}`, 400, "future_date"},
		{"negative", `{"date":"2026-12-06","value":-4}`, 400, "bad_value"},
		{"goes backwards", `{"date":"2026-12-07","value":90}`, 422, "not_monotone"},
		{"duplicate", `{"date":"2026-12-05","value":100}`, 409, "duplicate"},
	}
	for _, c := range cases {
		rec := do(h, "POST", "/api/readings", c.body)
		var e apiError
		json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != c.status || e.Code != c.code {
			t.Errorf("%s: got %d %q want %d %q", c.name, rec.Code, e.Code, c.status, c.code)
		}
	}
}

func TestOversizedBodyRejected(t *testing.T) {
	h := newServer(t)
	big := `{"date":"2026-12-01","value":1,"x":"` + strings.Repeat("a", 10000) + `"}`
	if rec := do(h, "POST", "/api/readings", big); rec.Code != 400 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestDelete(t *testing.T) {
	h := newServer(t)
	do(h, "POST", "/api/readings", `{"date":"2026-12-01","value":100}`)
	if rec := do(h, "DELETE", "/api/readings/1", ""); rec.Code != 204 {
		t.Fatalf("delete: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/readings/1", ""); rec.Code != 404 {
		t.Fatalf("second delete: %d", rec.Code)
	}
	if rec := do(h, "DELETE", "/api/readings/abc", ""); rec.Code != 400 {
		t.Fatalf("bad id: %d", rec.Code)
	}
}

func TestDemoFlowEndToEnd(t *testing.T) {
	h := newServer(t)
	if rec := do(h, "POST", "/api/demo", ""); rec.Code != 201 {
		t.Fatalf("seed: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "POST", "/api/demo", ""); rec.Code != 409 {
		t.Fatalf("seed twice should conflict: %d", rec.Code)
	}
	var res analysisResponse
	rec := do(h, "GET", "/api/analysis?price=2", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	if !res.Enough || !res.Demo || len(res.Findings) < 2 {
		t.Fatalf("demo analysis should be enough, demo and show findings: %+v", res)
	}
	// the chart draws a dashed "usual use" line from summary.baseline: it must be sent and sit below the flagged periods
	if res.Summary.Baseline <= 0 {
		t.Fatalf("summary.baseline is needed by the chart: %+v", res.Summary)
	}
	for _, f := range res.Findings {
		if res.Summary.Baseline >= f.PerDay {
			t.Errorf("baseline %v should be below flagged period %+v", res.Summary.Baseline, f)
		}
	}
	if res.MonthlyCost == nil || *res.MonthlyCost <= 0 {
		t.Fatalf("expected a cost estimate: %+v", res.MonthlyCost)
	}
	// clearing demo data leaves an empty app
	if rec := do(h, "DELETE", "/api/demo", ""); rec.Code != 200 {
		t.Fatalf("clear: %d", rec.Code)
	}
	var after analysisResponse
	json.Unmarshal(do(h, "GET", "/api/analysis", "").Body.Bytes(), &after)
	if after.Summary.Readings != 0 || after.Demo {
		t.Fatalf("should be empty: %+v", after)
	}
}

func TestAnalysisBadPrice(t *testing.T) {
	h := newServer(t)
	for _, p := range []string{"abc", "-1", "999999"} {
		if rec := do(h, "GET", "/api/analysis?price="+p, ""); rec.Code != 400 {
			t.Errorf("price %q: got %d", p, rec.Code)
		}
	}
}

func TestAnalysisEmptyIsValidJSONWithArrays(t *testing.T) {
	h := newServer(t)
	body := do(h, "GET", "/api/analysis", "").Body.String()
	if !strings.Contains(body, `"intervals":[]`) || !strings.Contains(body, `"findings":[]`) {
		t.Fatalf("arrays must be [] not null: %s", body)
	}
}

func TestSecurityHeaders(t *testing.T) {
	h := newServer(t)
	rec := do(h, "GET", "/", "")
	if rec.Code != 200 || !strings.Contains(rec.Header().Get("Content-Security-Policy"), "default-src 'self'") || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("headers missing: %d %v", rec.Code, rec.Header())
	}
	if do(h, "GET", "/api/readings", "").Header().Get("Cache-Control") != "no-store" {
		t.Error("API must not be cached")
	}
}

func TestPWAFilesAreServedAndManifestIsValid(t *testing.T) {
	h := newServer(t)
	rec := do(h, "GET", "/manifest.webmanifest", "")
	var m struct {
		Name, ShortName, Display, Lang, Dir, ThemeColor string
		StartURL                                        string `json:"start_url"`
		Icons                                           []struct{ Src, Sizes string }
	}
	raw := map[string]any{}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("manifest not JSON: %v", err)
	}
	b, _ := json.Marshal(raw)
	json.Unmarshal(b, &m)
	if raw["name"] == "" || raw["display"] != "standalone" || raw["lang"] != "ar" || raw["dir"] != "rtl" || raw["start_url"] == nil {
		t.Fatalf("manifest incomplete: %v", raw)
	}
	sizes := map[string]bool{}
	for _, ic := range raw["icons"].([]any) {
		im := ic.(map[string]any)
		sizes[im["sizes"].(string)] = true
		if r := do(h, "GET", "/"+im["src"].(string), ""); r.Code != 200 || r.Header().Get("Content-Type") != "image/png" {
			t.Errorf("icon %v not served as PNG: %d %s", im["src"], r.Code, r.Header().Get("Content-Type"))
		}
	}
	if !sizes["192x192"] || !sizes["512x512"] {
		t.Errorf("need 192 and 512 icons: %v", sizes)
	}
	if rec := do(h, "GET", "/sw.js", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), "caches") {
		t.Errorf("service worker missing")
	}
}

// Guards against the UI and the API drifting apart: the finding types the page
// knows how to explain must be the ones the analysis can return.
func TestUIKnowsEveryFindingType(t *testing.T) {
	h := newServer(t)
	js := do(h, "GET", "/app.js", "").Body.String()
	for _, typ := range []string{"spike", "sustained_rise"} {
		if !strings.Contains(js, "'"+typ+"'") {
			t.Errorf("app.js does not handle finding type %q", typ)
		}
	}
	_ = analysis.MinIntervals
	if !strings.Contains(js, "f.extraMonthly") {
		t.Error("app.js does not show the extraMonthly projection the API sends")
	}
}

func TestExportCSV(t *testing.T) {
	h := newServer(t)
	empty := do(h, "GET", "/api/readings.csv", "")
	if empty.Code != 200 || empty.Body.String() != "date,value_m3\n" {
		t.Fatalf("empty export: %d %q", empty.Code, empty.Body)
	}
	do(h, "POST", "/api/readings", `{"date":"2026-12-01","value":100.5}`)
	do(h, "POST", "/api/readings", `{"date":"2026-12-05","value":104}`)
	rec := do(h, "GET", "/api/readings.csv", "")
	if got, want := rec.Body.String(), "date,value_m3\n2026-12-01,100.5\n2026-12-05,104\n"; got != want {
		t.Fatalf("csv = %q, want %q", got, want)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("content type %q", ct)
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatal("export must download as an attachment")
	}
}

func TestImportCSV(t *testing.T) {
	h := newServer(t)
	body := "\ufeffdate,value_m3\n2026-12-01,100\n2026-12-04,101.5\n\n2026-12-04,102\n2026-12-07,abc\n2026-12-08,50\n2099-01-01,200\nnot-a-date,5\n2026-12-10\n=cmd|' /C calc'!A0,1\n2026-12-10,103\n"
	rec := do(h, "POST", "/api/readings/import", body)
	if rec.Code != 200 {
		t.Fatalf("import: %d %s", rec.Code, rec.Body)
	}
	var got struct {
		Imported    int `json:"imported"`
		Skipped     int `json:"skipped"`
		SkippedRows []struct {
			Line int    `json:"line"`
			Code string `json:"code"`
		} `json:"skippedRows"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Imported != 3 || got.Skipped != 7 {
		t.Fatalf("imported/skipped = %d/%d, want 3/7: %s", got.Imported, got.Skipped, rec.Body)
	}
	wantCodes := []string{"duplicate", "bad_value", "not_monotone", "future_date", "bad_date", "bad_row", "bad_date"}
	for i, c := range wantCodes {
		if got.SkippedRows[i].Code != c {
			t.Errorf("row %d code = %s, want %s", i, got.SkippedRows[i].Code, c)
		}
	}
	if strings.Contains(rec.Body.String(), "cmd") {
		t.Error("response must not echo the file's text")
	}
	// the export of what we imported round-trips into an empty server
	exp := do(h, "GET", "/api/readings.csv", "").Body.String()
	h2 := newServer(t)
	rec2 := do(h2, "POST", "/api/readings/import", exp)
	if !strings.Contains(rec2.Body.String(), `"imported":3`) {
		t.Fatalf("round trip: %s", rec2.Body)
	}
}

func TestImportCSVLimits(t *testing.T) {
	h := newServer(t)
	big := strings.Repeat("2026-12-01,1\n", 20000) // over 256 KB
	if rec := do(h, "POST", "/api/readings/import", big); rec.Code != 413 {
		t.Fatalf("big file: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/readings/import", ""); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"imported":0`) {
		t.Fatalf("empty file: %d %s", rec.Code, rec.Body)
	}
}

func TestNightTestEndpoint(t *testing.T) {
	h := newServer(t)
	rec := do(h, "POST", "/api/night-test", `{"start":412.300,"end":412.380,"hours":8}`)
	if rec.Code != 200 {
		t.Fatalf("night test: %d %s", rec.Code, rec.Body)
	}
	var got analysis.NightResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.Status != "likely_leak" || got.LitresPerHour != 10 || len(got.Checks) == 0 {
		t.Fatalf("got %+v err %v", got, err)
	}
	if !strings.Contains(rec.Body.String(), `"checks":["toilet"`) {
		t.Fatalf("response should list checks, got %s", rec.Body)
	}
	// Stateless: nothing was stored.
	var rs []store.Reading
	json.Unmarshal(do(h, "GET", "/api/readings", "").Body.Bytes(), &rs)
	if len(rs) != 0 {
		t.Fatalf("night test must not save readings, got %d", len(rs))
	}
}

func TestNightTestEndpointErrors(t *testing.T) {
	h := newServer(t)
	cases := []struct{ name, body, code string }{
		{"not json", `x`, "bad_json"},
		{"unknown field", `{"start":1,"end":2,"hours":8,"x":1}`, "bad_json"},
		{"meter went backwards", `{"start":10,"end":9,"hours":8}`, "bad_night_test"},
		{"too short", `{"start":10,"end":10,"hours":0.2}`, "bad_night_test"},
	}
	for _, c := range cases {
		rec := do(h, "POST", "/api/night-test", c.body)
		var e apiError
		json.Unmarshal(rec.Body.Bytes(), &e)
		if rec.Code != 400 || e.Code != c.code {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
	}
}

// Every tip code the night test can return must have Arabic text in the page,
// otherwise the user would see an empty list item.
func TestUIHasTextForEveryNightCheck(t *testing.T) {
	h := newServer(t)
	js := do(h, "GET", "/app.js", "").Body.String()
	seen := map[string]bool{}
	for _, diffM3 := range []float64{0.0005, 0.016, 0.08} { // slight, possible, likely (8 h)
		r, err := analysis.NightTest(100, 100+diffM3, 8)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range r.Checks {
			seen[c] = true
			if !strings.Contains(js, "  "+c+": '") {
				t.Errorf("app.js has no text for check %q", c)
			}
		}
	}
	if len(seen) != 4 {
		t.Errorf("expected the four tip codes to be exercised, got %v", seen)
	}
}

// The service worker pre-caches a fixed list. A file that is listed but missing would make
// install fail (no offline mode at all), so every entry must be served by the app.
func TestServiceWorkerShellEntriesExist(t *testing.T) {
	h := newServer(t)
	sw := do(h, "GET", "/sw.js", "").Body.String()
	start := strings.Index(sw, "const SHELL = [")
	end := strings.Index(sw[start:], "];")
	if start < 0 || end < 0 {
		t.Fatal("SHELL list not found in sw.js")
	}
	list := sw[start+len("const SHELL = [") : start+end]
	n := 0
	for _, part := range strings.Split(list, ",") {
		p := strings.Trim(strings.TrimSpace(part), "'")
		if p == "" {
			continue
		}
		n++
		if rec := do(h, "GET", p, ""); rec.Code != 200 {
			t.Errorf("sw.js caches %q but the server answers %d", p, rec.Code)
		}
	}
	if n < 5 {
		t.Errorf("shell list looks too short: %d entries", n)
	}
}
