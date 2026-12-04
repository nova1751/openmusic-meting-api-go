package nativeadmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
)

type webhookConfig struct {
	URL          string            `json:"url"`
	Enabled      bool              `json:"enabled"`
	ContentType  string            `json:"contentType"`
	Headers      map[string]string `json:"headers"`
	BodyTemplate string            `json:"bodyTemplate"`
}

type notification struct {
	Title, Message, Event string
	Priority              int
}

func webhookFrom(v store.Settings) webhookConfig {
	return webhookConfig{URL: v.WebhookURL, Enabled: v.WebhookEnabled, ContentType: v.WebhookContentType,
		Headers: v.WebhookHeaders, BodyTemplate: v.WebhookBodyTemplate}
}

var sharedIPv4 = netip.MustParsePrefix("100.64.0.0/10")
var metadataIPv6 = netip.MustParseAddr("fd00:ec2::254")

func webhookIP(ip netip.Addr, allowPrivate bool) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip == metadataIPv6 {
		return false
	}
	return allowPrivate || ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedIPv4.Contains(ip)
}

func validateWebhookURL(address string) (*url.URL, error) {
	target, err := url.Parse(address)
	if err != nil || target.Hostname() == "" || target.User != nil || target.Fragment != "" ||
		(target.Scheme != "http" && target.Scheme != "https") {
		return nil, errors.New("invalid webhook URL")
	}
	if ip, err := netip.ParseAddr(target.Hostname()); err == nil && !webhookIP(ip, os.Getenv("ALLOW_PRIVATE_WEBHOOK") == "1") {
		return nil, errors.New("restricted webhook IP")
	}
	return target, nil
}

func dialWebhook(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("could not resolve webhook host")
	}
	for _, ip := range ips {
		if !webhookIP(ip, os.Getenv("ALLOW_PRIVATE_WEBHOOK") == "1") {
			return nil, errors.New("webhook host resolves to a restricted IP")
		}
	}
	dialer := net.Dialer{Timeout: 5 * time.Second}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("failed to connect to webhook")
}

var tokenPlaceholder = regexp.MustCompile(`\{\{\w+\}\}`)

func fillTemplate(value any, replacements map[string]string) any {
	switch item := value.(type) {
	case string:
		return tokenPlaceholder.ReplaceAllStringFunc(item, func(key string) string {
			if value, ok := replacements[key[2:len(key)-2]]; ok {
				return value
			}
			return key
		})
	case []any:
		for i, nested := range item {
			item[i] = fillTemplate(nested, replacements)
		}
	case map[string]any:
		for key, nested := range item {
			item[key] = fillTemplate(nested, replacements)
		}
	}
	return value
}

func sendWebhook(ctx context.Context, config webhookConfig, event notification) error {
	u, err := validateWebhookURL(config.URL)
	if err != nil {
		return err
	}
	var body any = map[string]any{"title": event.Title, "message": event.Message, "priority": event.Priority}
	if config.BodyTemplate != "" {
		var value any
		if json.Unmarshal([]byte(config.BodyTemplate), &value) == nil {
			body = fillTemplate(value, map[string]string{"title": event.Title, "message": event.Message,
				"priority": fmt.Sprint(event.Priority), "event": event.Event, "time": time.Now().Format(time.RFC3339)})
		}
	}
	ct := config.ContentType
	if ct == "" {
		ct = "application/json"
	}
	if value := configuredHeaders(config.Headers).Get("Content-Type"); value != "" {
		ct = value
	}
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	if strings.HasPrefix(ct, "application/x-www-form-urlencoded") {
		fields, ok := body.(map[string]any)
		if !ok {
			return errors.New("webhook form requires an object")
		}
		params := url.Values{}
		for key, value := range fields {
			switch item := value.(type) {
			case string:
				params.Set(key, item)
			default:
				encoded, err := json.Marshal(value)
				if err != nil {
					return err
				}
				params.Set(key, string(encoded))
			}
		}
		data = []byte(params.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	request.Header = configuredHeaders(config.Headers)
	request.Header.Set("Content-Type", ct)
	transport := &http.Transport{DialContext: dialWebhook, TLSHandshakeTimeout: 5 * time.Second, DisableKeepAlives: true}
	client := &http.Client{Timeout: 10 * time.Second, Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("webhook HTTP %d", response.StatusCode)
	}
	return nil
}

func configuredHeaders(config map[string]string) http.Header {
	values := make(http.Header)
	for key, value := range config {
		switch strings.ToLower(key) {
		case "cookie", "host", "content-length", "transfer-encoding", "connection", "proxy-authorization":
			continue
		}
		if !strings.ContainsAny(value, "\r\n") {
			values.Set(key, value)
		}
	}
	return values
}

func webhookDTO(v store.Settings) adminapi.Webhook {
	return adminapi.Webhook{Enabled: v.WebhookEnabled, URL: v.WebhookURL, ContentType: v.WebhookContentType,
		Headers: v.WebhookHeaders, BodyTemplate: v.WebhookBodyTemplate}
}

func (a *Admin) getWebhook(w http.ResponseWriter, _ *http.Request, _ *session) {
	writeJSON(w, http.StatusOK, webhookDTO(a.Store.Settings()))
}

func (a *Admin) testWebhook(w http.ResponseWriter, r *http.Request, _ *session) {
	err := sendWebhook(r.Context(), webhookFrom(a.Store.Settings()), notification{Title: "Webhook 测试", Message: "OpenMusic 音源监测测试", Event: "test", Priority: 3})
	if err != nil {
		a.Logger.Info("webhook test failed", "error", err)
		writeError(w, http.StatusBadGateway, "Webhook 投递失败，请检查地址和请求头")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) updateWebhook(w http.ResponseWriter, r *http.Request, _ *session) {
	var input adminapi.UpdateWebhookRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "Webhook 配置格式无效")
		return
	}
	if input.URL != nil {
		trimmed := strings.TrimSpace(*input.URL)
		if trimmed != "" {
			if _, err := validateWebhookURL(trimmed); err != nil {
				writeError(w, http.StatusBadRequest, "Webhook 地址无效或指向受限网络")
				return
			}
		}
		input.URL = &trimmed
	}
	if input.BodyTemplate != nil && *input.BodyTemplate != "" && !json.Valid([]byte(*input.BodyTemplate)) {
		writeError(w, http.StatusBadRequest, "Webhook 消息模板必须是 JSON")
		return
	}
	if input.ContentType != nil && (len(*input.ContentType) > 128 || strings.ContainsAny(*input.ContentType, "\r\n")) {
		writeError(w, http.StatusBadRequest, "Content-Type 无效")
		return
	}
	v, err := a.Store.UpdateSettings(r.Context(), func(v *store.Settings) error {
		if input.Enabled != nil {
			v.WebhookEnabled = *input.Enabled
		}
		if input.URL != nil {
			v.WebhookURL = *input.URL
		}
		if input.ContentType != nil {
			v.WebhookContentType = *input.ContentType
		}
		if input.Headers != nil {
			v.WebhookHeaders = *input.Headers
		}
		if input.BodyTemplate != nil {
			v.WebhookBodyTemplate = *input.BodyTemplate
		}
		return nil
	})
	if a.storeError(w, r, err, "") {
		return
	}
	writeJSON(w, http.StatusOK, webhookDTO(v))
}
