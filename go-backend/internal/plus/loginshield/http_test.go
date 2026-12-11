package loginshield

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHTTPBudgetOverRealLoopback(t *testing.T) {
	var g Guard
	next := func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		if _, err := io.ReadAll(r.Body); err != nil {
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			return
		}
		fmt.Fprint(w, "ok")
	}
	s := httptest.NewServer(g.ProtectHTTP(next, 64, func(w http.ResponseWriter, _ time.Duration) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer s.Close()
	client := s.Client()
	post := func(body string, i int) int {
		req, e := http.NewRequest("POST", s.URL, strings.NewReader(body))
		if e != nil {
			t.Fatal(e)
		}
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("198.51.100.%d", i%250+1))
		r, e := client.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		defer r.Body.Close()
		io.Copy(io.Discard, r.Body)
		if r.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("missing no-store")
		}
		return r.StatusCode
	}
	if got := post(strings.Repeat("x", 65), 0); got != 413 {
		t.Fatal(got)
	}
	for i := 1; i < PeerBudget; i++ {
		if got := post("ok", i); got != 200 {
			t.Fatal(i, got)
		}
	}
	if got := post("ok", 222); got != 429 {
		t.Fatal(got)
	}
	t.Log("120 real HTTP POST attempts; oversized body rejected; spoofed forwarded headers did not reset peer budget")
}

func TestDecodeJSONBodyLimit(t *testing.T) {
	var req struct {
		Username string `json:"username"`
	}
	for _, tc := range []struct {
		body string
		ok   bool
	}{{`{"username":"a"}`, true}, {"{\"username\":\"a\"} \n", true}, {`{"username":"a"}{}`, false}, {`{"username":"a","unexpected":true}`, false}, {`{"username":"a"}` + strings.Repeat(" ", 100), false}} {
		body := http.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(strings.NewReader(tc.body)), 64)
		if got := DecodeJSON(body, &req) == nil; got != tc.ok {
			t.Fatalf("%q: %v want %v", tc.body, got, tc.ok)
		}
	}
}

func TestPasskeyCompatibleWholeBody(t *testing.T) {
	var req struct {
		SessionID string `json:"sessionId"`
	}
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"sessionId":"abc","futureField":true}`, true},
		{`{"sessionId":"abc"} {}`, false},
		{`{"sessionId":"abc"}` + strings.Repeat(" ", 65536), false},
	} {
		body := http.MaxBytesReader(httptest.NewRecorder(), io.NopCloser(strings.NewReader(tc.body)), 64*1024)
		if got := DecodeJSONCompatible(body, &req) == nil; got != tc.ok {
			t.Fatalf("body len %d: %v want %v", len(tc.body), got, tc.ok)
		}
	}
}
