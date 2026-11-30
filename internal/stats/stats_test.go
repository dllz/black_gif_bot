package stats

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRecordAndReport(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -20)
	ancient := now.AddDate(0, 0, -60)

	rec := func(at time.Time, user string, m ...string) {
		t.Helper()
		if err := s.Record(ctx, at, user, m...); err != nil {
			t.Fatal(err)
		}
	}
	rec(ancient, "a", Search("gifs"))
	rec(old, "b", Search("gifs"), Chat("group"))
	rec(now, "a", Search("stickers"), Thumb("jpg"))
	rec(now, "a", Page)
	rec(now, "c", Sent("gifs"))
	rec(now, "", KlipyError)

	r, err := s.Report(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if r.Users != 3 || r.New7 != 1 || r.ActiveToday != 2 || r.Active7 != 2 || r.Active30 != 3 {
		t.Fatalf("users %+v", r)
	}
	if Searches(r.Total) != 3 || Searches(r.Last7) != 1 || r.Last7[Thumb("jpg")] != 1 || r.Total[Chat("group")] != 1 ||
		SentTotal(r.Last7) != 1 || r.Last7[KlipyError] != 1 || r.Last7[Page] != 1 {
		t.Fatalf("counts %+v %+v", r.Last7, r.Total)
	}
	if len(r.Days) != 7 || r.Days[0].Active != 2 || Searches(r.Days[0].Counts) != 1 {
		t.Fatalf("days %+v", r.Days)
	}
	html := r.HTML()
	for _, want := range []string{"3 total", "2 today", "2026-11-30", ".j stills"} {
		if !strings.Contains(html, want) {
			t.Errorf("report misses %q:\n%s", want, html)
		}
	}
}

func TestPruneKeepsUsers(t *testing.T) {
	ctx := context.Background()
	s, err := Open(filepath.Join(t.TempDir(), "stats.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	_ = s.Record(ctx, now.AddDate(0, 0, -100), "old")
	_ = s.Record(ctx, now, "new")
	var active, users int
	_ = s.db.QueryRow("SELECT COUNT(*) FROM active").Scan(&active)
	_ = s.db.QueryRow("SELECT COUNT(*) FROM users").Scan(&users)
	if active != 1 || users != 2 {
		t.Fatalf("active %d users %d", active, users)
	}
}

func TestNilStore(t *testing.T) {
	var s *Store
	if err := s.Record(context.Background(), time.Now(), "x", Page); err != nil || s.Close() != nil {
		t.Fatal("nil store should do nothing")
	}
}
