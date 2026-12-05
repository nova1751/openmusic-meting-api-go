package qishui

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

func TestMemberPlayback(t *testing.T) {
	const cookie = "sessionid_ss=fixture-qishui-member"
	calls := 0
	client := New(&http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		var body string
		switch r.URL.Host {
		case "signer.example.invalid":
			var req struct {
				DeviceID, URL string
				Headers       []string
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Fatal(err)
			}
			if req.DeviceID == "" || !strings.HasPrefix(req.URL, "https://api.qishui.com/luna/pc/track_v2?") ||
				r.Header.Get("Cookie") != "" || slices.Contains(req.Headers, "cookie") || slices.Contains(req.Headers, cookie) {
				t.Fatal("invalid signer request or leaked credential")
			}
			body = `{"ok":true,"X-Helios":"fixture-helios","X-Medusa":"fixture-medusa"}`
		case "api.qishui.com":
			if r.URL.Path != "/luna/pc/track_v2" || r.Header.Get("X-Helios") != "fixture-helios" ||
				r.Header.Get("X-Medusa") != "fixture-medusa" || r.Header.Get("Cookie") != cookie {
				t.Fatal("signed playback request lacks credentials")
			}
			body = `{"track_player":{"video_model":{"streams":[{"main_play_url":"https://fixture.douyinvod.com/member.m4a","quality":"lossless","play_auth":"fixture-play-auth"}]}}}`
		default:
			t.Fatal("unexpected playback origin")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}, func() string { return "https://signer.example.invalid/sign" })
	got, err := client.Lookup(t.Context(), music.Request{Platform: "qishui", Type: "url", ID: "123", Cookie: cookie, Quality: "lossless"})
	if err != nil || calls != 2 || got.Link.URL != "https://fixture.douyinvod.com/member.m4a" ||
		got.Link.PlayAuth != "fixture-play-auth" || got.Link.Quality != "无损" {
		t.Fatalf("member link: %+v %v", got.Link, err)
	}
}
