// Package config reads the bot's settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting. BotToken, KlipyAPIKey and CustomerIDSalt are required.
type Config struct {
	BotToken       string
	TelegramAPIURL string
	LogLevel       string

	KlipyAPIKey    string
	KlipyBaseURL   string
	KlipyTimeout   time.Duration
	ContentFilter  string // off, low, medium or high
	Locale         string // country code for KLIPY (us, gb, de); empty lets KLIPY decide
	Thumbnail      string // GIF result thumbnails: jpg, gif or mp4
	AnimatedThumbs int    // animated thumbnails per page before JPEG stills; 0 = all
	CustomerIDSalt string // keeps Telegram user ids away from KLIPY; must stay the same between restarts

	StatsDB  string  // SQLite file for usage stats; empty = stats off
	AdminIDs []int64 // Telegram user ids allowed to use /stats

	PageSize       int           // results per inline page, 8-50
	InlineCache    time.Duration // how long Telegram may cache an answer
	InlineDebounce time.Duration // pause in typing before searching; 0 = search every keystroke

	// Bot profile, applied on start.
	BotName           string // empty leaves the name alone
	ProfilePhoto      string // path to a .jpg (static) or .mp4 (animated) profile photo; empty skips
	ReplaceProfileImg bool   // upload ProfilePhoto even when the bot already has a photo
}

// Load builds a Config from getenv (usually os.Getenv).
func Load(getenv func(string) string) (Config, error) {
	get := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	c := Config{
		BotToken:       get("BOT_TOKEN", ""),
		TelegramAPIURL: strings.TrimRight(get("TELEGRAM_API_URL", ""), "/"),
		LogLevel:       strings.ToUpper(get("LOG_LEVEL", "INFO")),
		KlipyAPIKey:    get("KLIPY_API_KEY", ""),
		KlipyBaseURL:   strings.TrimRight(get("KLIPY_BASE_URL", "https://api.klipy.com"), "/"),
		ContentFilter:  strings.ToLower(get("CONTENT_FILTER", "medium")),
		Locale:         strings.ToLower(get("KLIPY_LOCALE", "")),
		Thumbnail:      strings.ToLower(get("THUMBNAIL", "gif")),
		CustomerIDSalt: get("CUSTOMER_ID_SALT", ""),
		BotName:        get("BOT_NAME", ""),
		ProfilePhoto:   get("PROFILE_PHOTO", ""),
		StatsDB:        get("STATS_DB", "/config/stats.db"),
	}
	if strings.EqualFold(c.StatsDB, "off") {
		c.StatsDB = ""
	}
	var errs []error
	if c.BotToken == "" {
		errs = append(errs, errors.New("BOT_TOKEN is required"))
	}
	if c.KlipyAPIKey == "" {
		errs = append(errs, errors.New("KLIPY_API_KEY is required (create one at https://partner.klipy.com)"))
	}
	if c.CustomerIDSalt == "" {
		errs = append(errs, errors.New("CUSTOMER_ID_SALT is required: any long random string, kept the same between restarts"))
	}
	switch c.ContentFilter {
	case "off", "low", "medium", "high":
	default:
		errs = append(errs, fmt.Errorf("CONTENT_FILTER: %q must be off, low, medium or high", c.ContentFilter))
	}
	if c.Locale != "" && (len(c.Locale) != 2 || c.Locale == "en") {
		errs = append(errs, fmt.Errorf("KLIPY_LOCALE: %q must be a two-letter country code like us, gb or de", c.Locale))
	}
	switch c.Thumbnail {
	case "jpg", "gif", "mp4":
	default:
		errs = append(errs, fmt.Errorf("THUMBNAIL: %q must be jpg, gif or mp4", c.Thumbnail))
	}
	var err error
	if c.AnimatedThumbs, err = strconv.Atoi(get("ANIMATED_THUMBS", "18")); err != nil || c.AnimatedThumbs < 0 {
		errs = append(errs, errors.New("ANIMATED_THUMBS must be a whole number (0 = no limit)"))
	}
	if c.KlipyTimeout, err = parseSeconds(get("KLIPY_TIMEOUT_SECONDS", "5")); err != nil {
		errs = append(errs, fmt.Errorf("KLIPY_TIMEOUT_SECONDS: %w", err))
	}
	if c.InlineCache, err = parseSeconds(get("INLINE_CACHE_SECONDS", "300")); err != nil {
		errs = append(errs, fmt.Errorf("INLINE_CACHE_SECONDS: %w", err))
	}
	if c.InlineDebounce, err = parseMillis(get("INLINE_DEBOUNCE_MS", "400")); err != nil {
		errs = append(errs, fmt.Errorf("INLINE_DEBOUNCE_MS: %w", err))
	}
	if c.PageSize, err = strconv.Atoi(get("PAGE_SIZE", "50")); err != nil || c.PageSize < 8 || c.PageSize > 50 {
		errs = append(errs, errors.New("PAGE_SIZE must be a number from 8 to 50"))
	}
	if c.AdminIDs, err = parseIDs(get("ADMIN_IDS", "")); err != nil {
		errs = append(errs, fmt.Errorf("ADMIN_IDS: %w", err))
	}
	if c.ReplaceProfileImg, err = parseBool(get("PROFILE_PHOTO_REPLACE", "false")); err != nil {
		errs = append(errs, fmt.Errorf("PROFILE_PHOTO_REPLACE: %w", err))
	}
	return c, errors.Join(errs...)
}

func parseSeconds(raw string) (time.Duration, error) {
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%q is not a whole number of seconds", raw)
	}
	return time.Duration(v) * time.Second, nil
}

func parseMillis(raw string) (time.Duration, error) {
	v, err := strconv.Atoi(raw)
	if err != nil || v < 0 {
		return 0, fmt.Errorf("%q is not a whole number of milliseconds", raw)
	}
	return time.Duration(v) * time.Millisecond, nil
}

// parseIDs reads Telegram user ids separated by commas or spaces.
func parseIDs(raw string) ([]int64, error) {
	var ids []int64
	for _, f := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ' ' }) {
		id, err := strconv.ParseInt(f, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a Telegram user id", f)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func parseBool(raw string) (bool, error) {
	v, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%q is not true or false", raw)
	}
	return v, nil
}
