package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/klipy"
)

// DebugPrefix starts a thumbnail experiment: "dbg:<test> <search>", e.g. "dbg:tiny cats".
// Temporary, to find out why GIF thumbnails show "?" in some Telegram apps.
const DebugPrefix = "dbg:"

const debugCount = 8

// debugTests changes one thing at a time. Every answer gets new result ids; all but "ids"
// also get new thumbnail URLs (a ?dbg= parameter KLIPY ignores), so no cache can help.
var debugTests = map[string]string{
	"gif":  "first 8 results, animated GIF thumbnails",
	"jpg":  "first 8 results, JPEG still thumbnails",
	"mp4":  "first 8 results, MP4 thumbnails",
	"tiny": "the smallest GIF thumbnail of the search, 8 times",
	"big":  "the largest GIF thumbnail of the search, 8 times",
	"one":  "only the first result, animated GIF thumbnail",
	"ids":  "first 8 results, GIF thumbnails at their usual URLs, new result ids",
}

type debugThumb struct {
	sizes []string
	ext   string
	mime  string
}

var (
	debugGIF = debugThumb{[]string{"xs", "sm"}, "gif", "image/gif"}
	debugJPG = debugThumb{[]string{"sm", "xs", "md"}, "jpg", "image/jpeg"}
	debugMP4 = debugThumb{[]string{"sm", "xs"}, "mp4", "video/mp4"}
)

type debugPick struct {
	item  klipy.Item
	thumb klipy.Media
}

func (a *App) debugQuery(ctx context.Context, q *models.InlineQuery) {
	test, text, _ := strings.Cut(strings.TrimSpace(q.Query[len(DebugPrefix):]), " ")
	test = strings.ToLower(test)
	params := &bot.AnswerInlineQueryParams{InlineQueryID: q.ID, CacheTime: 0, DisableCache: true, IsPersonal: true,
		Results: []models.InlineQueryResult{}}
	defer func() {
		if _, err := a.tg.AnswerInlineQuery(ctx, params); err != nil {
			a.log.Warn("answer debug query", "err", err)
		}
	}()
	if _, ok := debugTests[test]; !ok || strings.TrimSpace(text) == "" {
		params.Button = &models.InlineQueryResultsButton{Text: "Tests: gif jpg mp4 tiny big one ids, then a search", StartParameter: "debug"}
		return
	}
	page, err := a.klipy.Search(ctx, klipy.GIFs, klipy.Query{Text: text, Page: 1, PerPage: 50, Locale: a.opt.Locale})
	if err != nil {
		params.Button = &models.InlineQueryResultsButton{Text: "KLIPY error: " + err.Error(), StartParameter: "debug"}
		return
	}
	thumb := debugGIF
	switch test {
	case "jpg":
		thumb = debugJPG
	case "mp4":
		thumb = debugMP4
	}
	picks := debugPicks(page.Items, thumb)
	picks = debugSelect(test, picks)
	nonce := debugNonce()
	for i, p := range picks {
		turl := p.thumb.URL
		if test != "ids" {
			turl = withParam(turl, fmt.Sprintf("dbg=%s%d", nonce, i))
		}
		main, _ := p.item.Pick(mainSizes, []string{"mp4"})
		title := fmt.Sprintf("%s #%d %dKB %dx%d", test, i+1, p.thumb.Size/1024, p.thumb.Width, p.thumb.Height)
		params.Results = append(params.Results, &models.InlineQueryResultMpeg4Gif{
			ID: fmt.Sprintf("x%s%d", nonce, i), Mpeg4URL: main.URL, Mpeg4Width: main.Width, Mpeg4Height: main.Height,
			ThumbnailURL: turl, ThumbnailMimeType: thumb.mime, Title: title,
		})
		a.log.Info("debug result", "test", test, "n", i+1, "kb", p.thumb.Size/1024, "thumb", turl)
	}
}

var mainSizes = []string{"md", "hd", "sm"}

// debugPicks keeps items that have both an MP4 to send and a thumbnail in the wanted format.
func debugPicks(items []klipy.Item, thumb debugThumb) []debugPick {
	var out []debugPick
	for _, it := range items {
		if it.IsAd() {
			continue
		}
		if _, ok := it.Pick(mainSizes, []string{"mp4"}); !ok {
			continue
		}
		if t, ok := it.Pick(thumb.sizes, []string{thumb.ext}); ok {
			out = append(out, debugPick{it, t})
		}
	}
	return out
}

func debugSelect(test string, picks []debugPick) []debugPick {
	if len(picks) == 0 {
		return nil
	}
	switch test {
	case "one":
		return picks[:1]
	case "tiny", "big":
		sort.SliceStable(picks, func(i, j int) bool { return picks[i].thumb.Size < picks[j].thumb.Size })
		p := picks[0]
		if test == "big" {
			p = picks[len(picks)-1]
		}
		out := make([]debugPick, debugCount)
		for i := range out {
			out[i] = p
		}
		return out
	}
	return picks[:min(debugCount, len(picks))]
}

func withParam(u, param string) string {
	if strings.Contains(u, "?") {
		return u + "&" + param
	}
	return u + "?" + param
}

func debugNonce() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
