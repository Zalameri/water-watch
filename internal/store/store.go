// Package store keeps meter readings in SQLite (pure-Go driver, no cgo).
// Every query is parameterised; the schema is created idempotently.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const dateLayout = "2006-01-02"

// Validation errors the HTTP layer maps to 4xx answers.
var (
	ErrBadDate     = errors.New("date must look like 2026-01-31")
	ErrFutureDate  = errors.New("date is in the future")
	ErrBadValue    = errors.New("reading must be a number between 0 and 10000000")
	ErrNotMonotone = errors.New("a meter only counts up: this reading does not fit between its neighbours")
	ErrDuplicate   = errors.New("there is already a reading for this date")
	ErrNotFound    = errors.New("reading not found")
	ErrNotEmpty    = errors.New("demo data can only be loaded into an empty database")
)

// Reading is a stored meter reading.
type Reading struct {
	ID    int64   `json:"id"`
	Date  string  `json:"date"`
	Value float64 `json:"value"`
	Demo  bool    `json:"demo"`
}

// Store wraps the database and a clock (injected so tests are deterministic).
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open opens (or creates) the database at path; use ":memory:" for tests.
func Open(path string, now func() time.Time) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // keeps ":memory:" on one connection and serialises writes
	if now == nil {
		now = time.Now
	}
	s := &Store{db: db, now: now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) migrate() error {
	_, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS readings (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		date TEXT NOT NULL UNIQUE,
		value REAL NOT NULL CHECK (value >= 0),
		demo INTEGER NOT NULL DEFAULT 0
	)`)
	return err
}

// Close closes the database.
func (s *Store) Close() error { return s.db.Close() }

// List returns all readings ordered by date.
func (s *Store) List() ([]Reading, error) {
	rows, err := s.db.Query(`SELECT id, date, value, demo FROM readings ORDER BY date`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Reading{}
	for rows.Next() {
		var r Reading
		var demo int
		if err := rows.Scan(&r.ID, &r.Date, &r.Value, &demo); err != nil {
			return nil, err
		}
		r.Demo = demo == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// Add validates and stores a reading.
func (s *Store) Add(date string, value float64) (Reading, error) {
	return s.add(date, value, false)
}

func (s *Store) add(date string, value float64, demo bool) (Reading, error) {
	d, err := time.Parse(dateLayout, date)
	if err != nil {
		return Reading{}, ErrBadDate
	}
	if d.After(s.now().AddDate(0, 0, 1)) { // one day of slack for time zones
		return Reading{}, ErrFutureDate
	}
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 || value > 10_000_000 {
		return Reading{}, ErrBadValue
	}
	// A cumulative meter never goes down: check the neighbours on both sides.
	var prev, next sql.NullFloat64
	if err := s.db.QueryRow(`SELECT value FROM readings WHERE date < ? ORDER BY date DESC LIMIT 1`, date).Scan(&prev); err != nil && err != sql.ErrNoRows {
		return Reading{}, err
	}
	if err := s.db.QueryRow(`SELECT value FROM readings WHERE date > ? ORDER BY date ASC LIMIT 1`, date).Scan(&next); err != nil && err != sql.ErrNoRows {
		return Reading{}, err
	}
	if (prev.Valid && value < prev.Float64) || (next.Valid && value > next.Float64) {
		return Reading{}, ErrNotMonotone
	}
	flag := 0
	if demo {
		flag = 1
	}
	res, err := s.db.Exec(`INSERT INTO readings (date, value, demo) VALUES (?, ?, ?)`, date, value, flag)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return Reading{}, ErrDuplicate
		}
		return Reading{}, err
	}
	id, _ := res.LastInsertId()
	return Reading{ID: id, Date: date, Value: value, Demo: demo}, nil
}

// Delete removes one reading by id.
func (s *Store) Delete(id int64) error {
	res, err := s.db.Exec(`DELETE FROM readings WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SeedDemo loads the demo household, only into an empty database.
func (s *Store) SeedDemo() (int, error) {
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM readings`).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrNotEmpty
	}
	count := 0
	for _, r := range DemoReadings(s.now()) {
		if _, err := s.add(r.Date, r.Value, true); err != nil {
			return count, fmt.Errorf("demo reading %s: %w", r.Date, err)
		}
		count++
	}
	return count, nil
}

// ClearDemo removes only the rows that came from the demo, never the user's own.
func (s *Store) ClearDemo() (int64, error) {
	res, err := s.db.Exec(`DELETE FROM readings WHERE demo = ?`, 1)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// DemoReadings builds a made-up household (clearly labelled demo in the UI):
// a readings every 3 days for 90 days, normal use about 0.5 m3/day with a
// bit more at weekends, one visitor-weekend spike, and a slow leak in the
// last 12 days. The numbers are generated, not real measurements.
func DemoReadings(now time.Time) []struct {
	Date  string
	Value float64
} {
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -90)
	wiggle := []float64{0.00, 0.03, -0.02, 0.04, -0.03, 0.01, 0.02, -0.01, 0.03}
	out := []struct {
		Date  string
		Value float64
	}{{start.Format(dateLayout), 412.300}}
	v := 412.300
	for i := 1; i <= 30; i++ {
		perDay := 0.50 + wiggle[i%len(wiggle)]
		if i == 12 {
			perDay = 1.45 // guests staying: one high interval
		}
		if i >= 27 {
			perDay += 0.42 // leak: constantly higher, no normal ups and downs
		}
		v += perDay * 3
		out = append(out, struct {
			Date  string
			Value float64
		}{start.AddDate(0, 0, i*3).Format(dateLayout), math.Round(v*1000) / 1000})
	}
	return out
}
