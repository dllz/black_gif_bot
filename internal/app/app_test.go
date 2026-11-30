package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/inline"
	"github.com/dllz/black_gif_bot/internal/klipy"
	"github.com/dllz/black_gif_bot/internal/stats"
)

type call struct {
	method string
	kind   klipy.Kind
	q      klipy.Query
}

type fakeKlipy struct {
	mu     sync.Mutex
	calls  []call
	pages  map[string]*klipy.Page // method -> page
	err    error
	shared chan [4]string
}

func (f *fakeKlipy) page(m string, k klipy.Kind, q klipy.Query) (*klipy.Page, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call{m, k, q})
	if f.err != nil {
		return nil, f.err
	}
	if p := f.pages[m]; p != nil {
		return p, nil
	}
	return &klipy.Page{}, nil
}
func (f *fakeKlipy) Search(_ context.Context, k klipy.Kind, q klipy.Query) (*klipy.Page, error) {
	return f.page("search", k, q)
}
func (f *fakeKlipy) Trending(_ context.Context, k klipy.Kind, q klipy.Query) (*klipy.Page, error) {
	return f.page("trending", k, q)
}
func (f *fakeKlipy) Recent(_ context.Context, k klipy.Kind, q klipy.Query) (*klipy.Page, error) {
	return f.page("recent", k, q)
}
func (f *fakeKlipy) Share(_ context.Context, k klipy.Kind, slug, cust, q string) error {
	f.shared <- [4]string{string(k), slug, cust, q}
	return nil
}

type fakeTG struct {
	mu      sync.Mutex
	answers []*bot.AnswerInlineQueryParams
	sent    []*bot.SendMessageParams
}

func (f *fakeTG) AnswerInlineQuery(_ context.Context, p *bot.AnswerInlineQueryParams) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.answers = append(f.answers, p)
	return true, nil
}
func (f *fakeTG) SendMessage(_ context.Context, p *bot.SendMessageParams) (*models.Message, error) {
	f.sent = append(f.sent, p)
	return &models.Message{}, nil
}

func gif(slug string) klipy.Item {
	return klipy.Item{Slug: slug, Type: "gif", Files: map[string]map[string]klipy.Media{
		"md": {"mp4": {URL: "https://x/" + slug + ".mp4"}}, "xs": {"jpg": {URL: "https://x/" + slug + ".jpg"}},
	}}
}

