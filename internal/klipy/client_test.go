package klipy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Shapes copied from docs.klipy.com (search responses for gifs and clips).
const gifPage = `{"result":true,"data":{"data":[
 {"id":8041071659142944,"slug":"hello-hi-662","title":"Hello","type":"gif","file":{
  "hd":{"gif":{"url":"https://static.klipy.com/hd.gif","width":498,"height":498,"size":4001918},
        "mp4":{"url":"https://static.klipy.com/hd.mp4","width":498,"height":498,"size":119294}},
  "md":{"mp4":{"url":"https://static.klipy.com/md.mp4","width":498,"height":498,"size":119294},
        "jpg":{"url":"https://static.klipy.com/md.jpg","width":498,"height":498,"size":20086}},
  "sm":{"jpg":{"url":"https://static.klipy.com/sm.jpg","width":220,"height":220,"size":8560}},
  "xs":{"mp4":{"url":"https://static.klipy.com/xs.mp4","width":150,"height":150,"size":20257}}},
  "tags":[],"blur_preview":"data:image/jpeg;base64,xx"},
 {"type":"ad","slug":"","file":null}
],"current_page":1,"per_page":24,"has_next":true}}`

const clipPage = `{"result":true,"data":{"data":[
 {"url":"https://klipy.com/clips/they-love-me","title":"They love me","slug":"they-love-me","type":"clip",
  "file":{"mp4":"https://static.klipy.com/c.mp4","gif":"https://static.klipy.com/c.gif","webp":"https://static.klipy.com/c.webp"},
  "file_meta":{"mp4":{"width":640,"height":360},"gif":{"width":320,"height":180}}}
],"current_page":2,"per_page":24,"has_next":false}}`

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return New(Options{BaseURL: s.URL, APIKey: "SECRETKEY", ContentFilter: "medium"})
}

func TestSearchGIFs(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/SECRETKEY/gifs/search" {
			t.Errorf("path %s", r.URL.Path)
		}
		q := r.URL.Query()
		if q.Get("q") != "hi there" || q.Get("page") != "1" || q.Get("per_page") != "50" ||
			q.Get("customer_id") != "cust" || q.Get("locale") != "en" || q.Get("content_filter") != "medium" {
			t.Errorf("query %v", q)
		}
		io.WriteString(w, gifPage)
	})
	p, err := c.Search(context.Background(), GIFs, Query{Text: "hi there", Page: 1, PerPage: 50, CustomerID: "cust", Locale: "en"})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Items) != 2 || !p.HasNext || p.CurrentPage != 1 {
		t.Fatalf("%+v", p)
	}
	it := p.Items[0]
	if it.Slug != "hello-hi-662" || it.Title != "Hello" || it.IsAd() {
		t.Fatalf("%+v", it)
	}
	m, ok := it.Pick([]string{"md", "hd"}, []string{"mp4"})
	if !ok || m.URL != "https://static.klipy.com/md.mp4" || m.Width != 498 || m.Size != 119294 {
		t.Fatalf("pick %+v", m)
	}
	if _, ok := it.Pick([]string{"sm"}, []string{"gif"}); ok {
		t.Fatal("picked a file that isn't there")
	}
	if !p.Items[1].IsAd() {
		t.Fatal("ad not recognised")
	}
}

func TestClipsFlatFiles(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, clipPage) })
	p, err := c.Trending(context.Background(), Clips, Query{Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	m, ok := p.Items[0].Pick([]string{""}, []string{"mp4"})
	if !ok || m.URL != "https://static.klipy.com/c.mp4" || m.Width != 640 || m.Height != 360 {
		t.Fatalf("%+v", m)
	}
	if p.HasNext {
		t.Fatal("has_next")
	}
}

func TestRecentAndShare(t *testing.T) {
	var shared map[string]string
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/SECRETKEY/stickers/recent/cust":
			if r.URL.Query().Has("content_filter") {
				t.Error("recent doesn't take content_filter")
			}
			io.WriteString(w, `{"result":true,"data":{"data":[],"has_next":false}}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/SECRETKEY/stickers/share/grrr-rawr":
			if r.Header.Get("Content-Type") != "application/json" {
				t.Error("content type")
			}
			json.NewDecoder(r.Body).Decode(&shared)
			io.WriteString(w, `{"result":true}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
	})
	if _, err := c.Recent(context.Background(), Stickers, Query{CustomerID: "cust"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Share(context.Background(), Stickers, "grrr-rawr", "cust", "cat"); err != nil {
		t.Fatal(err)
	}
	if shared["customer_id"] != "cust" || shared["q"] != "cat" {
		t.Fatalf("%v", shared)
	}
}

func TestErrorsHideKey(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/trending") {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"result":false,"message":"bad key"}`)
	})
	_, err := c.Trending(context.Background(), GIFs, Query{})
	if !errors.Is(err, ErrUnavailable) || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("want rate limited, got %v", err)
	}
	_, err = c.Search(context.Background(), GIFs, Query{Text: "x"})
	if !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "bad key") {
		t.Fatalf("got %v", err)
	}

	// A network error must not print the URL either.
	dead := New(Options{BaseURL: "http://127.0.0.1:1", APIKey: "SECRETKEY"})
	_, err = dead.Search(context.Background(), GIFs, Query{Text: "x"})
	if err == nil || strings.Contains(err.Error(), "SECRETKEY") {
		t.Fatalf("key leaked or no error: %v", err)
	}
}
