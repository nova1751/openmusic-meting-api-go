package tencent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/nova1751/openmusic-meting-api-go/internal/music"
	"github.com/nova1751/openmusic-meting-api-go/internal/providerhttp"
)

type audioQuality struct {
	name, prefix, suffix, label string
}

var audioQualities = []audioQuality{
	{"master", "AI00", ".flac", "臻品母带"},
	{"atmos", "Q000", ".flac", "臻品全景声"},
	{"lossless", "F000", ".flac", "SQ无损品质"},
	{"exhigh", "M800", ".mp3", "HQ高品质"},
	{"standard", "M500", ".mp3", "标准品质"},
}

func cookieField(cookie, name string) string {
	r := &http.Request{Header: http.Header{"Cookie": {cookie}}}
	item, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return item.Value
}

func allowedAudioURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "qq.com" || strings.HasSuffix(host, ".qq.com") ||
		host == "gtimg.cn" || strings.HasSuffix(host, ".gtimg.cn")
}

func (c *Client) playable(ctx context.Context, address string) bool {
	if !allowedAudioURL(address) {
		return false
	}
	client := *c.http
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 4 || !allowedAudioURL(req.URL.String()) {
			return errors.New("untrusted tencent audio redirect")
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return false
	}
	req.Header.Set("Range", "bytes=0-1")
	req.Header.Set("Referer", "https://y.qq.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0")
	response, err := client.Do(req)
	if err != nil {
		return false
	}
	defer providerhttp.DrainAndClose(response.Body)
	return response.StatusCode == http.StatusOK || response.StatusCode == http.StatusPartialContent
}

func (c *Client) playback(ctx context.Context, req music.Request) (music.Result, error) {
	if !midPattern.MatchString(req.ID) {
		return music.Result{}, music.ErrInvalidID
	}
	quality := music.NormalizeQuality(req.Quality)
	start := slices.IndexFunc(audioQualities, func(q audioQuality) bool { return q.name == quality })
	if start < 0 {
		return music.Result{}, music.ErrNoURL
	}
	mediaMID := req.ID
	if track, err := c.songDetails(ctx, req.ID); err == nil && midPattern.MatchString(track.File.MediaMID) {
		mediaMID = track.File.MediaMID
	} else if ctx.Err() != nil {
		return music.Result{}, ctx.Err()
	}
	uin := first(cookieField(req.Cookie, "uin"), cookieField(req.Cookie, "wxuin"))
	authst := first(cookieField(req.Cookie, "qqmusic_key"), cookieField(req.Cookie, "qm_keyst"))
	random, err := rand.Int(rand.Reader, big.NewInt(10000000))
	if err != nil {
		return music.Result{}, err
	}
	guid := random.String()
	var lastErr error
	levels := audioQualities[start:]
	if req.StrictQuality {
		levels = levels[:1]
	}
	for _, level := range levels {
		payload := map[string]any{
			"req_0": map[string]any{"module": "vkey.GetVkeyServer", "method": "CgiGetVkey", "param": map[string]any{
				"filename": []string{level.prefix + req.ID + mediaMID + level.suffix}, "guid": guid,
				"songmid": []string{req.ID}, "songtype": []int{0}, "uin": uin, "loginflag": 1, "platform": "20",
			}},
			"comm": map[string]any{"uin": uin, "format": "json", "ct": 19, "cv": 0, "authst": authst},
		}
		var result struct {
			Code int `json:"code"`
			Req  struct {
				Code int `json:"code"`
				Data struct {
					RetCode  int      `json:"retcode"`
					ValidURL string   `json:"validUrl"`
					SIP      []string `json:"sip"`
					Info     []struct {
						PURL   string `json:"purl"`
						Result int    `json:"result"`
					} `json:"midurlinfo"`
				} `json:"data"`
			} `json:"req_0"`
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return music.Result{}, err
		}
		query := url.Values{
			"-": {"getplaysongvkey"}, "g_tk": {"5381"}, "loginUin": {uin}, "hostUin": {"0"},
			"format": {"json"}, "inCharset": {"utf8"}, "outCharset": {"utf-8"}, "notice": {"0"},
			"platform": {"yqq.json"}, "needNewCode": {"0"}, "data": {string(data)},
		}
		if err := c.request(ctx, http.MethodGet, "https://u.y.qq.com/cgi-bin/musicu.fcg?"+query.Encode(), "", nil, &result); err != nil {
			if ctx.Err() != nil {
				return music.Result{}, ctx.Err()
			}
			lastErr = err
			continue
		}
		if result.Code == 1000 || result.Code == 104400 || result.Code == 104401 ||
			result.Req.Code == 1000 || result.Req.Code == 104400 || result.Req.Code == 104401 {
			return music.Result{}, music.ErrAccountInvalid
		}
		verification := result.Code == 104009 || result.Req.Code == 104009 || result.Req.Data.RetCode == 104009
		infoExists := len(result.Req.Data.Info) > 0
		missing := !infoExists
		if infoExists {
			detail := result.Req.Data.Info[0]
			verification = verification || detail.Result == 104009
			missing = detail.PURL == "" || detail.Result != 0
		}
		if (verification || missing) && c.rememberChallenge(req.Cookie, req.ID, result.Req.Data.ValidURL) || verification {
			return music.Result{}, music.ErrVerificationRequired
		}
		if result.Code != 0 || result.Req.Code != 0 || !infoExists {
			continue
		}
		info := result.Req.Data.Info[0]
		if info.Result != 0 || info.PURL == "" {
			continue
		}
		for _, domain := range result.Req.Data.SIP {
			if ctx.Err() != nil {
				return music.Result{}, ctx.Err()
			}
			base, err := url.Parse(strings.Replace(domain, "http://", "https://", 1))
			if err != nil || !allowedAudioURL(base.String()) {
				continue
			}
			reference, err := url.Parse(info.PURL)
			if err != nil || reference.IsAbs() || reference.Host != "" {
				continue
			}
			address := base.ResolveReference(reference).String()
			if c.playable(ctx, address) {
				c.clearChallenge(req.Cookie)
				return music.Result{Link: music.Link{URL: address, Quality: level.label}}, nil
			}
		}
	}
	if lastErr != nil {
		return music.Result{}, lastErr
	}
	return music.Result{}, music.ErrNoURL
}