func setup() (*App, *fakeTG, *fakeKlipy) {
	tg := &fakeTG{}
	k := &fakeKlipy{pages: map[string]*klipy.Page{}, shared: make(chan [4]string, 4)}
	a := New(tg, k, Options{Username: "testbot", CustomerIDSalt: "salt", PageSize: 30, Locale: "us", CacheTime: 300e9,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return a, tg, k
}

func query(text, offset string) *models.Update {
	return userQuery(7, text, offset)
}

func userQuery(user int64, text, offset string) *models.Update {
	return &models.Update{InlineQuery: &models.InlineQuery{ID: "q-" + text, Query: text, Offset: offset,
		From: &models.User{ID: user, LanguageCode: "en"}}}
}

// typeQueries sends each update in its own goroutine, like the bot library does, gap apart.
func typeQueries(a *App, gap time.Duration, updates ...*models.Update) {
	var wg sync.WaitGroup
	for _, u := range updates {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.Handle(context.Background(), nil, u)
		}()
		time.Sleep(gap)
	}
	wg.Wait()
}

func TestDebounceKeepsLatest(t *testing.T) {
	a, tg, k := setup()
	a.opt.Debounce = 100 * time.Millisecond
	typeQueries(a, 10*time.Millisecond, query("c", ""), query("ca", ""), query("cat", ""), userQuery(8, "dog", ""))
	texts := map[string]bool{}
	for _, c := range k.calls {
		texts[c.q.Text] = true
	}
	if len(k.calls) != 2 || !texts["cat"] || !texts["dog"] {
		t.Fatalf("searched %+v", k.calls)
	}
	if len(tg.answers) != 2 {
		t.Fatalf("%d answers", len(tg.answers))
	}
	if len(a.pending) != 0 {
		t.Fatalf("pending not cleaned up: %v", a.pending)
	}
}

func TestDebounceSkipsNextPage(t *testing.T) {
	a, tg, k := setup()
	a.opt.Debounce = time.Hour
	a.Handle(context.Background(), nil, query("cat", "q2"))
	if len(k.calls) != 1 || len(tg.answers) != 1 {
		t.Fatalf("calls %d answers %d", len(k.calls), len(tg.answers))
	}
}

func TestSearch(t *testing.T) {
	a, tg, k := setup()
	k.pages["search"] = &klipy.Page{Items: []klipy.Item{gif("a"), gif("b")}, HasNext: true}
	a.Handle(context.Background(), nil, query(".s cat", "q2"))
	c := k.calls[0]
	if c.method != "search" || c.kind != klipy.Stickers || c.q.Text != "cat" || c.q.Page != 2 || c.q.PerPage != 30 ||
		c.q.Locale != "us" || c.q.CustomerID != inline.CustomerID("salt", 7) {
		t.Fatalf("%+v", c)
	}
	ans := tg.answers[0]
	// Stickers need a gif file; these items only have mp4, so they are skipped.
	if len(ans.Results) != 0 || ans.NextOffset != "q3" || ans.IsPersonal || ans.CacheTime != 300 {
		t.Fatalf("%+v", ans)
	}
}

func TestEmptyQueryRecentsThenTrending(t *testing.T) {
	a, tg, k := setup()
	k.pages["recent"] = &klipy.Page{Items: []klipy.Item{gif("r")}, HasNext: false}
	a.Handle(context.Background(), nil, query("", ""))
	ans := tg.answers[0]
	if len(ans.Results) != 1 || ans.NextOffset != "t1" || !ans.IsPersonal {
		t.Fatalf("%+v", ans)
	}
	k.pages["trending"] = &klipy.Page{Items: []klipy.Item{gif("t")}, HasNext: true}
	a.Handle(context.Background(), nil, query("", "t1"))
	if ans := tg.answers[1]; ans.NextOffset != "t2" || len(ans.Results) != 1 {
		t.Fatalf("%+v", ans)
	}
}

func TestEmptyRecentsFallBackToTrending(t *testing.T) {
	a, tg, k := setup()
	k.pages["trending"] = &klipy.Page{Items: []klipy.Item{gif("t")}, HasNext: true}
	a.Handle(context.Background(), nil, query("", ""))
	if len(k.calls) != 2 || k.calls[1].method != "trending" || k.calls[1].q.Page != 1 {
		t.Fatalf("%+v", k.calls)
	}
	if ans := tg.answers[0]; ans.NextOffset != "t2" || len(ans.Results) != 1 {
		t.Fatalf("%+v", ans)
	}
}

func TestStillPrefix(t *testing.T) {
	a, tg, k := setup()
	k.pages["search"] = &klipy.Page{Items: []klipy.Item{gif("a")}}
	a.opt.Thumbnail = "gif"
	a.Handle(context.Background(), nil, query(".j cat", ""))
	if k.calls[0].q.Text != "cat" {
		t.Fatalf("%+v", k.calls[0])
	}
	if m := tg.answers[0].Results[0].(*models.InlineQueryResultMpeg4Gif); m.ThumbnailMimeType != "image/jpeg" {
		t.Fatalf("%+v", m)
	}
}

func TestStats(t *testing.T) {
	a, tg, k := setup()
	st, err := stats.Open(t.TempDir() + "/stats.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a.opt.Stats, a.opt.Admins = st, []int64{99}
	k.pages["search"] = &klipy.Page{Items: []klipy.Item{gif("a")}}

	a.Handle(context.Background(), nil, query("cat", ""))
	a.Handle(context.Background(), nil, query("cat", "q2"))
	msg := func(from int64, text string) *models.Update {
		return &models.Update{Message: &models.Message{Text: text, From: &models.User{ID: from},
			Chat: models.Chat{ID: from, Type: models.ChatTypePrivate}}}
	}
	a.Handle(context.Background(), nil, msg(7, "/stats"))
	if len(tg.sent) != 0 {
		t.Fatal("non-admin got stats")
	}
	a.Handle(context.Background(), nil, msg(99, "/stats"))
	if len(tg.sent) != 1 || !strings.Contains(tg.sent[0].Text, "1 total") {
		t.Fatalf("%+v", tg.sent)
	}
	r, _ := st.Report(context.Background(), time.Now())
	if r.Total[stats.Search("gifs")] != 1 || r.Total[stats.Page] != 1 {
		t.Fatalf("%+v", r.Total)
	}
}

func TestTrendingOnly(t *testing.T) {
	a, tg, k := setup()
	k.pages["recent"] = &klipy.Page{Items: []klipy.Item{gif("r")}}
	k.pages["trending"] = &klipy.Page{Items: []klipy.Item{gif("t")}, HasNext: true}
	a.Handle(context.Background(), nil, query(".t", ""))
	if len(k.calls) != 1 || k.calls[0].method != "trending" || tg.answers[0].NextOffset != "t2" {
		t.Fatalf("%+v %+v", k.calls, tg.answers[0])
	}
	a.Handle(context.Background(), nil, query(".t", "t2"))
	if k.calls[1].method != "trending" || k.calls[1].q.Page != 2 {
		t.Fatalf("%+v", k.calls[1])
	}
}

func TestKlipyDown(t *testing.T) {
	a, tg, k := setup()
	k.err = errors.New("boom")
	a.Handle(context.Background(), nil, query("cat", ""))
	ans := tg.answers[0]
	if ans.Results == nil || len(ans.Results) != 0 || ans.Button == nil || !ans.DisableCache || ans.NextOffset != "" {
		t.Fatalf("%+v", ans)
	}
}

func TestChosenShares(t *testing.T) {
	a, _, k := setup()
	a.Handle(context.Background(), nil, &models.Update{ChosenInlineResult: &models.ChosenInlineResult{
		ResultID: "cq:spider", From: models.User{ID: 7}, Query: ".c spider man"}})
	got := <-k.shared
	a.Wait()
	if got != [4]string{"clips", "spider", inline.CustomerID("salt", 7), "spider man"} {
		t.Fatalf("%v", got)
	}
}

func TestHelp(t *testing.T) {
	a, tg, _ := setup()
	msg := func(text string, chat models.ChatType) *models.Update {
		return &models.Update{Message: &models.Message{Text: text, Chat: models.Chat{ID: 1, Type: chat}}}
	}
	a.Handle(context.Background(), nil, msg("/start", models.ChatTypePrivate))
	a.Handle(context.Background(), nil, msg("/help@TestBot", models.ChatTypePrivate))
	a.Handle(context.Background(), nil, msg("/help@otherbot", models.ChatTypePrivate))
	a.Handle(context.Background(), nil, msg("/start", models.ChatTypeGroup))
	a.Handle(context.Background(), nil, msg("hello", models.ChatTypePrivate))
	if len(tg.sent) != 2 || !strings.Contains(tg.sent[0].Text, "@testbot .s cat") {
		t.Fatalf("%d sent", len(tg.sent))
	}
}
