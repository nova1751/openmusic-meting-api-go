package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

func (s *Server) writeResult(w http.ResponseWriter, r *http.Request, req music.Request, result music.Result) {
	switch req.Type {
	case "url":
		if result.Link.URL == "" {
			fail(w, 403, "MUSIC_URL_UNAVAILABLE", "未获得可用播放地址")
			return
		}
		if req.Redirect {
			http.Redirect(w, r, result.Link.URL, http.StatusFound)
			return
		}
		jsonResponseFor(w, r, 200, result.Link)
	case "pic":
		http.Redirect(w, r, result.Image, http.StatusFound)
	case "lrc":
		if req.Format == "json" {
			l := result.Lyrics
			jsonResponseFor(w, r, 200, map[string]any{
				"version": 1, "lyric": l.Lyric, "translation": l.Translation, "romanization": l.Romanized,
				"wordLyric": l.WordLyric, "wordFormat": l.WordFormat, "source": valueOr(l.Source, "lrc"),
			})
			return
		}
		providerhttp.WriteText(w, r, http.StatusOK, "text/plain; charset=utf-8", mergeLRC(result.Lyrics.Lyric, result.Lyrics.Translation), 512)
	default:
		base := s.apiBase(r)
		list := append([]music.Item{}, result.Items...)
		for i, item := range list {
			list[i].URL = makeLink(base, item.URL, req, "url")
			list[i].Pic = makeLink(base, item.Pic, req, "pic")
			list[i].Lyric = makeLink(base, item.Lyric, req, "lrc")
		}
		jsonResponseFor(w, r, 200, list)
	}
}

func writeRoom(w http.ResponseWriter, r *http.Request, kind string, result music.Result) {
	switch kind {
	case "url":
		if result.Link.URL == "" {
			fail(w, 403, "MUSIC_URL_UNAVAILABLE", "未获得可用播放地址")
			return
		}
		jsonResponseFor(w, r, 200, result.Link)
	case "pic":
		jsonResponseFor(w, r, 200, result.Image)
	case "lrc":
		jsonResponseFor(w, r, 200, map[string]string{"lyric": result.Lyrics.Lyric, "tlyric": result.Lyrics.Translation})
	default:
		jsonResponseFor(w, r, 200, nonNilItems(result.Items))
	}
}

func nonNilItems(items []music.Item) []music.Item {
	if items == nil {
		return []music.Item{}
	}
	return items
}

func (s *Server) apiBase(r *http.Request) string {
	if s.PublicBase != nil {
		return strings.TrimRight(s.PublicBase.String(), "/") + "/api"
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return (&url.URL{Scheme: scheme, Host: r.Host, Path: "/api"}).String()
}

func makeLink(base string, field json.RawMessage, req music.Request, kind string) json.RawMessage {
	if len(field) == 0 || string(field) == "null" {
		return field
	}
	var id string
	if err := json.Unmarshal(field, &id); err != nil {
		id = string(field)
	}
	if id == "" || strings.HasPrefix(id, "@") || strings.HasPrefix(id, "http:") || strings.HasPrefix(id, "https:") {
		return field
	}
	op := kind
	q := url.Values{"server": {req.Platform}, "type": {op}, "id": {id}}
	if kind == "url" {
		switch req.Type {
		case "search_playlist":
			op = "playlist"
		case "dj_hot", "dj_detail", "search_dj":
			op = "dj"
		}
		q.Set("type", op)
		q.Set("redirect", "1")
		if req.Quality != "" {
			q.Set("quality", req.Quality)
		}
		if req.Type == "fm" {
			q.Set("fm", "1")
		}
	}
	data, _ := json.Marshal(base + "?" + q.Encode())
	return data
}

var (
	lrcTag    = regexp.MustCompile(`^\[(\d{2,3}):(\d{2})(?:[.:](\d+))?\]`)
	lrcOffset = regexp.MustCompile(`(?i)^\[offset:\s*([+-]?\d+)\s*\]$`)
)

type timedLine struct {
	ms   int
	text string
}

type neteaseMetaLine struct {
	T int `json:"t"`
	C []struct {
		Tx string `json:"tx"`
	} `json:"c"`
}

func parseLRC(text string) []timedLine {
	clean := strings.TrimPrefix(strings.ReplaceAll(text, "\r", ""), "\uFEFF")
	var offset int
	var lines []timedLine
	for line := range strings.SplitSeq(clean, "\n") {
		trimmed := strings.TrimSpace(line)
		if m := lrcOffset.FindStringSubmatch(trimmed); m != nil {
			if parsed, err := strconv.Atoi(m[1]); err == nil && parsed >= -600_000 && parsed <= 600_000 {
				offset = parsed
			}
			continue
		}
		if len(trimmed) > 2 && trimmed[0] == '{' && trimmed[len(trimmed)-1] == '}' {
			var meta neteaseMetaLine
			if json.Unmarshal([]byte(trimmed), &meta) == nil && len(meta.C) > 0 {
				var b strings.Builder
				for _, part := range meta.C {
					b.WriteString(part.Tx)
				}
				if joined := strings.TrimSpace(b.String()); joined != "" {
					lines = append(lines, timedLine{ms: max(0, meta.T), text: joined})
				}
				continue
			}
		}
		rest := line
		var stamps []int
		for {
			m := lrcTag.FindStringSubmatch(rest)
			if m == nil {
				break
			}
			minutes, _ := strconv.Atoi(m[1])
			seconds, _ := strconv.Atoi(m[2])
			ms := 0
			if m[3] != "" {
				ms, _ = strconv.Atoi((m[3] + "000")[:3])
			}
			stamps = append(stamps, minutes*60000+seconds*1000+ms)
			rest = rest[len(m[0]):]
		}
		for _, stamp := range stamps {
			lines = append(lines, timedLine{ms: stamp, text: rest})
		}
	}
	if offset != 0 {
		for i := range lines {
			lines[i].ms = max(0, lines[i].ms-offset)
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].ms < lines[j].ms })
	return lines
}

func mergeLRC(lyrics, translation string) string {
	base := parseLRC(lyrics)
	if len(base) == 0 {
		return strings.TrimPrefix(strings.ReplaceAll(lyrics, "\r", ""), "\uFEFF")
	}
	translations := parseLRC(translation)
	output := make([]string, 0, len(base))
	j := 0
	for _, line := range base {
		for j < len(translations) && translations[j].ms < line.ms {
			j++
		}
		if j < len(translations) && translations[j].ms == line.ms {
			if tr := strings.TrimSpace(translations[j].text); tr != "" && tr != "//" {
				line.text += " (" + tr + ")"
			}
			j++
		}
		output = append(output, fmt.Sprintf("[%02d:%02d.%03d]%s", line.ms/60000, line.ms/1000%60, line.ms%1000, line.text))
	}
	return strings.Join(output, "\n")
}
