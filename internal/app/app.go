// Package app handles Telegram updates: inline queries, chosen results and /start.
package app

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/inline"
	"github.com/dllz/black_gif_bot/internal/klipy"
	"github.com/dllz/black_gif_bot/internal/stats"
)

// Klipy is the part of the KLIPY client the bot uses.
type Klipy interface {
	Search(ctx context.Context, kind klipy.Kind, q klipy.Query) (*klipy.Page, error)
	Trending(ctx context.Context, kind klipy.Kind, q klipy.Query) (*klipy.Page, error)
	Recent(ctx context.Context, kind klipy.Kind, q klipy.Query) (*klipy.Page, error)
	Share(ctx context.Context, kind klipy.Kind, slug, customerID, query string) error
}

// Telegram is the part of the Bot API the handlers use.
type Telegram interface {
	AnswerInlineQuery(ctx context.Context, params *bot.AnswerInlineQueryParams) (bool, error)
	SendMessage(ctx context.Context, params *bot.SendMessageParams) (*models.Message, error)
}

// Options configures an App.
type Options struct {
	Username       string // the bot's @username, without @
	CustomerIDSalt string
	PageSize       int
	// Locale is a country code (us, gb, de) sent to KLIPY with every search; empty lets KLIPY decide.
	// Telegram only gives the user's language, which KLIPY doesn't accept here.
	Locale    string
	Thumbnail string // GIF result thumbnails: jpg, gif or mp4
	// AnimatedThumbs caps animated thumbnails per page; the rest are JPEG stills. 0 = no cap.
	AnimatedThumbs int
	CacheTime      time.Duration
	// Debounce waits this long after a user's first-page query before searching; a newer query
	// from the same user replaces it. 0 searches on every query.
	Debounce time.Duration
	// Stats records anonymous usage; nil records nothing.
	Stats *stats.Store
	// Admins may use /stats (Telegram user ids).
	Admins []int64
	Log    *slog.Logger
}

// App holds the handlers' dependencies.
type App struct {
	tg    Telegram
	klipy Klipy
	opt   Options
	ids   *inline.IDs
	log   *slog.Logger

	shares chan struct{} // limits concurrent share calls
	wg     sync.WaitGroup

	mu      sync.Mutex
	seq     uint64
	pending map[int64]pendingQuery // user id -> their latest debounced query
}

type pendingQuery struct {
	seq    uint64
	cancel context.CancelFunc
}

// New creates an App.
func New(tg Telegram, k Klipy, opt Options) *App {
	if opt.Log == nil {
		opt.Log = slog.Default()
	}
	if opt.PageSize == 0 {
		opt.PageSize = 50
	}
	ids := inline.NewIDs(10000)
	ids.Thumbnail = opt.Thumbnail
	ids.AnimatedLimit = opt.AnimatedThumbs
	return &App{tg: tg, klipy: k, opt: opt, ids: ids, log: opt.Log, shares: make(chan struct{}, 32),
		pending: map[int64]pendingQuery{}}
}

// Handle is the bot's default handler.
func (a *App) Handle(ctx context.Context, _ *bot.Bot, u *models.Update) {
	switch {
	case u.InlineQuery != nil:
		a.inlineQuery(ctx, u.InlineQuery)
	case u.ChosenInlineResult != nil:
		a.chosen(u.ChosenInlineResult)
	case u.Message != nil:
		a.message(ctx, u.Message)
	}
}

// Wait blocks until pending share calls finish.
func (a *App) Wait() { a.wg.Wait() }

func (a *App) inlineQuery(ctx context.Context, q *models.InlineQuery) {
	// Only first pages are typing; scrolling to the next page is answered straight away.
	if a.opt.Debounce > 0 && q.From != nil && q.Offset == "" {
		var done func()
		var ok bool
		ctx, done, ok = a.debounce(ctx, q.From.ID)
		defer done()
		if !ok {
			return // the user kept typing; Telegram drops the stale query
		}
	}

	req := inline.Parse(q.Query)
	empty := req.Text == ""
	cur := inline.ParseOffset(q.Offset, req.Start())
	kq := klipy.Query{Text: req.Text, Page: cur.Page, PerPage: a.opt.PageSize, Locale: a.opt.Locale}
	if q.From != nil {
		kq.CustomerID = inline.CustomerID(a.opt.CustomerIDSalt, q.From.ID)
	}

	results, next, err := a.fetch(ctx, req.Kind, cur, kq, req.Thumb)
	if err != nil && ctx.Err() != nil {
		a.log.Debug("inline query superseded", "kind", req.Kind)
		return
	}
	params := &bot.AnswerInlineQueryParams{
		InlineQueryID: q.ID,
		Results:       results,
		NextOffset:    next,
		CacheTime:     int(a.opt.CacheTime / time.Second),
		DisableCache:  a.opt.CacheTime == 0,
		IsPersonal:    empty, // recents differ per user
	}
	if err != nil {
		level := slog.LevelWarn
		if errors.Is(err, context.Canceled) {
			level = slog.LevelDebug
		}
		a.log.Log(ctx, level, "klipy", "kind", req.Kind, "err", err)
		params.Results = []models.InlineQueryResult{}
		params.NextOffset = ""
		params.CacheTime, params.DisableCache = 0, true
		params.Button = &models.InlineQueryResultsButton{Text: "KLIPY is not answering, try again soon", StartParameter: "busy"}
	}
	a.recordQuery(q, req, err != nil)
	if _, err := a.tg.AnswerInlineQuery(ctx, params); err != nil {
		a.log.Warn("answer inline query", "err", err)
		return
	}
	// No query text: what users search stays out of the logs.
	a.log.Debug("inline query", "kind", req.Kind, "offset", q.Offset, "results", len(params.Results), "next", params.NextOffset)
}

