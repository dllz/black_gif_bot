package inline

import (
	"strings"
	"testing"

	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/klipy"
)

func TestParse(t *testing.T) {
	cases := map[string]Request{
		"":              {Kind: klipy.GIFs},
		"  cat  dance ": {Kind: klipy.GIFs, Text: "cat dance"},
		"s":             {Kind: klipy.Stickers},
		"S Cat":         {Kind: klipy.Stickers, Text: "Cat"},
		"c":             {Kind: klipy.Clips},
		"c spider man":  {Kind: klipy.Clips, Text: "spider man"},
		"sad":           {Kind: klipy.GIFs, Text: "sad"},
		"cat":           {Kind: klipy.GIFs, Text: "cat"},
		"j cat":         {Kind: klipy.GIFs, Text: "cat", Still: true},
		":j cat":        {Kind: klipy.GIFs, Text: "cat", Still: true},
		"J c cat":       {Kind: klipy.Clips, Text: "cat", Still: true},
		"jam":           {Kind: klipy.GIFs, Text: "jam"},
		":J s cat":      {Kind: klipy.Stickers, Text: "cat", Still: true},
		":j":            {Kind: klipy.GIFs, Still: true},
		":jcat":         {Kind: klipy.GIFs, Text: ":jcat"},
	}
	for in, want := range cases {
		if got := Parse(in); got != want {
			t.Errorf("Parse(%q) = %+v, want %+v", in, got, want)
		}
	}
}

func TestOffsets(t *testing.T) {
	cases := []struct {
		offset string
		empty  bool
		want   Cursor
	}{
		{"", true, Cursor{SourceRecent, 1}},
		{"", false, Cursor{SourceSearch, 1}},
		{"t3", true, Cursor{SourceTrending, 3}},
		{"r2", true, Cursor{SourceRecent, 2}},
		{"q4", false, Cursor{SourceSearch, 4}},
		{"q4", true, Cursor{SourceRecent, 1}},  // search offset on an empty query
		{"t2", false, Cursor{SourceSearch, 1}}, // trending offset on a search
		{"t0", true, Cursor{SourceRecent, 1}},
		{"tx", true, Cursor{SourceRecent, 1}},
	}
	for _, c := range cases {
		if got := ParseOffset(c.offset, c.empty); got != c.want {
			t.Errorf("ParseOffset(%q, %v) = %+v, want %+v", c.offset, c.empty, got, c.want)
		}
	}
	if (Cursor{SourceTrending, 2}).String() != "t2" {
		t.Fatal("cursor string")
	}
}

func TestCustomerID(t *testing.T) {
	a, b := CustomerID("salt", 42), CustomerID("salt", 42)
	if a != b || len(a) != 32 || a == CustomerID("salt", 43) || a == CustomerID("other", 42) || strings.Contains(a, "42") {
		t.Fatalf("customer ids: %s %s", a, b)
	}
}

func TestIDs(t *testing.T) {
	ids := NewIDs(2)
	id := ids.Make(klipy.Stickers, SourceSearch, "grrr")
	if id != "sq:grrr" {
		t.Fatal(id)
	}
	if k, s, ok := ids.Resolve(id); !ok || k != klipy.Stickers || s != "grrr" {
		t.Fatal(k, s, ok)
	}
	long := strings.Repeat("x", 80)
	lid := ids.Make(klipy.Clips, SourceTrending, long)
	if len(lid) > 64 || !strings.HasPrefix(lid, "ct#") {
		t.Fatal(lid)
	}
	if _, s, ok := ids.Resolve(lid); !ok || s != long {
		t.Fatal("long slug not resolved")
	}
	// Evicted after two newer long slugs.
	ids.Make(klipy.GIFs, SourceSearch, strings.Repeat("y", 80))
	ids.Make(klipy.GIFs, SourceSearch, strings.Repeat("z", 80))
	if _, _, ok := ids.Resolve(lid); ok {
		t.Fatal("should be forgotten")
	}
	for _, bad := range []string{"", "x", "zq:abc", "gq?abc"} {
		if _, _, ok := ids.Resolve(bad); ok {
			t.Errorf("resolved %q", bad)
		}
	}
}

func media(u string) klipy.Media { return klipy.Media{URL: u, Width: 100, Height: 50} }

