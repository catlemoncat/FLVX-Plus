package response

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteJSONUsesRealStatusForAuthFailures(t *testing.T) {
	cases := []struct {
		payload R
		status  int
	}{
		{OK("x"), http.StatusOK},
		{ErrDefault("业务错误"), http.StatusOK},
		{Err(-2, "db"), http.StatusOK},
		{Err(401, "未登录或token已过期"), http.StatusUnauthorized},
		{Err(403, "权限不足"), http.StatusForbidden},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		WriteJSON(rec, tc.payload)
		if rec.Code != tc.status {
			t.Fatalf("code %d: expected HTTP %d, got %d", tc.payload.Code, tc.status, rec.Code)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Fatalf("unexpected content type %q", ct)
		}
		var out R
		if err := json.NewDecoder(rec.Body).Decode(&out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Code != tc.payload.Code || out.Msg != tc.payload.Msg {
			t.Fatalf("body changed: %+v", out)
		}
	}
}
