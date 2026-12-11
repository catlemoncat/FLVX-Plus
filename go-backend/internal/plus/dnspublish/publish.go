// Package dnspublish implements opt-in DNS publication and a separate,
// explicitly enabled health controller for a dedicated DNS name.
package dnspublish

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const baseURL = "https://api.cloudflare.com/client/v4"
const maxAddresses = 16

var zoneIDPattern = regexp.MustCompile(`^[a-fA-F0-9]{32}$`)
var labelPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var publishMu sync.Mutex
var errDisabled = errors.New("DNS 发布未启用：需配置主控环境变量")
var errProvider = errors.New("DNS 服务商请求失败；请检查权限、网络、记录状态或发布冷却时间，重新预览")
var errStale = errors.New("预览已变化，请重新读取并确认")

type Config struct{ ZoneID, ZoneName, Token string }
type Request struct {
	Name        string   `json:"name"`
	Addresses   []string `json:"addresses"`
	TTL         int      `json:"ttl"`
	Fingerprint string   `json:"fingerprint,omitempty"`
	Confirm     string   `json:"confirm,omitempty"`
}
type Record struct {
	ID      string `json:"id,omitempty"`
	Name    string `json:"name"`
	Type    string `json:"type"`
	Content string `json:"content"`
	TTL     int    `json:"ttl"`
	Proxied bool   `json:"proxied"`
	Comment string `json:"comment,omitempty"`
}
type Plan struct {
	Name        string   `json:"name"`
	Existing    []Record `json:"existing"`
	Missing     []Record `json:"missing"`
	Blockers    []string `json:"blockers"`
	Fingerprint string   `json:"fingerprint"`
	Created     []Record `json:"created"`
}
type Provider interface {
	List(context.Context, string) ([]Record, error)
	Create(context.Context, Record) (Record, error)
}
type Service struct {
	Config   Config
	Provider Provider
}

func domain(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }
func validDomain(s string) bool {
	if len(s) > 253 {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if !labelPattern.MatchString(p) {
			return false
		}
	}
	return true
}
func (c Config) valid() bool {
	return zoneIDPattern.MatchString(c.ZoneID) && validDomain(domain(c.ZoneName)) && len(c.Token) > 0
}

// DNS-only publication accepts public-facing IPs. RFC1918/ULA, loopback,
// link-local, CGNAT and documentation/reserved ranges are rejected.
var excluded = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2001:2::/48"), netip.MustParsePrefix("3fff::/20"),
}

func publicIP(raw string) (netip.Addr, error) {
	a, e := netip.ParseAddr(strings.TrimSpace(raw))
	if e != nil || a.Zone() != "" {
		return netip.Addr{}, errors.New("必须填写有效公网 IP")
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return netip.Addr{}, errors.New("不能发布非公网地址")
	}
	for _, p := range excluded {
		if p.Contains(a) {
			return netip.Addr{}, errors.New("不能发布保留地址")
		}
	}
	if a.Is6() && !netip.MustParsePrefix("2000::/3").Contains(a) {
		return netip.Addr{}, errors.New("不支持非全球单播 IPv6")
	}
	return a, nil
}
func desired(c Config, q Request) (string, []Record, error) {
	if !c.valid() {
		return "", nil, errDisabled
	}
	name := domain(q.Name)
	zone := domain(c.ZoneName)
	if !validDomain(name) || !strings.HasSuffix(name, "."+zone) {
		return "", nil, errors.New("必须是已配置 DNS 区域下的完整子域名，不能使用根域名或通配符")
	}
	if q.TTL < 60 || q.TTL > 86400 || len(q.Addresses) == 0 || len(q.Addresses) > maxAddresses {
		return "", nil, errors.New("TTL 为 60–86400 秒，地址数量为 1–16")
	}
	out := []Record{}
	seen := map[string]bool{}
	for _, raw := range q.Addresses {
		a, e := publicIP(raw)
		if e != nil {
			return "", nil, e
		}
		ip := a.String()
		if seen[ip] {
			return "", nil, errors.New("地址重复")
		}
		seen[ip] = true
		typ := "AAAA"
		if a.Is4() {
			typ = "A"
		}
		out = append(out, Record{Name: name, Type: typ, Content: ip, TTL: q.TTL, Proxied: false})
	}
	sortRecords(out)
	return name, out, nil
}
func sortRecords(r []Record) {
	sort.Slice(r, func(i, j int) bool {
		a, _ := json.Marshal(r[i])
		b, _ := json.Marshal(r[j])
		return bytes.Compare(a, b) < 0
	})
}
func key(r Record) string { return r.Type + "/" + r.Content }
func (s Service) Preview(ctx context.Context, q Request) (Plan, error) {
	name, want, e := desired(s.Config, q)
	if e != nil {
		return Plan{}, e
	}
	if s.Provider == nil {
		return Plan{}, errDisabled
	}
	existing, e := s.Provider.List(ctx, name)
	if e != nil {
		return Plan{}, errProvider
	}
	p := Plan{Name: name, Existing: []Record{}, Missing: []Record{}, Blockers: []string{}, Created: []Record{}}
	wantKeys := map[string]bool{}
	found := map[string]bool{}
	for _, r := range want {
		wantKeys[key(r)] = true
	}
	for _, r := range existing {
		if domain(r.Name) != name {
			continue
		}
		r.Name = name
		r.Type = strings.ToUpper(r.Type)
		if r.Type == "A" || r.Type == "AAAA" {
			if a, e := netip.ParseAddr(r.Content); e == nil {
				r.Content = a.Unmap().String()
			}
			k := key(r)
			if !wantKeys[k] {
				p.Blockers = append(p.Blockers, "存在未选择的地址："+r.Content+"；请人工确认旧记录")
			}
			if r.Proxied {
				p.Blockers = append(p.Blockers, "现有地址启用了代理："+r.Content)
			}
			if found[k] {
				p.Blockers = append(p.Blockers, "存在重复解析："+r.Content)
			}
			found[k] = true
		} else if r.Type == "CNAME" || r.Type == "NS" {
			p.Blockers = append(p.Blockers, "存在冲突记录："+r.Type)
		}
		p.Existing = append(p.Existing, r)
	}
	for _, r := range want {
		if !found[key(r)] {
			p.Missing = append(p.Missing, r)
		}
	}
	sortRecords(p.Existing)
	sort.Strings(p.Blockers)
	b, _ := json.Marshal(struct {
		Zone              string
		Desired, Existing []Record
	}{s.Config.ZoneID, want, p.Existing})
	sum := sha256.Sum256(b)
	p.Fingerprint = hex.EncodeToString(sum[:])
	return p, nil
}

