package tencent

import (
	"crypto/sha256"
	"net/url"
	"strings"
	"time"
)

type Challenge struct {
	SongMID string
	URL     string
	Expires time.Time
}

func (c *Client) rememberChallenge(cookie, song, raw string) bool {
	raw = strings.NewReplacer("\\:", ":", "\\/", "/", "\\_", "_").Replace(raw)
	target, err := url.Parse(raw)
	if err != nil || len(raw) > 4096 || target.Scheme != "https" || target.Hostname() != "c.y.qq.com" ||
		target.Port() != "" || target.User != nil {
		return false
	}
	if cookie == "" {
		return true
	}
	c.challengeMu.Lock()
	defer c.challengeMu.Unlock()
	now := time.Now()
	for key, entry := range c.challenges {
		if !entry.Expires.After(now) {
			delete(c.challenges, key)
		}
	}
	if len(c.challenges) >= 256 {
		var oldest [32]byte
		var stamp time.Time
		for key, entry := range c.challenges {
			if stamp.IsZero() || entry.Expires.Before(stamp) {
				oldest, stamp = key, entry.Expires
			}
		}
		delete(c.challenges, oldest)
	}
	c.challenges[sha256.Sum256([]byte(cookie))] = Challenge{SongMID: song, URL: target.String(), Expires: now.Add(5 * time.Minute)}
	return true
}

func (c *Client) Challenge(cookie string) (Challenge, bool) {
	c.challengeMu.Lock()
	defer c.challengeMu.Unlock()
	entry, ok := c.challenges[sha256.Sum256([]byte(cookie))]
	return entry, ok && time.Now().Before(entry.Expires)
}

func (c *Client) clearChallenge(cookie string) {
	if cookie == "" {
		return
	}
	c.challengeMu.Lock()
	delete(c.challenges, sha256.Sum256([]byte(cookie)))
	c.challengeMu.Unlock()
}
