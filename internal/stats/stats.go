// Package stats keeps anonymous usage counts in SQLite: hashed user ids and daily counters.
// No search text, chat ids or names are stored.
package stats

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	_ "modernc.org/sqlite" // pure-Go SQLite driver, works in the static distroless image
)

// Metric names. Searches and browses count first pages only; later pages count as Page.
const (
	Browse     = "browse"   // empty query: recents, then trending
	Trending   = "trending" // .t on its own: trending only
	Page       = "page"     // a next page while scrolling
	KlipyError = "klipy_error"
	Start      = "start" // /start or /help
)

// Thumb is the metric for a preview override: jpg (.j), gif (.g) or mp4 (.m).
func Thumb(format string) string { return "thumb." + format }

// Search is the metric for a first-page search of a kind (gifs, stickers, clips).
func Search(kind string) string { return "search." + kind }

// Sent is the metric for a chosen result of a kind.
func Sent(kind string) string { return "sent." + kind }

// Chat is the metric for the chat type a search came from (sender, private, group, supergroup, channel).
func Chat(chatType string) string { return "chat." + chatType }

const schema = `
CREATE TABLE IF NOT EXISTS users (
	hash      TEXT PRIMARY KEY,
	first_day TEXT NOT NULL,
	last_day  TEXT NOT NULL
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS active (
	day  TEXT NOT NULL,
	hash TEXT NOT NULL,
	PRIMARY KEY (day, hash)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS counts (
	day    TEXT NOT NULL,
	metric TEXT NOT NULL,
	n      INTEGER NOT NULL,
	PRIMARY KEY (day, metric)
) WITHOUT ROWID;
`

const dayFormat = "2006-01-02"

// keepActiveDays is how long per-day user activity is kept; totals and last-seen days stay.
const keepActiveDays = 35

// Store is the stats database. A nil *Store records nothing, so stats can be turned off.
type Store struct {
	db *sql.DB

	mu        sync.Mutex
	prunedDay string
}

// Open opens or creates the database at path.
func Open(path string) (*Store, error) {
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("create tables in %s: %w", path, err)
	}
	return &Store{db: db}, nil
}

// Close closes the database.
func (s *Store) Close() error {
	if s == nil {
		return nil
	}
	return s.db.Close()
}

// Record adds one to each metric for now's day and, when user (a hashed id) isn't empty,
// marks that user as active today.
func (s *Store) Record(ctx context.Context, now time.Time, user string, metrics ...string) error {
	if s == nil {
		return nil
	}
	day := now.Format(dayFormat)
	if err := s.pruneOnce(ctx, now); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if user != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO users (hash, first_day, last_day) VALUES (?, ?, ?)
			ON CONFLICT (hash) DO UPDATE SET last_day = excluded.last_day`, user, day, day); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO active (day, hash) VALUES (?, ?)`, day, user); err != nil {
			return err
		}
	}
	for _, m := range metrics {
		if _, err := tx.ExecContext(ctx, `INSERT INTO counts (day, metric, n) VALUES (?, ?, 1)
			ON CONFLICT (day, metric) DO UPDATE SET n = n + 1`, day, m); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// pruneOnce drops old per-day activity, at most once a day.
func (s *Store) pruneOnce(ctx context.Context, now time.Time) error {
	day := now.Format(dayFormat)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.prunedDay == day {
		return nil
	}
	cutoff := now.AddDate(0, 0, -keepActiveDays).Format(dayFormat)
	if _, err := s.db.ExecContext(ctx, `DELETE FROM active WHERE day < ?`, cutoff); err != nil {
		return err
	}
	s.prunedDay = day
	return nil
}

// Day is one day's numbers.
type Day struct {
	Day    string
	Active int
	Counts map[string]int
}

// Report is what /stats shows.
type Report struct {
	Users                          int // all time
	New7                           int // first seen in the last 7 days
	ActiveToday, Active7, Active30 int
	Days                           []Day          // the last 7 days, newest first
	Last7, Total                   map[string]int // metric sums
}

// Report reads the numbers as of now.
func (s *Store) Report(ctx context.Context, now time.Time) (*Report, error) {
	if s == nil {
		return nil, fmt.Errorf("stats are off")
	}
	day := func(back int) string { return now.AddDate(0, 0, -back).Format(dayFormat) }
	r := &Report{}
	counts := []struct {
		dst   *int
		query string
		arg   string
	}{
		{&r.Users, `SELECT COUNT(*) FROM users WHERE first_day >= ?`, ""},
		{&r.New7, `SELECT COUNT(*) FROM users WHERE first_day >= ?`, day(6)},
		{&r.ActiveToday, `SELECT COUNT(*) FROM users WHERE last_day >= ?`, day(0)},
		{&r.Active7, `SELECT COUNT(*) FROM users WHERE last_day >= ?`, day(6)},
		{&r.Active30, `SELECT COUNT(*) FROM users WHERE last_day >= ?`, day(29)},
	}
	for _, c := range counts {
		if err := s.db.QueryRowContext(ctx, c.query, c.arg).Scan(c.dst); err != nil {
			return nil, err
		}
	}
	var err error
	if r.Total, err = s.sums(ctx, `SELECT metric, SUM(n) FROM counts WHERE day >= ? GROUP BY metric`, ""); err != nil {
		return nil, err
	}
	if r.Last7, err = s.sums(ctx, `SELECT metric, SUM(n) FROM counts WHERE day >= ? GROUP BY metric`, day(6)); err != nil {
		return nil, err
	}
	for back := 0; back < 7; back++ {
		d := Day{Day: day(back)}
		if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM active WHERE day = ?`, d.Day).Scan(&d.Active); err != nil {
			return nil, err
		}
		if d.Counts, err = s.sums(ctx, `SELECT metric, n FROM counts WHERE day = ?`, d.Day); err != nil {
			return nil, err
		}
		r.Days = append(r.Days, d)
	}
	return r, nil
}

func (s *Store) sums(ctx context.Context, query, arg string) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx, query, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			return nil, err
		}
		out[m] = n
	}
	return out, rows.Err()
}