// Apply re-lists the records while holding a process-local publish lock. If a
// request fails midway, report successful additions; never delete to roll back.
func (s Service) Apply(ctx context.Context, q Request) (Plan, error) {
	if q.Fingerprint == "" || q.Confirm != domain(q.Name) {
		return Plan{}, errors.New("需要重新预览并输入完整域名确认")
	}
	if !publishMu.TryLock() {
		return Plan{}, errors.New("已有 DNS 发布请求正在处理，请重新预览")
	}
	defer publishMu.Unlock()
	p, e := s.Preview(ctx, q)
	if e != nil {
		return p, e
	}
	if p.Fingerprint != q.Fingerprint {
		return p, errStale
	}
	if len(p.Blockers) > 0 {
		return p, errors.New("存在冲突，禁止发布")
	}
	for _, r := range p.Missing {
		if ctx.Err() != nil {
			return p, errProvider
		}
		created, e := s.Provider.Create(ctx, r)
		if e != nil {
			return p, errProvider
		}
		p.Created = append(p.Created, created)
	}
	return p, nil
}

type cloudflare struct {
	zone, token, base string
	client            *http.Client
}

func NewCloudflare(c Config) Provider { return newCloudflare(c) }
func newCloudflare(c Config) *cloudflare {
	return &cloudflare{zone: c.ZoneID, token: c.Token, base: baseURL, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}
func (c *cloudflare) call(ctx context.Context, method, query string, body any, out any, meta *struct {
	TotalPages int `json:"total_pages"`
}) error {
	var reader io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return errProvider
		}
		reader = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, c.base+"/zones/"+c.zone+"/dns_records"+query, reader)
	if e != nil {
		return errProvider
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	res, e := c.client.Do(req)
	if e != nil {
		return errProvider
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return errProvider
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, 2*1024*1024+1))
	if e != nil || len(b) > 2*1024*1024 {
		return errProvider
	}
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
		Info    struct {
			TotalPages int `json:"total_pages"`
		} `json:"result_info"`
	}
	if json.Unmarshal(b, &envelope) != nil || !envelope.Success || len(envelope.Result) == 0 || string(envelope.Result) == "null" || json.Unmarshal(envelope.Result, out) != nil {
		return errProvider
	}
	if meta != nil {
		*meta = envelope.Info
	}
	return nil
}
func (c *cloudflare) List(ctx context.Context, name string) ([]Record, error) {
	out := []Record{}
	for page := 1; page <= 10; page++ {
		q := url.Values{"name.exact": {name}, "page": {fmt.Sprint(page)}, "per_page": {"100"}}
		var records []Record
		var info struct {
			TotalPages int `json:"total_pages"`
		}
		if e := c.call(ctx, "GET", "?"+q.Encode(), nil, &records, &info); e != nil {
			return nil, e
		}
		out = append(out, records...)
		if info.TotalPages > 0 && page >= info.TotalPages {
			return out, nil
		}
		if info.TotalPages == 0 && len(records) < 100 {
			return out, nil
		}
	}
	return nil, errProvider
}
func (c *cloudflare) Create(ctx context.Context, r Record) (Record, error) {
	var out Record
	e := c.call(ctx, "POST", "", r, &out, nil)
	if e != nil || out.ID == "" || domain(out.Name) != r.Name || out.Type != r.Type || out.Proxied || (r.Comment != "" && out.Comment != r.Comment) {
		return Record{}, errProvider
	}
	a, e := netip.ParseAddr(out.Content)
	if e != nil || a.Unmap().String() != r.Content {
		return Record{}, errProvider
	}
	return out, nil
}
