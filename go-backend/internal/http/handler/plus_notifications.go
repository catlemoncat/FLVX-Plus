package handler

import (
	"encoding/json"
	"errors"
	"go-backend/internal/http/response"
	"go-backend/internal/plus/loginshield"
	"go-backend/internal/plus/opscenter"
	"go-backend/internal/plus/totp"
	"net/http"
	"os"
	"sync"
	"time"
)

const plusNotificationKey = "plus_notification_settings_v1"
const notifyPurpose = "flvx-plus:telegram:v1"

type notificationSettings struct {
	Enabled bool   `json:"enabled"`
	Token   string `json:"token"`
	ChatID  string `json:"chatId"`
}
type notificationView struct {
	Source     string `json:"source"`
	Enabled    bool   `json:"enabled"`
	Configured bool   `json:"configured"`
	KeyReady   bool   `json:"keyReady"`
	ChatID     string `json:"chatId"`
}

func notificationKey() string { return os.Getenv("FLVX_PLUS_NOTIFICATION_KEY") }
func (h *Handler) readPlusNotification() (notificationSettings, string, error) {
	c, e := h.repo.GetConfigByName(plusNotificationKey)
	if e != nil {
		return notificationSettings{}, "", e
	}
	if c == nil {
		t, ch := os.Getenv("FLVX_PLUS_TELEGRAM_TOKEN"), os.Getenv("FLVX_PLUS_TELEGRAM_CHAT_ID")
		return notificationSettings{t != "" || ch != "", t, ch}, "environment", nil
	}
	raw, e := totp.Open(notificationKey(), notifyPurpose, c.Value)
	if e != nil {
		return notificationSettings{}, "panel", e
	}
	var v notificationSettings
	e = json.Unmarshal(raw, &v)
	return v, "panel", e
}
func (v notificationSettings) bot() (*opscenter.Telegram, error) {
	if !v.Enabled {
		return nil, nil
	}
	b, e := opscenter.NewTelegram(v.Token, v.ChatID)
	if b == nil && e == nil {
		e = errors.New("missing credentials")
	}
	return b, e
}
func (h *Handler) plusTelegram() (*opscenter.Telegram, error) {
	v, _, e := h.readPlusNotification()
	if e != nil {
		return nil, e
	}
	return v.bot()
}
func (v notificationSettings) view(source string) notificationView {
	b, e := v.bot()
	return notificationView{source, v.Enabled, b != nil && e == nil, totp.KeyValid(notificationKey()), v.ChatID}
}

var notifyLock sync.Mutex
var lastNotifyTest time.Time

func (h *Handler) plusNotification(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !isAdminRequest(r) {
		response.WriteJSON(w, response.Err(403, "仅管理员可操作"))
		return
	}
	if r.Method == http.MethodGet {
		v, source, e := h.readPlusNotification()
		if e != nil {
			response.WriteJSON(w, response.ErrDefault("通知配置无法解密或读取"))
			return
		}
		response.WriteJSON(w, response.OK(v.view(source)))
		return
	}
	if r.Method != http.MethodPost {
		response.WriteJSON(w, response.ErrDefault("请求方法错误"))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 2048)
	defer r.Body.Close()
	var q struct {
		Action  string `json:"action"`
		Enabled bool   `json:"enabled"`
		Token   string `json:"token"`
		ChatID  string `json:"chatId"`
	}
	if loginshield.DecodeJSON(r.Body, &q) != nil {
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
		return
	}
	notifyLock.Lock()
	defer notifyLock.Unlock()
	v, source, e := h.readPlusNotification()
	if e != nil {
		response.WriteJSON(w, response.ErrDefault("通知配置无法解密或读取"))
		return
	}
	switch q.Action {
	case "test":
		if time.Since(lastNotifyTest) < 30*time.Second {
			response.WriteJSON(w, response.Err(429, "请至少间隔30秒测试"))
			return
		}
		b, e := v.bot()
		if e != nil || b == nil {
			response.WriteJSON(w, response.ErrDefault("请先保存有效的 Telegram 设置"))
			return
		}
		lastNotifyTest = time.Now()
		if b.Test(r.Context()) != nil {
			response.WriteJSON(w, response.ErrDefault("Telegram 未确认发送，请检查配置和网络"))
			return
		}
		response.WriteJSON(w, response.OK(v.view(source)))
	case "save":
		if !totp.KeyValid(notificationKey()) {
			response.WriteJSON(w, response.ErrDefault("请先设置独立的 FLVX_PLUS_NOTIFICATION_KEY"))
			return
		}
		// Disabled settings deliberately clear credentials. An empty token for an
		// enabled config preserves the currently saved token, never returns it.
		if !q.Enabled {
			v = notificationSettings{}
		} else {
			if q.Token != "" {
				v.Token = q.Token
			}
			v.ChatID = q.ChatID
			v.Enabled = true
			if _, e = v.bot(); e != nil {
				response.WriteJSON(w, response.ErrDefault("Token 或 Chat ID 无效"))
				return
			}
		}
		raw, e := json.Marshal(v)
		if e != nil {
			response.WriteJSON(w, response.ErrDefault("保存失败"))
			return
		}
		sealed, e := totp.Seal(notificationKey(), notifyPurpose, raw)
		if e != nil || h.repo.UpsertConfig(plusNotificationKey, sealed, time.Now().UnixMilli()) != nil {
			response.WriteJSON(w, response.ErrDefault("保存失败"))
			return
		}
		response.WriteJSON(w, response.OK(v.view("panel")))
	default:
		response.WriteJSON(w, response.ErrDefault("请求参数错误"))
	}
}
