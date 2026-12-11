package dnspublish

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

const dnsPodHost = "dnspod.tencentcloudapi.com"

var errDNSPod = errors.New("DNSPod 请求失败或记录状态不受支持；请在控制台检查后重新预览")

type dnsPod struct {
	zone, id, secret, endpoint string
	client                     *http.Client
	now                        func() time.Time
}

// Separate namespace in the preview fingerprint; actual zone is sent by name, not ID.
func NewDNSPodService(zone, id, secret string) Service {
	zone = domain(zone)
	sum := sha256.Sum256([]byte("dnspod:" + zone + ":" + id))
	c := Config{ZoneID: hex.EncodeToString(sum[:16]), ZoneName: zone}
	if strings.TrimSpace(id) != "" && strings.TrimSpace(secret) != "" {
		c.Token = "configured"
	}
	return Service{Config: c, Provider: &dnsPod{zone, id, secret, "https://" + dnsPodHost, &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, time.Now}}
}
func shaHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
func signMAC(k []byte, v string) []byte {
	h := hmac.New(sha256.New, k)
	h.Write([]byte(v))
	return h.Sum(nil)
}
func dnsPodSign(id, secret, action string, body []byte, now time.Time) string {
	date := now.UTC().Format("2006-01-02")
	scope := date + "/dnspod/tc3_request"
	headers := "content-type:application/json; charset=utf-8\nhost:" + dnsPodHost + "\nx-tc-action:" + strings.ToLower(action) + "\n"
	signed := "content-type;host;x-tc-action"
	canonical := "POST\n/\n\n" + headers + "\n" + signed + "\n" + shaHex(body)
	sts := fmt.Sprintf("TC3-HMAC-SHA256\n%d\n%s\n%s", now.Unix(), scope, shaHex([]byte(canonical)))
	k := signMAC(signMAC(signMAC([]byte("TC3"+secret), date), "dnspod"), "tc3_request")
	return "TC3-HMAC-SHA256 Credential=" + id + "/" + scope + ", SignedHeaders=" + signed + ", Signature=" + hex.EncodeToString(signMAC(k, sts))
}
func (p *dnsPod) call(ctx context.Context, action string, data any, out any) error {
	body, e := json.Marshal(data)
	if e != nil {
		return errDNSPod
	}
	now := p.now()
	req, e := http.NewRequestWithContext(ctx, "POST", p.endpoint+"/", bytes.NewReader(body))
	if e != nil {
		return errDNSPod
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Host = dnsPodHost
	req.Header.Set("X-TC-Action", action)
	req.Header.Set("X-TC-Version", "2021-03-23")
	req.Header.Set("X-TC-Timestamp", fmt.Sprint(now.Unix()))
	req.Header.Set("Authorization", dnsPodSign(p.id, p.secret, action, body, now))
	resp, e := p.client.Do(req)
	if e != nil {
		return errDNSPod
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return errDNSPod
	}
	b, e := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024+1))
	if e != nil || len(b) > 2*1024*1024 {
		return errDNSPod
	}
	var envelope struct{ Response json.RawMessage }
	var meta struct {
		Error     *struct{ Code string }
		RequestId string
	}
	if json.Unmarshal(b, &envelope) != nil || json.Unmarshal(envelope.Response, &meta) != nil || meta.Error != nil || meta.RequestId == "" || json.Unmarshal(envelope.Response, out) != nil {
		return errDNSPod
	}
	return nil
}
func (p *dnsPod) sub(name string) (string, error) {
	if !validDomain(name) || !strings.HasSuffix(name, "."+p.zone) {
		return "", errDNSPod
	}
	return strings.TrimSuffix(name, "."+p.zone), nil
}

// The provider may take 30 seconds to index a successful create. Prevent immediate
// re-apply of an ambiguous or successful write in this process. Not a distributed lock.
var podCooldown = struct {
	sync.Mutex
	until map[string]time.Time
}{until: map[string]time.Time{}}

func (p *dnsPod) cooldownKey(name string) string { return p.zone + "/" + name }
func (p *dnsPod) List(ctx context.Context, name string) ([]Record, error) {
	sub, e := p.sub(name)
	if e != nil {
		return nil, e
	}
	podCooldown.Lock()
	until := podCooldown.until[p.cooldownKey(name)]
	podCooldown.Unlock()
	if p.now().Before(until) {
		return nil, errors.New("DNSPod indexing cooldown")
	}
	out := []Record{}
	seen := map[uint64]bool{}
	for page := 0; page < 10; page++ {
		var res struct {
			RecordList *[]struct {
				RecordId                                                 uint64
				Value, Status, Name, LineId, Type, MonitorStatus, Remark string
				Weight                                                   *int
				TTL                                                      int
			}
		}
		if e = p.call(ctx, "DescribeRecordList", map[string]any{"Domain": p.zone, "SubDomain": sub, "Offset": page * 100, "Limit": 100, "ErrorOnEmpty": "no"}, &res); e != nil || res.RecordList == nil {
			return nil, errDNSPod
		}
		for _, r := range *res.RecordList {
			// Never silently ignore split-line, paused, weighted or monitored records.
			if domain(r.Name) != sub || r.RecordId == 0 || seen[r.RecordId] || r.Status != "ENABLE" || r.LineId != "0" || r.MonitorStatus != "" || (r.Weight != nil && *r.Weight != 0) {
				return nil, errDNSPod
			}
			seen[r.RecordId] = true
			out = append(out, Record{ID: fmt.Sprint(r.RecordId), Name: name, Type: r.Type, Content: r.Value, TTL: r.TTL, Comment: r.Remark})
		}
		if len(*res.RecordList) < 100 {
			return out, nil
		}
	}
	return nil, errDNSPod
}
func (p *dnsPod) Create(ctx context.Context, r Record) (Record, error) {
	sub, e := p.sub(r.Name)
	if e != nil {
		return Record{}, e
	}
	if r.Proxied || (r.Type != "A" && r.Type != "AAAA") {
		return Record{}, errDNSPod
	}
	// Apply holds the common process lock. Record cooldown before the attempt;
	// an ambiguous response could still mean the remote write took effect.
	podCooldown.Lock()
	for k, t := range podCooldown.until {
		if !p.now().Before(t) {
			delete(podCooldown.until, k)
		}
	}
	podCooldown.until[p.cooldownKey(r.Name)] = p.now().Add(40 * time.Second)
	podCooldown.Unlock()
	var res struct{ RecordId uint64 }
	if e = p.call(ctx, "CreateRecord", map[string]any{"Domain": p.zone, "SubDomain": sub, "RecordType": r.Type, "RecordLine": "默认", "RecordLineId": "0", "Value": r.Content, "TTL": r.TTL, "Status": "ENABLE"}, &res); e != nil || res.RecordId == 0 {
		return Record{}, errDNSPod
	}
	r.ID = fmt.Sprint(res.RecordId)
	return r, nil
}
