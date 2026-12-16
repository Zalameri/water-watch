package store

import (
	"errors"
	"testing"
	"time"

	"github.com/Zalameri/water-watch/internal/analysis"
)

var fixedNow = func() time.Time { return time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC) }

func newStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(":memory:", fixedNow)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestAddListAndOrder(t *testing.T) {
	s := newStore(t)
	for _, r := range []struct {
		d string
		v float64
	}{{"2026-12-05", 120}, {"2026-12-01", 100}, {"2026-12-10", 150}} {
		if _, err := s.Add(r.d, r.v); err != nil {
			t.Fatalf("add %v: %v", r, err)
		}
	}
	got, err := s.List()
	if err != nil || len(got) != 3 {
		t.Fatalf("list: %v %v", got, err)
	}
	if got[0].Date != "2026-12-01" || got[2].Date != "2026-12-10" {
		t.Errorf("not ordered by date: %+v", got)
	}
}

func TestValidation(t *testing.T) {
	s := newStore(t)
	s.Add("2026-12-05", 100)
	cases := []struct {
		name  string
		date  string
		value float64
		want  error
	}{
		{"bad date", "05/12/2026", 101, ErrBadDate},
		{"empty date", "", 101, ErrBadDate},
		{"future", "2027-01-20", 101, ErrFutureDate},
		{"negative", "2026-12-06", -1, ErrBadValue},
		{"huge", "2026-12-06", 1e9, ErrBadValue},
		{"lower than previous", "2026-12-07", 99, ErrNotMonotone},
		{"higher than next", "2026-12-01", 101, ErrNotMonotone},
		{"duplicate", "2026-12-05", 100, ErrDuplicate},
	}
	for _, c := range cases {
		if _, err := s.Add(c.date, c.value); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v want %v", c.name, err, c.want)
		}
	}
	// the failed attempts must not have stored anything
	if got, _ := s.List(); len(got) != 1 {
		t.Errorf("expected only the first reading, got %+v", got)
	}
}

func TestSQLInjectionStringIsJustABadDate(t *testing.T) {
	s := newStore(t)
	if _, err := s.Add("2026-12-01'); DROP TABLE readings;--", 1); !errors.Is(err, ErrBadDate) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.List(); err != nil {
		t.Fatalf("table must still exist: %v", err)
	}
}

func TestDelete(t *testing.T) {
	s := newStore(t)
	r, _ := s.Add("2026-12-01", 100)
	if err := s.Delete(r.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestMigrateIsIdempotent(t *testing.T) {
	s := newStore(t)
	if err := s.migrate(); err != nil {
		t.Fatal(err)
	}
}

func TestSeedDemoOnlyWhenEmptyAndClearKeepsUserRows(t *testing.T) {
	s := newStore(t)
	n, err := s.SeedDemo()
	if err != nil || n != 31 {
		t.Fatalf("seed: %d %v", n, err)
	}
	if _, err := s.SeedDemo(); !errors.Is(err, ErrNotEmpty) {
		t.Fatalf("second seed: %v", err)
	}
	// the user adds their own real reading on top (later and higher than the demo data)
	list, _ := s.List()
	last := list[len(list)-1]
	if _, err := s.Add("2026-12-17", last.Value+1); err != nil {
		t.Fatalf("add own reading: %v", err)
	}
	removed, err := s.ClearDemo()
	if err != nil || removed != 31 {
		t.Fatalf("clear: %d %v", removed, err)
	}
	left, _ := s.List()
	if len(left) != 1 || left[0].Demo {
		t.Fatalf("only the user's row should remain: %+v", left)
	}
}

// The demo household must really contain what the UI tells the user about:
// a spike and a sustained rise at the end.
func TestDemoDataProducesTheAdvertisedFindings(t *testing.T) {
	var rs []analysis.Reading
	for _, d := range DemoReadings(fixedNow()) {
		rs = append(rs, analysis.Reading{Date: d.Date, Value: d.Value})
	}
	res := analysis.Analyze(rs)
	var spike, rise bool
	for _, f := range res.Findings {
		spike = spike || f.Type == "spike"
		rise = rise || f.Type == "sustained_rise"
	}
	if !res.Enough || !spike || !rise {
		t.Fatalf("demo should show a spike and a sustained rise, got %+v", res.Findings)
	}
}