func TestResults(t *testing.T) {
	ids := NewIDs(10)
	gif := klipy.Item{Slug: "a", Title: "A", Type: "gif", Files: map[string]map[string]klipy.Media{
		"md": {"mp4": media("md.mp4"), "gif": media("md.gif")},
		"xs": {"mp4": media("xs.mp4"), "jpg": media("xs.jpg")},
	}}
	gifOnly := klipy.Item{Slug: "b", Type: "gif", Files: map[string]map[string]klipy.Media{
		"hd": {"gif": media("hd.gif")}, "sm": {"jpg": media("sm.jpg")},
	}}
	noFiles := klipy.Item{Slug: "c", Type: "gif"}
	ad := klipy.Item{Slug: "d", Type: "ad", Files: gif.Files}
	got := ids.Results(klipy.GIFs, SourceSearch, []klipy.Item{gif, ad, gifOnly, noFiles, gif}, false)
	if len(got) != 2 {
		t.Fatalf("want 2 results, got %d", len(got))
	}
	m, ok := got[0].(*models.InlineQueryResultMpeg4Gif)
	if !ok || m.Mpeg4URL != "md.mp4" || m.ThumbnailURL != "xs.jpg" || m.ThumbnailMimeType != "image/jpeg" || m.ID != "gq:a" {
		t.Fatalf("%+v", got[0])
	}
	ids.Thumbnail = ThumbMP4
	if m := ids.Results(klipy.GIFs, SourceSearch, []klipy.Item{gif}, false)[0].(*models.InlineQueryResultMpeg4Gif); m.ThumbnailURL != "xs.mp4" || m.ThumbnailMimeType != "video/mp4" {
		t.Fatalf("mp4 thumb %+v", m)
	}
	ids.Thumbnail = ThumbGIF // gif has no GIF thumbnail file: falls back to the JPEG
	if m := ids.Results(klipy.GIFs, SourceSearch, []klipy.Item{gif}, false)[0].(*models.InlineQueryResultMpeg4Gif); m.ThumbnailURL != "xs.jpg" || m.ThumbnailMimeType != "image/jpeg" {
		t.Fatalf("gif fallback %+v", m)
	}
	ids.Thumbnail, ids.AnimatedLimit = ThumbMP4, 1
	two := []klipy.Item{gif, {Slug: "a2", Type: "gif", Files: gif.Files}}
	capped := ids.Results(klipy.GIFs, SourceSearch, two, false)
	if capped[0].(*models.InlineQueryResultMpeg4Gif).ThumbnailMimeType != "video/mp4" ||
		capped[1].(*models.InlineQueryResultMpeg4Gif).ThumbnailMimeType != "image/jpeg" {
		t.Fatal("animated cap not applied")
	}
	if m := ids.Results(klipy.GIFs, SourceSearch, []klipy.Item{gif}, true)[0].(*models.InlineQueryResultMpeg4Gif); m.ThumbnailMimeType != "image/jpeg" {
		t.Fatal("still thumbnail not applied")
	}
	ids.Thumbnail, ids.AnimatedLimit = "", 0
	g, ok := got[1].(*models.InlineQueryResultGif)
	if !ok || g.GifURL != "hd.gif" || g.ThumbnailURL != "sm.jpg" || g.ThumbnailMimeType != "image/jpeg" {
		t.Fatalf("%+v", got[1])
	}

	sticker := klipy.Item{Slug: "s", Type: "sticker", Files: map[string]map[string]klipy.Media{
		"md": {"gif": media("md.gif"), "png": media("md.png")}, "xs": {"gif": media("xs.gif")},
	}}
	sr := ids.Results(klipy.Stickers, SourceTrending, []klipy.Item{sticker}, false)
	if s, ok := sr[0].(*models.InlineQueryResultGif); !ok || s.GifURL != "md.gif" || s.ThumbnailURL != "xs.gif" || s.ID != "st:s" {
		t.Fatalf("%+v", sr)
	}

	clip := klipy.Item{Slug: "k", Type: "clip", Files: map[string]map[string]klipy.Media{
		"": {"mp4": media("c.mp4"), "gif": media("c.gif"), "webp": media("c.webp")},
	}}
	cr := ids.Results(klipy.Clips, SourceRecent, []klipy.Item{clip}, false)
	if v, ok := cr[0].(*models.InlineQueryResultVideo); !ok || v.VideoURL != "c.mp4" || v.MimeType != "video/mp4" ||
		v.ThumbnailURL != "c.gif" || v.Title != "Clip" || v.ID != "cr:k" {
		t.Fatalf("%+v", cr)
	}
}
