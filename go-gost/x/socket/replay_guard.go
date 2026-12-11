package socket

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

// Panel commands arrive inside an AES-GCM envelope. GCM authenticates the
// payload but does nothing against an on-path attacker that captured a whole
// envelope and sends it again later (for example a Delete/Pause/UpgradeAgent
// command observed while the agent talked to the panel over ws://). The outer
// "timestamp" field is plaintext and therefore worthless for this purpose.
//
// The panel puts the issue time ("ts", Unix milliseconds) inside the
// encrypted payload, next to the requestId. Both are mandatory: the agent
// fails closed and rejects commands without them, commands whose issue time
// is outside the allowed clock skew, and any requestId it has already seen
// within the replay memory window.

const (
	defaultCommandMaxClockSkew = 5 * time.Minute
	commandClockSkewEnv        = "FLUX_AGENT_COMMAND_MAX_SKEW"
	commandReplayMaxItems      = 20000
	commandReplayPruneEvery    = time.Minute
)

type replayGuard struct {
	mu        sync.Mutex
	seen      map[string]time.Time // requestId -> expiry
	lastPrune time.Time
	maxSkew   time.Duration
}

func (g *replayGuard) skew() time.Duration {
	if g.maxSkew > 0 {
		return g.maxSkew
	}
	if raw := strings.TrimSpace(os.Getenv(commandClockSkewEnv)); raw != "" {
		if d, err := time.ParseDuration(raw); err == nil && d >= time.Second && d <= 24*time.Hour {
			g.maxSkew = d
			return d
		}
		fmt.Printf("⚠️ 忽略无效的 %s=%q，使用默认 %s\n", commandClockSkewEnv, raw, defaultCommandMaxClockSkew)
	}
	g.maxSkew = defaultCommandMaxClockSkew
	return g.maxSkew
}

// check returns a non-empty, user-facing reason when the command must not run.
func (g *replayGuard) check(requestID string, issuedAtMillis int64, now time.Time) string {
	g.mu.Lock()
	defer g.mu.Unlock()

	requestID = strings.TrimSpace(requestID)
	if requestID == "" {
		return "命令缺少 requestId，已拒绝执行（面板版本过旧或消息被篡改）"
	}
	if issuedAtMillis <= 0 {
		return "命令缺少签发时间 ts，已拒绝执行（面板版本过旧或消息被篡改）"
	}

	skew := g.skew()
	drift := now.Sub(time.UnixMilli(issuedAtMillis))
	if drift > skew || drift < -skew {
		return fmt.Sprintf("命令签发时间与节点本机时间相差 %s，超过允许的 %s；已拒绝执行，请检查面板与节点的时间同步（NTP）",
			drift.Round(time.Second), skew)
	}

	if g.seen == nil {
		g.seen = make(map[string]time.Time)
	}
	if now.Sub(g.lastPrune) >= commandReplayPruneEvery {
		for id, expiry := range g.seen {
			if !expiry.After(now) {
				delete(g.seen, id)
			}
		}
		g.lastPrune = now
	}
	if expiry, ok := g.seen[requestID]; ok && expiry.After(now) {
		return "重复的命令 requestId，已拒绝执行（疑似重放）"
	}
	if len(g.seen) >= commandReplayMaxItems {
		// Defensive only: the panel issues far fewer commands per window. Evict
		// the oldest tenth instead of clearing everything, so a flood cannot
		// re-open the replay window for every id seen in the last few minutes.
		g.evictOldest(len(g.seen) / 10)
	}
	g.seen[requestID] = now.Add(2 * skew)
	return ""
}

// evictOldest drops the n entries with the earliest expiry. Caller holds g.mu.
func (g *replayGuard) evictOldest(n int) {
	if n <= 0 {
		n = 1
	}
	type entry struct {
		id     string
		expiry time.Time
	}
	entries := make([]entry, 0, len(g.seen))
	for id, expiry := range g.seen {
		entries = append(entries, entry{id, expiry})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].expiry.Before(entries[j].expiry) })
	for i := 0; i < n && i < len(entries); i++ {
		delete(g.seen, entries[i].id)
	}
}

// rejectReplayedCommand inspects a decrypted command envelope before it is
// parsed and dispatched. It reports true when the command was dropped; a
// failure response is sent so the panel does not wait for a timeout.
func (w *WebSocketReporter) rejectReplayedCommand(message []byte) bool {
	var head struct {
		Type      string `json:"type"`
		RequestId string `json:"requestId"`
		IssuedAt  int64  `json:"ts"`
	}
	if err := json.Unmarshal(message, &head); err != nil {
		return false // the regular parser reports malformed messages
	}
	if strings.TrimSpace(head.Type) == "" || head.Type == "call" {
		return false
	}
	reason := w.replay.check(head.RequestId, head.IssuedAt, time.Now())
	if reason == "" {
		return false
	}
	fmt.Printf("🛑 拒绝命令 %s (requestId=%s): %s\n", head.Type, head.RequestId, reason)
	w.sendCommandFailure(CommandMessage{Type: head.Type, RequestId: head.RequestId}, reason)
	return true
}
