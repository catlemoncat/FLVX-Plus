package dnspublish

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDNSPodPreviewApplyHTTP(t *testing.T) {
	var writes int
	var badLine bool
	now := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	svc := NewDNSPodService("pod-example.com", "test-id", "test-secret")
	p := svc.Provider.(*dnsPod)
	p.now = func() time.Time { return now }
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil || r.Method != "POST" || r.Host != dnsPodHost || r.Header.Get("X-TC-Version") != "2021-03-23" || !strings.HasPrefix(r.Header.Get("Authorization"), "TC3-HMAC-SHA256 Credential=test-id/") {
			t.Error("invalid request")
			w.WriteHeader(400)
			return
		}
		if body["Domain"] != "pod-example.com" || body["SubDomain"] != "entry" {
			t.Error(body)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Header.Get("X-TC-Action") {
		case "DescribeRecordList":
			if body["ErrorOnEmpty"] != "no" {
				t.Error(body)
			}
			if badLine {
				w.Write([]byte(`{"Response":{"RequestId":"x","RecordList":[{"RecordId":1,"Name":"entry","Status":"ENABLE","LineId":"10=1","Type":"A","Value":"8.8.8.8","TTL":300}]}}`))
			} else {
				w.Write([]byte(`{"Response":{"RequestId":"x","RecordList":[]}}`))
			}
		case "CreateRecord":
			writes++
			if body["RecordLineId"] != "0" || body["Status"] != "ENABLE" {
				t.Error(body)
			}
			w.Write([]byte(`{"Response":{"RequestId":"x","RecordId":123}}`))
		default:
			t.Error("unexpected action")
		}
	}))
	defer server.Close()
	p.endpoint = server.URL
	p.client = server.Client()
	q := Request{Name: "entry.pod-example.com", Addresses: []string{"8.8.8.8"}, TTL: 300}
	plan, e := svc.Preview(context.Background(), q)
	if e != nil || len(plan.Missing) != 1 || writes != 0 {
		t.Fatal(plan, e)
	}
	q.Confirm = plan.Name
	q.Fingerprint = plan.Fingerprint
	got, e := svc.Apply(context.Background(), q)
	if e != nil || len(got.Created) != 1 || writes != 1 {
		t.Fatal(got, e)
	}
	if _, e = svc.Apply(context.Background(), q); e == nil || writes != 1 {
		t.Fatal("cooldown failed")
	}
	now = now.Add(time.Minute)
	badLine = true
	if _, e = svc.Preview(context.Background(), q); e == nil {
		t.Fatal("split line ignored")
	}
}
func TestDNSPodSignatureDeterministic(t *testing.T) {
	now := time.Unix(1600000000, 0)
	s := dnsPodSign("id", "secret", "CreateRecord", []byte(`{}`), now)
	if !strings.Contains(s, "Credential=id/2020-09-13/dnspod/tc3_request") || len(strings.Split(s, "Signature=")[1]) != 64 {
		t.Fatal(s)
	}
	if s == dnsPodSign("id", "secret", "CreateRecord", []byte(`{"a":1}`), now) {
		t.Fatal("payload not signed")
	}
	if s == dnsPodSign("id", "different", "CreateRecord", []byte(`{}`), now) {
		t.Fatal("secret not used")
	}
}
