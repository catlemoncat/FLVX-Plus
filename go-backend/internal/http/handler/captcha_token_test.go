package handler

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go-backend/internal/store/repo"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func stubTurnstile(t *testing.T, success bool) {
	t.Helper()
	original := turnstileHTTPClient
	turnstileHTTPClient = &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := `{"success":false}`
		if success {
			body = `{"success":true}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
	t.Cleanup(func() { turnstileHTTPClient = original })
}

func TestCaptchaTokenIsOneTimeAndConsumedByLogin(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "captcha.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := New(r, "captcha-jwt-secret")
	now := time.Now().UnixMilli()
	for k, v := range map[string]string{"captcha_enabled": "true", "cloudflare_site_key": "site", "cloudflare_secret_key": "secret"} {
		if err := r.UpsertConfig(k, v, now); err != nil {
			t.Fatal(err)
		}
	}

	verify := func(id string) (bool, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/captcha/verify", strings.NewReader(`{"id":"`+id+`","data":"turnstile-response"}`))
		res := httptest.NewRecorder()
		h.captchaVerify(res, req)
		var out struct {
			Success bool `json:"success"`
			Data    struct {
				ValidToken string `json:"validToken"`
			} `json:"data"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Success, out.Data.ValidToken
	}
	login := func(captchaID string) (int, string) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/user/login", strings.NewReader(`{"username":"admin_user","password":"admin_user","captchaId":"`+captchaID+`"}`))
		req.RemoteAddr = "203.0.113.5:4000"
		res := httptest.NewRecorder()
		h.login(res, req)
		var out struct {
			Code int    `json:"code"`
			Msg  string `json:"msg"`
		}
		if err := json.NewDecoder(res.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return out.Code, out.Msg
	}

	// Turnstile rejects: no token is minted.
	stubTurnstile(t, false)
	if ok, token := verify("rejected-token"); ok || token != "" {
		t.Fatalf("expected refusal when Turnstile fails, got ok=%v token=%q", ok, token)
	}
	if code, _ := login("rejected-token"); code == 0 {
		t.Fatal("login must not accept a token Turnstile rejected")
	}

	// Turnstile accepts: the token works exactly once.
	stubTurnstile(t, true)
	ok, token := verify("captcha-token-1")
	if !ok || token != "captcha-token-1" {
		t.Fatalf("expected minted token, got ok=%v token=%q", ok, token)
	}
	if code, msg := login(token); code != 0 {
		t.Fatalf("expected login success with verified token, got code=%d msg=%s", code, msg)
	}
	// A captchaId that is not a minted token is tried as a raw Turnstile response,
	// so Turnstile must say no for the replay to prove the token was consumed.
	stubTurnstile(t, false)
	if code, msg := login(token); code != -1 || msg != "验证码校验失败" {
		t.Fatalf("expected replayed token to be rejected, got code=%d msg=%s", code, msg)
	}
}
