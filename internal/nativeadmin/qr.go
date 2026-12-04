package nativeadmin

import (
	"context"
	"net/http"
	"time"

	"github.com/nova1751/openmusic-meting-api-go/internal/adminapi"
	"github.com/nova1751/openmusic-meting-api-go/internal/store"
	qrcode "github.com/skip2/go-qrcode"
)

var qrNotes = map[string]string{
	"netease": "网易云扫码登录", "tencent": "QQ 音乐扫码登录", "kugou": "酷狗扫码登录", "qishui": "汽水扫码登录",
}

// createQR starts a scan-to-login flow for one platform; a session holds at most one.
func (a *Admin) createQR(w http.ResponseWriter, r *http.Request, s *session) {
	var input adminapi.CreateQRRequest
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "二维码请求无效")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 35*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clearQR()
	var err error
	switch input.Platform {
	case adminapi.PlatformNetease:
		s.qr, err = a.Netease.CreateQR(ctx)
	case adminapi.PlatformKugou:
		if a.Kugou == nil {
			writeError(w, http.StatusNotImplemented, "酷狗扫码服务未配置")
			return
		}
		s.kugouQR, err = a.Kugou.CreateQR(ctx)
	case adminapi.PlatformTencent:
		if a.Tencent == nil {
			writeError(w, http.StatusNotImplemented, "QQ 音乐扫码服务未配置")
			return
		}
		s.qqQR, err = a.Tencent.CreateQR(ctx)
	case adminapi.PlatformQishui:
		if a.QishuiQR == nil {
			writeError(w, http.StatusNotImplemented, "汽水扫码需要配置 Chromium 和安全组件")
			return
		}
		s.qishuiQR, err = a.QishuiQR.CreateQR(ctx)
	default:
		writeError(w, http.StatusBadRequest, "不支持这个平台的扫码登录")
		return
	}
	if err != nil {
		s.clearQR()
		a.Logger.Warn("QR login unavailable", "platform", input.Platform, "error", err)
		writeError(w, http.StatusBadGateway, "无法创建二维码，请稍后重试")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Admin) qrImage(w http.ResponseWriter, r *http.Request, s *session) {
	s.mu.Lock()
	var link string
	switch {
	case s.qqQR != nil:
		png := s.qqQR.PNG()
		s.mu.Unlock()
		writePNG(w, png)
		return
	case s.qr != nil:
		link = s.qr.URL()
	case s.kugouQR != nil:
		link = s.kugouQR.URL()
	case s.qishuiQR != nil:
		link = s.qishuiQR.URL()
	}
	s.mu.Unlock()
	if link == "" {
		writeError(w, http.StatusNotFound, "请先创建二维码")
		return
	}
	png, err := qrcode.Encode(link, qrcode.Medium, 256)
	if err != nil {
		a.internalError(w, r, err)
		return
	}
	writePNG(w, png)
}

// pollQR asks the platform for the scan state and stores the account once
// the login is confirmed.
func (a *Admin) pollQR(w http.ResponseWriter, r *http.Request, s *session) {
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.qrSaved {
		writeJSON(w, http.StatusOK, adminapi.QRPollResponse{Status: adminapi.QRStatusConfirmed})
		return
	}
	var platform, status, cookie string
	var err error
	switch {
	case s.qr != nil:
		platform = "netease"
		result, pollErr := a.Netease.PollQR(ctx, s.qr)
		status, cookie, err = result.Status, result.Cookie, pollErr
	case s.kugouQR != nil:
		platform = "kugou"
		status, cookie, err = a.Kugou.PollQR(ctx, s.kugouQR)
	case s.qqQR != nil:
		platform = "tencent"
		status, cookie = s.qqQR.Poll()
	case s.qishuiQR != nil:
		platform = "qishui"
		status, cookie, err = s.qishuiQR.Poll(ctx)
	default:
		writeError(w, http.StatusNotFound, "请先创建二维码")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "扫码状态查询失败，请重试")
		return
	}
	response := adminapi.QRPollResponse{Status: adminapi.QRStatus(status)}
	switch {
	case platform == "qishui" && status == string(adminapi.QRStatusSecondVerify):
		if s.qishuiVerifyKey == "" {
			if s.qishuiVerifyKey, err = randomToken(32); err != nil {
				a.internalError(w, r, err)
				return
			}
		}
		response.VerifyKey = s.qishuiVerifyKey
	case status == string(adminapi.QRStatusConfirmed):
		profile, err := a.checkAccount(ctx, platform, cookie)
		if err != nil {
			writeError(w, http.StatusBadGateway, "扫码成功，但平台未能验证账号，请重新扫码")
			return
		}
		_, _, err = a.Store.SaveAccount(ctx, store.NewAccount{Platform: platform, Cookie: cookie, Note: qrNotes[platform],
			CreatedBy: s.username, Profile: storedProfile(profile)})
		if a.accountError(w, r, err) {
			return
		}
		s.clearQR()
		s.qrSaved = true
		a.requestBackup()
	}
	writeJSON(w, http.StatusOK, response)
}

// cancelQR ends the session's scan-to-login flow, closing any browser or
// upstream session it holds. It succeeds when nothing is pending.
func (a *Admin) cancelQR(w http.ResponseWriter, _ *http.Request, s *session) {
	s.mu.Lock()
	s.clearQR()
	s.mu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}
