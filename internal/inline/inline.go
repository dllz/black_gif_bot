// Package inline turns inline queries into KLIPY requests and KLIPY items into Telegram results.
package inline

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"sync"

	"github.com/go-telegram/bot/models"

	"github.com/dllz/black_gif_bot/internal/klipy"
)

// Request is a parsed inline query.
type Request struct {
	Kind klipy.Kind
	Text string // search text without the commands; empty = recents/trending
	// Thumb overrides the GIF preview format for this query: ThumbJPG (.j), ThumbGIF (.g) or
	// ThumbMP4 (.m). Empty uses the bot's setting.
	Thumb string
	// Trending (.t) skips the user's recents on an empty query.
	Trending bool
}

// Commands start with "." and go before the search, in any order: ".s cat", ".c .j cat", ".s .t".
// ":j" works for ".j" too, except in Telegram Web, which takes a ":" for an emoji search and
// shows no inline results.
var commands = map[string]func(*Request){
	".s": func(r *Request) { r.Kind = klipy.Stickers },
	".c": func(r *Request) { r.Kind = klipy.Clips },
	".j": func(r *Request) { r.Thumb = ThumbJPG },
	":j": func(r *Request) { r.Thumb = ThumbJPG },
	".g": func(r *Request) { r.Thumb = ThumbGIF },
	".m": func(r *Request) { r.Thumb = ThumbMP4 },
	".t": func(r *Request) { r.Trending = true },
}

// Parse reads the leading commands; the rest is the search. Without .s or .c it searches GIFs.
func Parse(query string) Request {
	r := Request{Kind: klipy.GIFs}
	fields := strings.Fields(query)
	for len(fields) > 0 {
		apply, ok := commands[strings.ToLower(fields[0])]
		if !ok {
			break
		}
		apply(&r)
		fields = fields[1:]
	}
	r.Text = strings.Join(fields, " ")
	return r
}

// Start is where the results begin: the search, or for an empty query the user's recents
// (then trending), or trending straight away with .t.
func (r Request) Start() Source {
	switch {
	case r.Text != "":
		return SourceSearch
	case r.Trending:
		return SourceTrending
	}
	return SourceRecent
}

// Source says where a page of results comes from.
type Source byte

// Sources. Recents are shown first for an empty query, then trending.
const (
	SourceSearch   Source = 'q'
	SourceRecent   Source = 'r'
	SourceTrending Source = 't'
)

// Cursor is a position in the results, carried in Telegram's offset.
type Cursor struct {
	Source Source
	Page   int
}

// String encodes the cursor for next_offset, e.g. "t2".
func (c Cursor) String() string { return string(c.Source) + strconv.Itoa(c.Page) }

// ParseOffset decodes Telegram's offset for a query starting at start (see Request.Start).
// Empty, unreadable or mismatched offsets give page 1 of start.
func ParseOffset(offset string, start Source) Cursor {
	first := Cursor{Source: start, Page: 1}
	if len(offset) < 2 {
		return first
	}
	src := Source(offset[0])
	page, err := strconv.Atoi(offset[1:])
	if err != nil || page < 1 {
		return first
	}
	switch {
	case src == start:
	case start == SourceRecent && src == SourceTrending: // recents run out into trending
	default:
		return first
	}
	return Cursor{Source: src, Page: page}
}

// CustomerID derives a stable, anonymous KLIPY customer id from a Telegram user id.
func CustomerID(salt string, userID int64) string {
	m := hmac.New(sha256.New, []byte(salt))
	m.Write([]byte(strconv.FormatInt(userID, 10)))
	return hex.EncodeToString(m.Sum(nil))[:32]
}

var kindLetter = map[klipy.Kind]byte{klipy.GIFs: 'g', klipy.Stickers: 's', klipy.Clips: 'c'}

// IDs maps result ids back to KLIPY slugs. Telegram ids are at most 64 bytes, so long
// slugs get a hashed id, remembered here for the share call when the result is chosen.
type IDs struct {
	// Thumbnail is the thumbnail format for GIF results: ThumbGIF, ThumbJPG or ThumbMP4.
	// Empty means ThumbJPG.
	Thumbnail string
	// AnimatedLimit caps the animated thumbnails per page; later results get a JPEG still.
	// Telegram Web shows "?" for an animated thumbnail Telegram's servers haven't cached
	// yet (the phone apps load it, and cache it for everyone); JPEG stills always load.
	// 0 means no cap.
	AnimatedLimit int

	mu    sync.Mutex
	slugs map[string]string
	order []string
	next  int
}

// NewIDs keeps up to size long-slug ids.
func NewIDs(size int) *IDs {
	return &IDs{slugs: map[string]string{}, order: make([]string, size)}
}

// Make builds the result id: kind letter, source letter, ":" and the slug.
func (ids *IDs) Make(kind klipy.Kind, src Source, slug string) string {
	prefix := string([]byte{kindLetter[kind], byte(src)})
	if id := prefix + ":" + slug; len(id) <= 64 {
		return id
	}
	sum := sha256.Sum256([]byte(slug))
	id := prefix + "#" + hex.EncodeToString(sum[:12])
	ids.mu.Lock()
	defer ids.mu.Unlock()
	if _, ok := ids.slugs[id]; !ok {
		if old := ids.order[ids.next]; old != "" {
			delete(ids.slugs, old)
		}
		ids.order[ids.next] = id
		ids.next = (ids.next + 1) % len(ids.order)
	}
	ids.slugs[id] = slug
	return id
}

