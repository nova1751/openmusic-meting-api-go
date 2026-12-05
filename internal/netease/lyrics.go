package netease

import (
	"context"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

const lyricsLimit = providerhttp.LyricsLimit

type lyricField struct{ Lyric string }

func (c *Client) lyrics(ctx context.Context, req music.Request) (music.Result, error) {
	var plainReply struct{ LRC, TLyric lyricField }
	ep := endpoint{origin: webOrigin, path: "/api/song/lyric?_nmclfl=1", crypto: plain, maxBytes: lyricsLimit}
	plainErr := c.request(ctx, ep, req.Cookie, parameters{
		"id": req.ID, "tv": -1, "lv": -1, "rv": -1, "kv": -1,
	}, &plainReply)
	lyrics := music.Lyrics{Lyric: plainReply.LRC.Lyric, Translation: plainReply.TLyric.Lyric, Source: "lrc"}
	if req.Format != "json" {
		return music.Result{Lyrics: lyrics}, plainErr
	}
	var words struct{ LRC, YRC, YTLRC, TLyric, YRomaLRC, RomaLRC lyricField }
	ep = endpoint{origin: webOrigin, path: "/api/song/lyric/v1", crypto: enhanced, maxBytes: lyricsLimit}
	wordsCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err := c.request(wordsCtx, ep, req.Cookie, parameters{
		"id": req.ID, "cp": false, "lv": 0, "tv": 0, "rv": 0, "kv": 0, "yv": 0, "ytv": 0, "yrv": 0,
	}, &words)
	cancel()
	if err == nil {
		lyrics.Lyric = first(words.LRC.Lyric, lyrics.Lyric)
		lyrics.Translation = first(words.YTLRC.Lyric, words.TLyric.Lyric, lyrics.Translation)
		lyrics.Romanized = first(words.YRomaLRC.Lyric, words.RomaLRC.Lyric)
		lyrics.WordLyric = words.YRC.Lyric
		if lyrics.WordLyric != "" {
			lyrics.WordFormat, lyrics.Source = "yrc", "platform"
		}
	}
	if lyrics.WordLyric == "" && len(req.ID) <= 80 {
		if _, err := parseIDs(req.ID); err == nil {
			if ttml := providerhttp.AMLL(ctx, c.http, "ncmMusicId", req.ID); ttml != "" {
				lyrics.WordLyric, lyrics.WordFormat, lyrics.Source = ttml, "ttml", "amll"
			}
		}
	}
	if plainErr != nil && lyrics.Lyric == "" && lyrics.WordLyric == "" {
		return music.Result{}, plainErr
	}
	return music.Result{Lyrics: lyrics}, nil
}
