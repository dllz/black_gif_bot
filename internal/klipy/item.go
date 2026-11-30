package klipy

import (
	"encoding/json"
)

// Media is one file of an item.
type Media struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Size   int64  `json:"size"`
}

// Item is a GIF, sticker or clip. GIFs and stickers come in sizes (hd, md, sm, xs),
// each with several formats; clips have one file per format, stored under size "".
type Item struct {
	Slug  string
	Title string
	Type  string                      // gif, sticker, clip, or ad
	Files map[string]map[string]Media // size -> format -> file
}

// IsAd reports whether KLIPY inserted an advertisement here.
func (it Item) IsAd() bool { return it.Type == "ad" }

// Pick returns the first file found, trying sizes in order and, within a size, formats in order.
func (it Item) Pick(sizes, formats []string) (Media, bool) {
	for _, s := range sizes {
		for _, f := range formats {
			if m, ok := it.Files[s][f]; ok && m.URL != "" {
				return m, true
			}
		}
	}
	return Media{}, false
}

type metaDims struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// UnmarshalJSON reads both file layouts: nested {"hd":{"gif":{"url":..}}} and flat {"mp4":"https://.."}.
func (it *Item) UnmarshalJSON(b []byte) error {
	var raw struct {
		Slug     string                     `json:"slug"`
		Title    string                     `json:"title"`
		Type     string                     `json:"type"`
		File     json.RawMessage            `json:"file"`
		FileMeta map[string]json.RawMessage `json:"file_meta"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*it = Item{Slug: raw.Slug, Title: raw.Title, Type: raw.Type, Files: map[string]map[string]Media{}}
	if len(raw.File) == 0 || string(raw.File) == "null" {
		return nil
	}
	var nested map[string]map[string]Media
	if json.Unmarshal(raw.File, &nested) == nil {
		it.Files = nested
		return nil
	}
	var flat map[string]string
	if err := json.Unmarshal(raw.File, &flat); err != nil {
		return nil // unknown layout: keep the item without files, it gets skipped
	}
	files := map[string]Media{}
	for format, u := range flat {
		m := Media{URL: u}
		var d metaDims
		if meta, ok := raw.FileMeta[format]; ok && json.Unmarshal(meta, &d) == nil {
			m.Width, m.Height = d.Width, d.Height
		}
		files[format] = m
	}
	it.Files[""] = files
	return nil
}
