package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoadDefaults(t *testing.T) {
	c, err := Load(env(map[string]string{"BOT_TOKEN": "t", "KLIPY_API_KEY": "k", "CUSTOMER_ID_SALT": "s"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.KlipyBaseURL != "https://api.klipy.com" || c.ContentFilter != "medium" || c.PageSize != 50 ||
		c.InlineCache != 300*time.Second || c.KlipyTimeout != 5*time.Second || c.ReplaceProfileImg || c.Thumbnail != "gif" || c.AnimatedThumbs != 18 ||
		c.InlineDebounce != 400*time.Millisecond {
		t.Fatalf("unexpected defaults: %+v", c)
	}
}

func TestLoadErrors(t *testing.T) {
	_, err := Load(env(map[string]string{"CONTENT_FILTER": "spicy", "PAGE_SIZE": "100", "PROFILE_PHOTO_REPLACE": "maybe", "KLIPY_LOCALE": "en", "THUMBNAIL": "webp", "ANIMATED_THUMBS": "-1", "INLINE_DEBOUNCE_MS": "-5"}))
	if err == nil {
		t.Fatal("want error")
	}
	for _, want := range []string{"BOT_TOKEN", "KLIPY_API_KEY", "CUSTOMER_ID_SALT", "CONTENT_FILTER", "PAGE_SIZE", "PROFILE_PHOTO_REPLACE", "KLIPY_LOCALE", "THUMBNAIL", "ANIMATED_THUMBS", "INLINE_DEBOUNCE_MS"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error doesn't mention %s: %v", want, err)
		}
	}
}

func TestLoadTrimsURLs(t *testing.T) {
	c, err := Load(env(map[string]string{"BOT_TOKEN": "t", "KLIPY_API_KEY": "k", "CUSTOMER_ID_SALT": "s",
		"KLIPY_BASE_URL": "http://x/", "TELEGRAM_API_URL": "http://bot:8081/", "CONTENT_FILTER": "OFF", "KLIPY_LOCALE": "US"}))
	if err != nil {
		t.Fatal(err)
	}
	if c.KlipyBaseURL != "http://x" || c.TelegramAPIURL != "http://bot:8081" || c.ContentFilter != "off" || c.Locale != "us" {
		t.Fatalf("%+v", c)
	}
}
