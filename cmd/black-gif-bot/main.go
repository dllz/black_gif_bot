// Command black-gif-bot runs an inline Telegram bot that searches KLIPY for GIFs, stickers and clips.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/app"
	"github.com/dllz/black_gif_bot/internal/config"
	"github.com/dllz/black_gif_bot/internal/klipy"
	"github.com/dllz/black_gif_bot/internal/stats"
)

func main() {
	if err := run(); err != nil {
		slog.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	log := newLogger(cfg.LogLevel)
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	kc := klipy.New(klipy.Options{
		BaseURL: cfg.KlipyBaseURL, APIKey: cfg.KlipyAPIKey, ContentFilter: cfg.ContentFilter, Timeout: cfg.KlipyTimeout,
	})

	var a *app.App
	opts := []bot.Option{
		bot.WithDefaultHandler(func(ctx context.Context, b *bot.Bot, u *models.Update) { a.Handle(ctx, b, u) }),
		bot.WithAllowedUpdates(bot.AllowedUpdates{
			models.AllowedUpdateMessage, models.AllowedUpdateInlineQuery, models.AllowedUpdateChosenInlineResult,
		}),
		bot.WithErrorsHandler(func(err error) { log.Warn("telegram", "err", err) }),
	}
	if cfg.TelegramAPIURL != "" {
		opts = append(opts, bot.WithServerURL(cfg.TelegramAPIURL))
	}
	b, err := bot.New(cfg.BotToken, opts...)
	if err != nil {
		return fmt.Errorf("connect to Telegram: %w", err)
	}
	me, err := b.GetMe(ctx)
	if err != nil {
		return fmt.Errorf("getMe: %w", err)
	}
	if info, err := b.GetWebhookInfo(ctx); err == nil && info.URL != "" {
		log.Info("removing existing webhook so this bot can poll")
		if _, err := b.DeleteWebhook(ctx, &bot.DeleteWebhookParams{}); err != nil {
			return fmt.Errorf("delete webhook: %w", err)
		}
	}

	var st *stats.Store
	if cfg.StatsDB != "" {
		if st, err = stats.Open(cfg.StatsDB); err != nil {
			log.Warn("stats off: can't open the database", "path", cfg.StatsDB, "err", err)
			st = nil
		} else {
			defer st.Close()
		}
	}

	a = app.New(b, kc, app.Options{
		Username: me.Username, CustomerIDSalt: cfg.CustomerIDSalt, PageSize: cfg.PageSize, Locale: cfg.Locale, Thumbnail: cfg.Thumbnail, AnimatedThumbs: cfg.AnimatedThumbs, CacheTime: cfg.InlineCache,
		Debounce: cfg.InlineDebounce, Stats: st, Admins: cfg.AdminIDs, Log: log,
	})

	pctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	app.SyncProfile(pctx, b, me, app.ProfileOptions{
		Name: cfg.BotName, PhotoPath: cfg.ProfilePhoto, ReplacePhoto: cfg.ReplaceProfileImg,
	}, log)
	cancel()
	if errors.Is(ctx.Err(), context.Canceled) {
		return nil
	}

	log.Info("started", "bot", me.Username, "content_filter", cfg.ContentFilter, "page_size", cfg.PageSize,
		"inline_cache", cfg.InlineCache, "inline_debounce", cfg.InlineDebounce, "stats", st != nil, "admins", len(cfg.AdminIDs))
	b.Start(ctx) // blocks until SIGINT/SIGTERM
	a.Wait()
	log.Info("stopped")
	return nil
}

func newLogger(level string) *slog.Logger {
	var l slog.Level
	if err := l.UnmarshalText([]byte(level)); err != nil {
		l = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: l}))
}