// Resolve reads a chosen result id. ok is false for ids this bot didn't make or has forgotten.
func (ids *IDs) Resolve(id string) (kind klipy.Kind, slug string, ok bool) {
	if len(id) < 4 {
		return "", "", false
	}
	for k, l := range kindLetter {
		if l == id[0] {
			kind = k
		}
	}
	if kind == "" {
		return "", "", false
	}
	switch id[2] {
	case ':':
		return kind, id[3:], true
	case '#':
		ids.mu.Lock()
		slug, ok = ids.slugs[id]
		ids.mu.Unlock()
		return kind, slug, ok
	}
	return "", "", false
}

// Results converts KLIPY items to Telegram results. Ads, items without a usable
// file and repeated ids are left out; the order is otherwise kept as KLIPY sent it.
// thumb overrides the GIF preview format (Request.Thumb); ThumbJPG also gives stickers a still.
func (ids *IDs) Results(kind klipy.Kind, src Source, items []klipy.Item, thumb string) []models.InlineQueryResult {
	out := make([]models.InlineQueryResult, 0, len(items))
	seen := map[string]bool{}
	for _, it := range items {
		if it.IsAd() || it.Slug == "" {
			continue
		}
		id := ids.Make(kind, src, it.Slug)
		if seen[id] {
			continue
		}
		var r models.InlineQueryResult
		switch kind {
		case klipy.GIFs:
			format := thumb
			if format == "" {
				format = ids.Thumbnail
				if ids.AnimatedLimit > 0 && len(out) >= ids.AnimatedLimit {
					format = ThumbJPG
				}
			}
			r = gifResult(id, it, format)
		case klipy.Stickers:
			r = stickerResult(id, it, thumb == ThumbJPG)
		case klipy.Clips:
			r = clipResult(id, it)
		}
		if r != nil {
			seen[id] = true
			out = append(out, r)
		}
	}
	return out
}

var mainSizes = []string{"md", "hd", "sm"}

// Thumbnail formats for GIF results. Telegram takes a JPEG still, an animated GIF or an MP4
// as the thumbnail, and clients differ in which they animate in the results grid.
const (
	ThumbJPG = "jpg" // first frame; every client shows it
	ThumbGIF = "gif" // animated GIF (KLIPY's xs, ~65 KB)
	ThumbMP4 = "mp4" // animated MP4; showed as grey tiles in some clients
)

var thumbChoices = map[string]struct {
	sizes []string
	mime  string
}{
	ThumbJPG: {[]string{"sm", "xs", "md"}, "image/jpeg"},
	ThumbGIF: {[]string{"xs", "sm"}, "image/gif"},
	ThumbMP4: {[]string{"sm", "xs"}, "video/mp4"},
}

// thumb picks the thumbnail in the wanted format, falling back to a JPEG still.
func thumb(it klipy.Item, format string) (url, mime string) {
	for _, f := range []string{format, ThumbJPG} {
		c, ok := thumbChoices[f]
		if !ok {
			continue
		}
		if m, ok := it.Pick(c.sizes, []string{f}); ok {
			return m.URL, c.mime
		}
	}
	return "", ""
}

func gifResult(id string, it klipy.Item, thumbFormat string) models.InlineQueryResult {
	turl, tmime := thumb(it, thumbFormat)
	if turl == "" {
		return nil
	}
	if m, ok := it.Pick(mainSizes, []string{"mp4"}); ok {
		return &models.InlineQueryResultMpeg4Gif{ID: id, Mpeg4URL: m.URL, Mpeg4Width: m.Width, Mpeg4Height: m.Height,
			ThumbnailURL: turl, ThumbnailMimeType: tmime, Title: it.Title}
	}
	if m, ok := it.Pick(mainSizes, []string{"gif"}); ok {
		return &models.InlineQueryResultGif{ID: id, GifURL: m.URL, GifWidth: m.Width, GifHeight: m.Height,
			ThumbnailURL: turl, ThumbnailMimeType: tmime, Title: it.Title}
	}
	return nil
}

// stickerResult sends a sticker as a GIF: Telegram only takes inline stickers by file_id,
// and getting one would mean re-uploading KLIPY's file, which KLIPY doesn't allow.
func stickerResult(id string, it klipy.Item, still bool) models.InlineQueryResult {
	m, ok := it.Pick(mainSizes, []string{"gif"})
	if !ok {
		return nil
	}
	if still {
		if t, ok := it.Pick([]string{"xs", "sm", "md"}, []string{"jpg"}); ok {
			return &models.InlineQueryResultGif{ID: id, GifURL: m.URL, GifWidth: m.Width, GifHeight: m.Height,
				ThumbnailURL: t.URL, ThumbnailMimeType: "image/jpeg", Title: it.Title}
		}
	}
	t, ok := it.Pick([]string{"xs", "sm", "md"}, []string{"gif"})
	if !ok {
		t = m
	}
	return &models.InlineQueryResultGif{ID: id, GifURL: m.URL, GifWidth: m.Width, GifHeight: m.Height,
		ThumbnailURL: t.URL, ThumbnailMimeType: "image/gif", Title: it.Title}
}

// clipResult sends a clip as a video with sound. KLIPY has no JPEG still for clips,
// so the GIF preview is used as the thumbnail.
func clipResult(id string, it klipy.Item) models.InlineQueryResult {
	v, ok := it.Pick([]string{""}, []string{"mp4"})
	if !ok {
		return nil
	}
	t, ok := it.Pick([]string{""}, []string{"jpg", "gif"})
	if !ok {
		return nil
	}
	title := it.Title
	if title == "" {
		title = "Clip"
	}
	return &models.InlineQueryResultVideo{ID: id, VideoURL: v.URL, MimeType: "video/mp4", ThumbnailURL: t.URL,
		Title: title, VideoWidth: v.Width, VideoHeight: v.Height}
}
