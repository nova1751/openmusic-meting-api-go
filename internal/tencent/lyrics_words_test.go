package tencent

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestStructuredLyricsDecodesQRC(t *testing.T) {
	const cipher = "bb1db48dc814ca5278a2b50c54638a6d528e00fa0c3a4ae612fc23c7755107bd504d97c24b81679c"
	c := New(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		payload := `{"lyric":"WzAwOjAwXWFhYQ=="}`
		if r.Method == http.MethodPost {
			var request struct {
				Request struct {
					Method string
					Param  map[string]any
				}
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatal(err)
			}
			switch request.Request.Method {
			case "get_song_detail_yqq":
				payload = `{"code":0,"request":{"code":0,"data":{"track_info":{"id":123,"name":"测试","interval":10}}}}`
			case "GetPlayLyricInfo":
				if request.Request.Param["songID"] != float64(123) {
					t.Fatal("lookup sent the wrong numeric ID")
				}
				payload = `{"code":0,"request":{"code":0,"data":{"lyric":"` + cipher + `"}}}`
			default:
				t.Fatal("unexpected QQ endpoint")
			}
		} else if r.URL.Host != "c.y.qq.com" {
			t.Fatalf("unexpected fallback %s", r.URL.Host)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})})
	got, err := c.Lookup(t.Context(), music.Request{Type: "lrc", ID: "MockMid", Format: "json"})
	if err != nil || got.Lyrics.WordLyric != "[0,1000]字(0,300)词(300,700)" || got.Lyrics.WordFormat != "qrc" || got.Lyrics.Lyric != "[00:00]aaa" {
		t.Fatalf("unexpected lyrics: %+v %v", got.Lyrics, err)
	}
}

func TestChallengeRestrictsOrigin(t *testing.T) {
	c := New(http.DefaultClient)
	const cookie = "qqmusic_key=synthetic"
	for _, target := range []string{"http://c.y.qq.com/check", "https://c.y.qq.com.example/check", "https://c.y.qq.com:444/check", "https://user@c.y.qq.com/check"} {
		if c.rememberChallenge(cookie, "MID", target) {
			t.Fatal("accepted unofficial challenge origin")
		}
	}
	if !c.rememberChallenge(cookie, "MID", "https://c.y.qq.com/check") {
		t.Fatal("rejected a QQ challenge")
	}
	if _, ok := c.Challenge(cookie); !ok {
		t.Fatal("challenge was not saved")
	}
	if _, ok := c.Challenge("qqmusic_key=other"); ok {
		t.Fatal("challenge was shared across accounts")
	}
}

func TestLyricsUnescapesHTMLEntitiesAndResilientCatalog(t *testing.T) {
	lrc64 := base64.StdEncoding.EncodeToString([]byte("[00:01.00]I&apos;m &quot;OK&quot; &amp; fine"))
	trans64 := base64.StdEncoding.EncodeToString([]byte("[00:01.00]//"))
	c := New(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Path == "/lyric/fcgi-bin/fcg_query_lyric_new.fcg":
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"lyric":"` + lrc64 + `","trans":"` + trans64 + `"}`))}, nil
		case r.URL.Path == "/qzone/fcg-bin/fcg_ucc_getcdinfo_byids_cp.fcg":
			// First track has empty songmid (unavailable/greyed out), second is valid.
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"cdlist":[{"songlist":[{"songmid":"","songname":"Broken"},{"songmid":"GoodMID1","songname":"Valid","albummid":"Alb1"}]}]}`))}, nil
		case r.Method == http.MethodPost && r.URL.Path == "/cgi-bin/musicu.fcg":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Fatal(err)
			}
			if reqObj, ok := body["req"].(map[string]any); ok {
				comm := body["comm"].(map[string]any)
				if comm["uin"] != "wx123" || comm["authst"] != "qm-key" {
					t.Fatalf("missing wechat credentials in search comm: %+v", comm)
				}
				_ = reqObj
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"req":{"data":{"body":{"songlist":{"list":[{"dissid":0,"dissname":"Bad"},{"dissid":9001,"dissname":"GoodList","imgurl":"http://p.qq.com/a.jpg","song_count":5,"creator":{"name":"DJ"}}]}}}}}`))}, nil
			}
			songInfo := body["songinfo"].(map[string]any)["param"].(map[string]any)
			if songInfo["song_id"] != float64(54321) {
				t.Fatalf("expected numeric song_id=54321, got %+v", songInfo)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"songinfo":{"code":0,"data":{"track_info":{"mid":"Mid54321","name":"NumSong","album":{"mid":"Alb54321"}}}}}`))}, nil
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
			return nil, nil
		}
	})})

	lrc, err := c.Lookup(t.Context(), music.Request{Type: "lrc", ID: "GoodMID1"})
	if err != nil || lrc.Lyrics.Lyric != `[00:01.00]I'm "OK" & fine` {
		t.Fatalf("unescaped lyric mismatch: %+v err=%v", lrc.Lyrics, err)
	}

	pl, err := c.Lookup(t.Context(), music.Request{Type: "playlist", ID: "12345"})
	if err != nil || len(pl.Items) != 1 || pl.Items[0].ID != "GoodMID1" {
		t.Fatalf("playlist resilience mismatch: %+v err=%v", pl.Items, err)
	}

	searchPl, err := c.Lookup(t.Context(), music.Request{Type: "search_playlist", ID: "test", Cookie: "wxuin=wx123; qm_keyst=qm-key"})
	if err != nil || len(searchPl.Items) != 1 || searchPl.Items[0].ID != "9001" {
		t.Fatalf("search_playlist resilience mismatch: %+v err=%v", searchPl.Items, err)
	}

	numSong, err := c.Lookup(t.Context(), music.Request{Type: "song", ID: "54321"})
	if err != nil || len(numSong.Items) != 1 || numSong.Items[0].ID != "Mid54321" {
		t.Fatalf("numeric song lookup mismatch: %+v err=%v", numSong.Items, err)
	}
}

func TestSearchPagination(t *testing.T) {
	c := New(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		param := body["req"].(map[string]any)["param"].(map[string]any)
		if param["page_num"] != float64(3) || param["num_per_page"] != float64(10) {
			t.Fatalf("unexpected tencent search pagination: %+v", param)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"req":{"data":{"body":{"song":{"list":[{"mid":"M3","name":"Page3"}]}}}}}`))}, nil
	})})
	res, err := c.Lookup(t.Context(), music.Request{Type: "search", ID: "周杰伦", Page: music.Pagination{Explicit: true, Limit: 10, Offset: 20}})
	if err != nil || len(res.Items) != 1 || res.Items[0].ID != "M3" {
		t.Fatalf("search page 3: %+v err=%v", res.Items, err)
	}
}