// debounce waits out a.opt.Debounce, giving up when a newer query from the same user arrives.
// The returned context is cancelled by that newer query too, which stops a search already running.
// done must always be called.
func (a *App) debounce(ctx context.Context, user int64) (context.Context, func(), bool) {
	ctx, cancel := context.WithCancel(ctx)
	a.mu.Lock()
	a.seq++
	seq := a.seq
	if prev, ok := a.pending[user]; ok {
		prev.cancel()
	}
	a.pending[user] = pendingQuery{seq: seq, cancel: cancel}
	a.mu.Unlock()

	done := func() {
		cancel()
		a.mu.Lock()
		if p, ok := a.pending[user]; ok && p.seq == seq {
			delete(a.pending, user)
		}
		a.mu.Unlock()
	}
	t := time.NewTimer(a.opt.Debounce)
	defer t.Stop()
	select {
	case <-t.C:
		return ctx, done, true
	case <-ctx.Done():
		return ctx, done, false
	}
}

// fetch loads one page. For an empty query it walks the user's recents first, then trending.
func (a *App) fetch(ctx context.Context, kind klipy.Kind, cur inline.Cursor, q klipy.Query, thumb string) ([]models.InlineQueryResult, string, error) {
	if cur.Source == inline.SourceRecent {
		page, err := a.klipy.Recent(ctx, kind, q)
		if err != nil {
			a.log.Debug("recents failed, showing trending", "err", err)
		} else if res := a.ids.Results(kind, cur.Source, page.Items, thumb); len(res) > 0 {
			next := inline.Cursor{Source: inline.SourceTrending, Page: 1}
			if page.HasNext {
				next = inline.Cursor{Source: inline.SourceRecent, Page: cur.Page + 1}
			}
			return res, next.String(), nil
		}
		cur = inline.Cursor{Source: inline.SourceTrending, Page: 1}
		q.Page = 1
	}

	var page *klipy.Page
	var err error
	if cur.Source == inline.SourceTrending {
		page, err = a.klipy.Trending(ctx, kind, q)
	} else {
		page, err = a.klipy.Search(ctx, kind, q)
	}
	if err != nil {
		return nil, "", err
	}
	next := ""
	if page.HasNext && len(page.Items) > 0 {
		next = inline.Cursor{Source: cur.Source, Page: cur.Page + 1}.String()
	}
	return a.ids.Results(kind, cur.Source, page.Items, thumb), next, nil
}

// chosen tells KLIPY what was sent, which feeds the user's recents. It never blocks the update loop.
func (a *App) chosen(r *models.ChosenInlineResult) {
	kind, slug, ok := a.ids.Resolve(r.ResultID)
	if !ok {
		a.log.Debug("chosen result not resolvable", "id", r.ResultID)
		return
	}
	a.record(r.From.ID, stats.Sent(string(kind)))
	select {
	case a.shares <- struct{}{}:
	default:
		a.log.Debug("too many share calls in flight, skipping one")
		return
	}
	customer := inline.CustomerID(a.opt.CustomerIDSalt, r.From.ID)
	query := inline.Parse(r.Query).Text
	a.wg.Add(1)
	go func() {
		defer a.wg.Done()
		defer func() { <-a.shares }()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := a.klipy.Share(ctx, kind, slug, customer, query); err != nil {
			a.log.Warn("klipy share", "kind", kind, "err", err)
			return
		}
		a.log.Debug("shared", "kind", kind, "slug", slug)
	}()
}

func (a *App) message(ctx context.Context, m *models.Message) {
	if m.Chat.Type != models.ChatTypePrivate {
		return
	}
	cmd, _, _ := strings.Cut(strings.TrimSpace(m.Text), " ")
	cmd, at, _ := strings.Cut(cmd, "@")
	if at != "" && !strings.EqualFold(at, a.opt.Username) {
		return
	}
	switch strings.ToLower(cmd) {
	case "/start", "/help":
	case "/stats":
		if m.From != nil && a.isAdmin(m.From.ID) {
			a.sendStats(ctx, m.Chat.ID)
		}
		return
	default:
		return
	}
	if m.From != nil {
		a.record(m.From.ID, stats.Start)
	}
	empty := ""
	_, err := a.tg.SendMessage(ctx, &bot.SendMessageParams{
		ChatID:    m.Chat.ID,
		Text:      HelpText(a.opt.Username),
		ParseMode: models.ParseModeHTML,
		ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: "Try it here", SwitchInlineQueryCurrentChat: &empty}},
			{{Text: "Send one in another chat", SwitchInlineQuery: &empty}},
		}},
	})
	if err != nil {
		a.log.Warn("send help", "err", err)
	}
}
