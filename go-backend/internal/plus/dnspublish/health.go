package dnspublish

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Automatic reconciliation is deliberately separate from the manual publisher.
// Targets are fixed at startup by the operator, not supplied by web requests.
type HealthConfig struct {
	Request Request
	Port    int
	Mode    string // observe or active
	Owner   string // unique per deployment, required in active mode
}
type HealthEntry struct {
	IP        string `json:"ip"`
	State     string `json:"state"`
	Successes int    `json:"successes"`
	Failures  int    `json:"failures"`
	Reachable bool   `json:"reachable"`
	LatencyMs int64  `json:"latencyMs"`
	Published bool   `json:"published"`
}
type HealthStatus struct {
	Mode      string        `json:"mode"`
	Name      string        `json:"name"`
	Port      int           `json:"port"`
	CheckedAt int64         `json:"checkedAt"`
	DNSKnown  bool          `json:"dnsKnown"`
	Message   string        `json:"message"`
	Entries   []HealthEntry `json:"entries"`
}
type healthProvider interface {
	Provider
	Delete(context.Context, string) error
}
type probeFunc func(context.Context, string, int) (time.Duration, bool)
type Monitor struct {
	cfg      HealthConfig
	desired  []Record
	provider healthProvider
	probe    probeFunc
	cycle    sync.Mutex
	mu       sync.RWMutex
	status   HealthStatus
}

