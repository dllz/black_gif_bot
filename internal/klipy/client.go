// Package klipy is a small client for the KLIPY content API (GIFs, stickers, clips).
//
// Endpoints used (the API key is a path segment, so request URLs are never logged):
//
//	GET  /api/v1/{key}/{kind}/search?q=&page=&per_page=&customer_id=&locale=&content_filter=
//	GET  /api/v1/{key}/{kind}/trending?page=&per_page=&customer_id=&locale=&content_filter=
//	GET  /api/v1/{key}/{kind}/recent/{customer_id}?page=&per_page=
//	POST /api/v1/{key}/{kind}/share/{slug}   body {"customer_id": "...", "q": "..."}
//
// Every failure wraps ErrUnavailable, so callers can treat KLIPY as optional.
package klipy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kind is a KLIPY content type.
type Kind string

// The content types the bot offers.
const (
	GIFs     Kind = "gifs"
	Stickers Kind = "stickers"
	Clips    Kind = "clips"
)

// ErrUnavailable wraps every failure: network errors, timeouts, bad status codes, bad JSON.
var ErrUnavailable = errors.New("KLIPY API unavailable")

// ErrRateLimited is returned (wrapped in ErrUnavailable) on HTTP 429.
var ErrRateLimited = errors.New("rate limited")

// Options configures a Client.
type Options struct {
	BaseURL       string // default https://api.klipy.com
	APIKey        string
	ContentFilter string // off, low, medium, high; empty leaves KLIPY's default
	Timeout       time.Duration
	HTTPClient    *http.Client
	UserAgent     string
}

// Client talks to KLIPY. It is safe for concurrent use.
type Client struct {
	opt  Options
	http *http.Client
}

// New creates a client.
func New(opt Options) *Client {
	if opt.BaseURL == "" {
		opt.BaseURL = "https://api.klipy.com"
	}
	opt.BaseURL = strings.TrimRight(opt.BaseURL, "/")
	if opt.Timeout == 0 {
		opt.Timeout = 5 * time.Second
	}
	if opt.UserAgent == "" {
		opt.UserAgent = "black-gif-bot"
	}
	hc := opt.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{opt: opt, http: hc}
}

// Query selects a page of results.
type Query struct {
	Text       string // search text; empty for trending
	Page       int    // 1-based
	PerPage    int    // 8-50
	CustomerID string
	Locale     string
}

// Page is one page of results.
type Page struct {
	Items       []Item
	CurrentPage int
	HasNext     bool
}

// Search returns items matching q.Text.
func (c *Client) Search(ctx context.Context, kind Kind, q Query) (*Page, error) {
	v := c.listParams(q)
	v.Set("q", q.Text)
	return c.list(ctx, string(kind)+"/search", v)
}

// Trending returns the currently popular items.
func (c *Client) Trending(ctx context.Context, kind Kind, q Query) (*Page, error) {
	return c.list(ctx, string(kind)+"/trending", c.listParams(q))
}

// Recent returns the items this customer sent recently (KLIPY records them through Share).
func (c *Client) Recent(ctx context.Context, kind Kind, q Query) (*Page, error) {
	if q.CustomerID == "" {
		return &Page{}, nil
	}
	v := url.Values{}
	setPaging(v, q)
	return c.list(ctx, string(kind)+"/recent/"+url.PathEscape(q.CustomerID), v)
}

// Share tells KLIPY a customer sent an item. It feeds recents and ranking.
func (c *Client) Share(ctx context.Context, kind Kind, slug, customerID, query string) error {
	body, err := json.Marshal(map[string]string{"customer_id": customerID, "q": query})
	if err != nil {
		return err
	}
	var resp struct {
		Result bool `json:"result"`
	}
	if err := c.do(ctx, http.MethodPost, string(kind)+"/share/"+url.PathEscape(slug), nil, body, &resp); err != nil {
		return err
	}
	if !resp.Result {
		return fmt.Errorf("%w: share %s/%s: result false", ErrUnavailable, kind, slug)
	}
	return nil
}

func (c *Client) listParams(q Query) url.Values {
	v := url.Values{}
	setPaging(v, q)
	if q.CustomerID != "" {
		v.Set("customer_id", q.CustomerID)
	}
	if q.Locale != "" {
		v.Set("locale", q.Locale)
	}
	if c.opt.ContentFilter != "" {
		v.Set("content_filter", c.opt.ContentFilter)
	}
	return v
}

func setPaging(v url.Values, q Query) {
	if q.Page > 0 {
		v.Set("page", strconv.Itoa(q.Page))
	}
	if q.PerPage > 0 {
		v.Set("per_page", strconv.Itoa(q.PerPage))
	}
}

func (c *Client) list(ctx context.Context, path string, v url.Values) (*Page, error) {
	var resp struct {
		Result bool `json:"result"`
		Data   struct {
			Data        []Item `json:"data"`
			CurrentPage int    `json:"current_page"`
			HasNext     bool   `json:"has_next"`
		} `json:"data"`
	}
	if err := c.do(ctx, http.MethodGet, path, v, nil, &resp); err != nil {
		return nil, err
	}
	if !resp.Result {
		return nil, fmt.Errorf("%w: %s: result false", ErrUnavailable, path)
	}
	return &Page{Items: resp.Data.Data, CurrentPage: resp.Data.CurrentPage, HasNext: resp.Data.HasNext}, nil
}

// do sends one request. Errors name the path after the key, never the full URL.
func (c *Client) do(ctx context.Context, method, path string, v url.Values, body []byte, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.opt.Timeout)
	defer cancel()
	u := c.opt.BaseURL + "/api/v1/" + url.PathEscape(c.opt.APIKey) + "/" + path
	if len(v) > 0 {
		u += "?" + v.Encode()
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return fmt.Errorf("%w: %s %s: bad request", ErrUnavailable, method, path)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.opt.UserAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // *url.Error prints the URL, which holds the key
		}
		return fmt.Errorf("%w: %s %s: %v", ErrUnavailable, method, path, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("%w: %s %s: read body: %v", ErrUnavailable, method, path, err)
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return fmt.Errorf("%w: %s %s: %w", ErrUnavailable, method, path, ErrRateLimited)
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("%w: %s %s: HTTP %d%s", ErrUnavailable, method, path, resp.StatusCode, message(data))
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("%w: %s %s: bad JSON: %v", ErrUnavailable, method, path, err)
	}
	return nil
}

func message(body []byte) string {
	var e struct {
		Message string `json:"message"`
		Error   string `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	if m := e.Message + e.Error; m != "" {
		return ": " + m
	}
	return ""
}
