// Package store persists outages and scraper status in SQLite.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/tavomoya/cortes-programados-api/internal/outage"
)

const schema = `
CREATE TABLE IF NOT EXISTS outages (
	id TEXT NOT NULL,
	source_url TEXT NOT NULL,
	company TEXT NOT NULL,
	province TEXT NOT NULL,
	municipality TEXT NOT NULL,
	circuit TEXT NOT NULL,
	sectors TEXT NOT NULL,
	reason TEXT NOT NULL,
	starts_at INTEGER NOT NULL,
	ends_at INTEGER NOT NULL,
	search TEXT NOT NULL,
	PRIMARY KEY (id, source_url)
);
CREATE INDEX IF NOT EXISTS outages_time ON outages (starts_at, ends_at);
CREATE TABLE IF NOT EXISTS sources (
	company TEXT PRIMARY KEY,
	last_attempt INTEGER NOT NULL,
	last_success INTEGER,
	last_error TEXT NOT NULL
);`

type Store struct{ db *sql.DB }

func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", path+"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	// One connection: SQLite has a single writer, and ":memory:" databases
	// are private to their connection.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	return &Store{db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

// ReplaceSource makes outages the full content of one published announcement.
// Replacing, rather than only adding, drops outages that the distributor
// removed or rescheduled in a later edit of the same announcement.
func (s *Store) ReplaceSource(ctx context.Context, sourceURL string, outages []outage.Outage) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM outages WHERE source_url = ?`, sourceURL); err != nil {
		return err
	}
	for _, o := range outages {
		sectors, err := json.Marshal(o.Sectors)
		if err != nil {
			return err
		}
		search := outage.Fold(strings.Join([]string{
			o.Province, o.Municipality, o.Circuit, strings.Join(o.Sectors, " | "),
		}, " | "))
		_, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO outages
			(id, source_url, company, province, municipality, circuit, sectors, reason, starts_at, ends_at, search)
			VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
			o.Key(), sourceURL, o.Company, o.Province, o.Municipality, o.Circuit,
			string(sectors), o.Reason, o.Start.Unix(), o.End.Unix(), search)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Filter selects outages that overlap [From, To). Empty fields match all.
type Filter struct {
	From, To time.Time
	Company  string
	Province string
	Query    string
}

func (s *Store) Outages(ctx context.Context, f Filter) ([]outage.Outage, error) {
	q := `SELECT id, company, province, municipality, circuit, sectors, reason,
		starts_at, ends_at, MAX(source_url) FROM outages WHERE ends_at > ? AND starts_at < ?`
	args := []any{f.From.Unix(), f.To.Unix()}
	if f.Company != "" {
		q += ` AND company = ? COLLATE NOCASE`
		args = append(args, f.Company)
	}
	if f.Province != "" {
		// The folded province is always the first field of search.
		q += ` AND substr(search, 1, ?) = ?`
		p := outage.Fold(f.Province) + " |"
		args = append(args, len([]rune(p)), p)
	}
	for _, word := range strings.Fields(outage.Fold(f.Query)) {
		q += ` AND instr(search, ?) > 0`
		args = append(args, word)
	}
	q += ` GROUP BY id ORDER BY starts_at, province, id`
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []outage.Outage{}
	for rows.Next() {
		var o outage.Outage
		var sectors string
		var start, end int64
		if err := rows.Scan(&o.ID, &o.Company, &o.Province, &o.Municipality, &o.Circuit,
			&sectors, &o.Reason, &start, &end, &o.SourceURL); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(sectors), &o.Sectors); err != nil {
			return nil, err
		}
		o.Start = time.Unix(start, 0).In(outage.Location)
		o.End = time.Unix(end, 0).In(outage.Location)
		out = append(out, o)
	}
	return out, rows.Err()
}

// SourceStatus says how fresh one distributor's data is.
type SourceStatus struct {
	Company     string     `json:"company"`
	LastAttempt time.Time  `json:"lastAttempt"`
	LastSuccess *time.Time `json:"lastSuccess"`
	OK          bool       `json:"ok"`
	Error       string     `json:"-"`
}

// RecordRun stores the outcome of a scrape; runErr is nil on success.
func (s *Store) RecordRun(ctx context.Context, company string, at time.Time, runErr error) error {
	var success any
	msg := ""
	if runErr == nil {
		success = at.Unix()
	} else {
		msg = runErr.Error()
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO sources (company, last_attempt, last_success, last_error)
		VALUES (?,?,?,?) ON CONFLICT (company) DO UPDATE SET
		last_attempt = excluded.last_attempt,
		last_success = COALESCE(excluded.last_success, last_success),
		last_error = excluded.last_error`, company, at.Unix(), success, msg)
	return err
}

func (s *Store) Sources(ctx context.Context) ([]SourceStatus, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT company, last_attempt, last_success, last_error FROM sources ORDER BY company`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SourceStatus{}
	for rows.Next() {
		var st SourceStatus
		var attempt int64
		var success sql.NullInt64
		if err := rows.Scan(&st.Company, &attempt, &success, &st.Error); err != nil {
			return nil, err
		}
		st.LastAttempt = time.Unix(attempt, 0).In(outage.Location)
		if success.Valid {
			t := time.Unix(success.Int64, 0).In(outage.Location)
			st.LastSuccess = &t
		}
		st.OK = st.Error == ""
		out = append(out, st)
	}
	return out, rows.Err()
}
