package opscenter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var tokenPattern = regexp.MustCompile(`^[0-9]{3,20}:[A-Za-z0-9_-]{20,100}$`)
var chatPattern = regexp.MustCompile(`^-?[0-9]{1,20}$`)

type Telegram struct {
	token, chat string
	client      *http.Client
	origin      string
}

func NewTelegram(token, chat string) (*Telegram, error) {
	if token == "" && chat == "" {
		return nil, nil
	}
	if !tokenPattern.MatchString(token) || !chatPattern.MatchString(chat) {
		return nil, errors.New("invalid Telegram configuration")
	}
	return &Telegram{token, chat, &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, "https://api.telegram.org"}, nil
}
func (t *Telegram) Send(ctx context.Context, events []IncidentEvent) error {
	if t == nil || len(events) == 0 || len(events) > 10 {
		return errors.New("invalid notification batch")
	}
	lines := []string{"FLVX Plus · 节点告警"}
	kinds := map[string]string{"offline": "离线", "stale": "监控过期", "invalid": "监控异常", "cpu": "CPU", "memory": "内存", "disk": "磁盘"}
	for _, e := range events {
		name := strings.Join(strings.Fields(e.Alert.Name), " ")
		rs := []rune(name)
		if len(rs) > 80 {
			name = string(rs[:80])
		}
		transition := "触发"
		if e.Transition == "recovered" {
			transition = "恢复"
		}
		line := fmt.Sprintf("#%d %s · %s · %s", e.ID, transition, name, kinds[e.Alert.Kind])
		if e.Transition == "opened" && e.Alert.Value != nil {
			line += fmt.Sprintf(" %.1f%%", *e.Alert.Value)
		}
		lines = append(lines, line)
	}
	return t.sendText(ctx, strings.Join(lines, "\n"))
}
func (t *Telegram) Test(ctx context.Context) error {
	if t == nil {
		return errors.New("notification is disabled")
	}
	return t.sendText(ctx, "FLVX Plus · Telegram 通知测试")
}
func (t *Telegram) sendText(ctx context.Context, text string) error {
	body, _ := json.Marshal(map[string]string{"chat_id": t.chat, "text": text})
	req, err := http.NewRequestWithContext(ctx, "POST", t.origin+"/bot"+t.token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return errors.New("notification request failed")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := t.client.Do(req)
	if err != nil {
		return errors.New("Telegram request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Telegram HTTP %d", res.StatusCode)
	}
	var out struct {
		OK bool `json:"ok"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&out) != nil || !out.OK {
		return errors.New("Telegram did not confirm delivery")
	}
	return nil
}
