package app

import (
	"context"
	"slices"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/inline"
	"github.com/dllz/black_gif_bot/internal/stats"
)

// recordQuery counts an answered inline query. Only first pages count as searches.
func (a *App) recordQuery(q *models.InlineQuery, req inline.Request, failed bool) {
	var metrics []string
	switch {
	case q.Offset != "":
		metrics = append(metrics, stats.Page)
	case req.Text == "" && req.Trending:
		metrics = append(metrics, stats.Trending)
	case req.Text == "":
		metrics = append(metrics, stats.Browse)
	default:
		metrics = append(metrics, stats.Search(string(req.Kind)))
	}
	if q.Offset == "" {
		if q.ChatType != "" {
			metrics = append(metrics, stats.Chat(q.ChatType))
		}
		if req.Thumb != "" {
			metrics = append(metrics, stats.Thumb(req.Thumb))
		}
	}
	if failed {
		metrics = append(metrics, stats.KlipyError)
	}
	var user int64
	if q.From != nil {
		user = q.From.ID
	}
	a.record(user, metrics...)
}

// record stores metrics for a Telegram user (0 = none); the id is stored only as a salted hash.
func (a *App) record(userID int64, metrics ...string) {
	if a.opt.Stats == nil {
		return
	}
	user := ""
	if userID != 0 {
		user = inline.CustomerID(a.opt.CustomerIDSalt, userID)
	}
	// Not the update's context: a superseded query is still worth counting once answered.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := a.opt.Stats.Record(ctx, time.Now(), user, metrics...); err != nil {
		a.log.Warn("stats", "err", err)
	}
}

func (a *App) isAdmin(userID int64) bool { return slices.Contains(a.opt.Admins, userID) }

func (a *App) sendStats(ctx context.Context, chatID int64) {
	text := "Stats are off: set STATS_DB to a writable file, e.g. /config/stats.db."
	if a.opt.Stats != nil {
		r, err := a.opt.Stats.Report(ctx, time.Now())
		if err != nil {
			a.log.Warn("stats report", "err", err)
			text = "Couldn't read the stats, see the bot's log."
		} else {
			text = r.HTML()
		}
	}
	if _, err := a.tg.SendMessage(ctx, &bot.SendMessageParams{ChatID: chatID, Text: text, ParseMode: models.ParseModeHTML}); err != nil {
		a.log.Warn("send stats", "err", err)
	}
}
