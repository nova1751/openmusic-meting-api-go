package qishui

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

func TestSearchToleratesMissingCover(t *testing.T) {
	client := New(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api-vehicle.volcengine.com" || r.URL.Query().Get("keyword") != "测试" || r.Header.Get("Cookie") != "" {
			t.Fatal("invalid public search request")
		}
		body := `{"data":{"list":[{"track":{"id":"7890","name":"测试","author_name":"歌手"}},{"track":{"id":"7891","name":"测试2","cover_url":{"url_list":["https://images.example/cover"]}}}]}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, nil)
	result, err := client.Lookup(t.Context(), music.Request{Type: "search", ID: "测试"})
	if err != nil || len(result.Items) != 2 || result.Items[0].ID != "7890" || result.Items[0].Author != "歌手" ||
		!strings.Contains(string(result.Items[1].Pic), "images.example") {
		t.Fatalf("search: %+v %v", result, err)
	}
}

func TestPlaylistPaginatesCursorAndUpgradesHTTPURLs(t *testing.T) {
	pages := 0
	client := New(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		pages++
		cursor := r.URL.Query().Get("cursor")
		var body string
		switch cursor {
		case "":
			body = `{"has_more":true,"next_cursor":"c2","tracks":[{"id":"101","name":"One","cover_url":"http://img.example/1.jpg"}]}`
		case "c2":
			body = `{"has_more":false,"next_cursor":"c3","tracks":[{"id":"101","name":"OneDup"},{"id":"102","name":"Two","cover_url":"https://img.example/2.jpg"}]}`
		default:
			t.Fatalf("unexpected cursor %q", cursor)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, nil)

	res, err := client.Lookup(t.Context(), music.Request{Type: "playlist", ID: "123456", Cookie: "sessionid=fixture"})
	if err != nil || pages != 2 || len(res.Items) != 2 {
		t.Fatalf("pages=%d items=%+v err=%v", pages, res.Items, err)
	}
	if string(res.Items[0].Pic) != `"https://img.example/1.jpg"` || res.Items[1].ID != "102" {
		t.Fatalf("unexpected items: %+v", res.Items)
	}
}

func TestSearchPagination(t *testing.T) {
	client := New(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if q.Get("limit") != "10" || q.Get("real_offset") != "20" {
			t.Fatalf("unexpected qishui search pagination: %v", q)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"data":{"list":[{"track":{"id":"999","name":"Page3","author_name":"Singer"}}]}}`))}, nil
	})}, nil)
	res, err := client.Lookup(t.Context(), music.Request{Type: "search", ID: "test", Page: music.Pagination{Explicit: true, Limit: 10, Offset: 20}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != "999" {
		t.Fatalf("qishui search page 3: %+v err=%v", res.Items, err)
	}
}