func NewMonitor(c Config, hc HealthConfig, p healthProvider) (*Monitor, error) {
	if hc.Mode != "observe" && hc.Mode != "active" {
		return nil, errors.New("DNS 健康模式必须为 observe 或 active")
	}
	if hc.Port < 1 || hc.Port > 65535 || len(hc.Request.Addresses) < 2 || hc.Request.TTL < 60 || hc.Request.TTL > 3600 {
		return nil, errors.New("DNS 健康检查需 2–16 个公网 IP、共同 TCP 端口和 60–3600 秒 TTL")
	}
	if hc.Mode == "active" && !zoneIDPattern.MatchString(hc.Owner) {
		return nil, errors.New("自动管理需要独立的 32 位十六进制实例标记")
	}
	name, want, err := desired(c, hc.Request)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, errDisabled
	}
	hc.Request.Name = name
	status := HealthStatus{Mode: hc.Mode, Name: name, Port: hc.Port, Message: "等待首次检查", Entries: []HealthEntry{}}
	for i := range want {
		if hc.Mode == "active" {
			want[i].Comment = "flvx-plus-health:" + hc.Owner
		}
		status.Entries = append(status.Entries, HealthEntry{IP: want[i].Content, State: "unknown"})
	}
	return &Monitor{cfg: hc, desired: want, provider: p, probe: probeTCP, status: status}, nil
}
func MonitorFromEnv(c Config, get func(string) string) (*Monitor, error) {
	mode := strings.TrimSpace(get("FLVX_PLUS_DNS_HEALTH_MODE"))
	if mode == "" || mode == "off" {
		return nil, nil
	}
	port, e := strconv.Atoi(get("FLVX_PLUS_DNS_HEALTH_PORT"))
	if e != nil {
		return nil, errors.New("DNS 健康端口无效")
	}
	ttl, e := strconv.Atoi(get("FLVX_PLUS_DNS_HEALTH_TTL"))
	if e != nil {
		return nil, errors.New("DNS 健康 TTL 无效")
	}
	return NewMonitor(c, HealthConfig{Mode: mode, Port: port, Owner: strings.TrimSpace(get("FLVX_PLUS_DNS_HEALTH_OWNER")), Request: Request{Name: get("FLVX_PLUS_DNS_HEALTH_NAME"), Addresses: strings.FieldsFunc(get("FLVX_PLUS_DNS_HEALTH_IPS"), func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }), TTL: ttl}}, newCloudflare(c))
}
func probeTCP(ctx context.Context, ip string, port int) (time.Duration, bool) {
	start := time.Now()
	d := net.Dialer{Timeout: 3 * time.Second}
	conn, e := d.DialContext(ctx, "tcp", net.JoinHostPort(ip, strconv.Itoa(port)))
	if e != nil {
		return 0, false
	}
	_ = conn.Close()
	return time.Since(start), true
}
func (m *Monitor) Status() HealthStatus {
	if m == nil {
		return HealthStatus{Mode: "off", Message: "DNS 健康检查未启用", Entries: []HealthEntry{}}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	s := m.status
	s.Entries = append([]HealthEntry{}, s.Entries...)
	return s
}
func (m *Monitor) Run(ctx context.Context) {
	if m == nil {
		return
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		m.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
func (m *Monitor) Tick(ctx context.Context) {
	if m == nil {
		return
	}
	m.cycle.Lock()
	defer m.cycle.Unlock()
	s := m.Status()
	var wg sync.WaitGroup
	for i := range s.Entries {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			v := &s.Entries[i]
			elapsed, ok := m.probe(ctx, v.IP, m.cfg.Port)
			v.Reachable = ok
			v.LatencyMs = elapsed.Milliseconds()
			if ok {
				v.Failures = 0
				if v.Successes < 3 {
					v.Successes++
				}
				if v.Successes >= 3 {
					v.State = "healthy"
				}
			} else {
				v.Successes = 0
				if v.Failures < 3 {
					v.Failures++
				}
				if v.Failures >= 3 {
					v.State = "unhealthy"
				}
			}
		}(i)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	s.CheckedAt = time.Now().UnixMilli()
	s.Message = m.reconcile(ctx, &s)
	m.mu.Lock()
	m.status = s
	m.mu.Unlock()
}
func (m *Monitor) records(ctx context.Context) (map[string]Record, error) {
	rows, e := m.provider.List(ctx, m.cfg.Request.Name)
	if e != nil {
		return nil, errProvider
	}
	out := map[string]Record{}
	want := map[string]Record{}
	for _, r := range m.desired {
		want[r.Content] = r
	}
	for _, r := range rows {
		if domain(r.Name) != m.cfg.Request.Name {
			continue
		}
		r.Type = strings.ToUpper(r.Type)
		if r.Type == "CNAME" || r.Type == "NS" {
			return nil, errors.New("存在 CNAME / NS 冲突，停止自动操作")
		}
		if r.Type != "A" && r.Type != "AAAA" {
			continue
		}
		a, e := netip.ParseAddr(r.Content)
		if e != nil {
			return nil, errors.New("存在无效解析，停止操作")
		}
		r.Content = a.Unmap().String()
		w, ok := want[r.Content]
		if !ok || w.Type != r.Type || r.Proxied || r.ID == "" || (m.cfg.Mode == "active" && r.Comment != w.Comment) {
			return nil, errors.New("存在未纳管、代理或非候选解析，停止操作")
		}
		if _, dup := out[r.Content]; dup {
			return nil, errors.New("存在重复解析，停止操作")
		}
		out[r.Content] = r
	}
	return out, nil
}
func (m *Monitor) reconcile(ctx context.Context, s *HealthStatus) string {
	s.DNSKnown = false
	// The manual publisher uses the same process-local lock. Never remove records
	// unless a distinct currently reachable, stable and published target remains.
	if !publishMu.TryLock() {
		return "DNS 发布忙，本轮跳过"
	}
	defer publishMu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	rows, e := m.records(ctx)
	if e != nil {
		return e.Error()
	}
	setPublished := func() {
		for i := range s.Entries {
			_, s.Entries[i].Published = rows[s.Entries[i].IP]
		}
	}
	setPublished()
	s.DNSKnown = true
	if m.cfg.Mode != "active" {
		return "观察模式：仅检查 TCP 和 DNS，不修改解析"
	}
	stable := map[string]bool{}
	bad := map[string]bool{}
	for _, v := range s.Entries {
		stable[v.IP] = v.State == "healthy" && v.Reachable && v.Successes >= 3
		bad[v.IP] = v.State == "unhealthy" && v.Failures >= 3
	}
	healthy := false
	for _, ok := range stable {
		healthy = healthy || ok
	}
	if !healthy {
		return "没有连续健康的入口，保留现有解析"
	}
	// Limit each cycle to one mutation; next cycle rereads the authoritative state.
	for _, w := range m.desired {
		if stable[w.Content] {
			if _, ok := rows[w.Content]; !ok {
				s.DNSKnown = false
				if ctx.Err() != nil {
					return "检查已取消"
				}
				if _, e := m.provider.Create(ctx, w); e != nil {
					return "新增解析未确认，下轮重新读取"
				}
				return "已请求恢复健康入口，下轮确认解析"
			}
		}
	}
	for _, v := range s.Entries {
		r, ok := rows[v.IP]
		if !ok || !bad[v.IP] {
			continue
		}
		alternate := false
		for ip := range rows {
			if ip != v.IP && stable[ip] && rows[ip].Type == r.Type {
				alternate = true
			}
		}
		if !alternate {
			continue
		}
		// Re-read immediately before mutation to detect changes since the first list.
		fresh, e := m.records(ctx)
		if e != nil {
			return e.Error()
		}
		if len(fresh) != len(rows) {
			return "解析已变化，下轮重试"
		}
		for ip, old := range rows {
			if fresh[ip] != old {
				return "解析已变化，下轮重试"
			}
		}
		if ctx.Err() != nil {
			return "检查已取消"
		}
		s.DNSKnown = false
		if e := m.provider.Delete(ctx, r.ID); e != nil {
			return "摘除未确认，下轮重新读取"
		}
		return "已请求摘除连续故障入口，下轮确认解析"
	}
	for _, v := range s.Entries {
		if bad[v.IP] && v.Published {
			return "保留故障地址：没有同地址族的稳定健康备用入口"
		}
	}
	return "无需调整解析"
}
func (m *Monitor) ActiveName() string {
	if m != nil && m.cfg.Mode == "active" {
		return m.cfg.Request.Name
	}
	return ""
}
func (m *Monitor) HTTP(admin func(*http.Request) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		code := 0
		msg := "操作成功"
		var data any
		if admin == nil || !admin(r) {
			code = 403
			msg = "仅管理员可查看"
		} else if r.Method != "POST" {
			code = -1
			msg = "请求方法错误"
		} else {
			data = m.Status()
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"code": code, "msg": msg, "data": data, "ts": time.Now().UnixMilli()})
	}
}
func (c *cloudflare) Delete(ctx context.Context, id string) error {
	if !zoneIDPattern.MatchString(id) {
		return errProvider
	}
	var out struct {
		ID string `json:"id"`
	}
	if e := c.call(ctx, "DELETE", "/"+id, nil, &out, nil); e != nil || out.ID != id {
		return errProvider
	}
	return nil
}
