package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestGlobalTrafficManagerRemoveServicesDropsCachedEntries(t *testing.T) {
	m := &GlobalTrafficManager{serviceTraffic: map[string]*ServiceTraffic{
		"svc-a": {ServiceName: "svc-a"},
		"svc-b": {ServiceName: "svc-b"},
	}}

	m.RemoveServices("svc-a")

	if _, ok := m.serviceTraffic["svc-a"]; ok {
		t.Fatalf("expected svc-a traffic entry to be removed")
	}
	if _, ok := m.serviceTraffic["svc-b"]; !ok {
		t.Fatalf("expected svc-b traffic entry to remain")
	}
}

func TestGlobalTrafficManagerRemoveServicesKeepsUnreportedBytes(t *testing.T) {
	m := &GlobalTrafficManager{serviceTraffic: map[string]*ServiceTraffic{
		"svc-a": {ServiceName: "svc-a", UpBytes: 1},
	}}

	m.RemoveServices("svc-a")

	if _, ok := m.serviceTraffic["svc-a"]; !ok {
		t.Fatalf("an entry with unreported bytes must survive RemoveServices until it is uploaded")
	}
}

func TestGlobalTrafficManagerRetainServicesDropsStaleEntries(t *testing.T) {
	m := &GlobalTrafficManager{serviceTraffic: map[string]*ServiceTraffic{
		"svc-a": {ServiceName: "svc-a"},
		"svc-b": {ServiceName: "svc-b"},
	}}

	m.RetainServices(map[string]struct{}{"svc-b": {}})

	if _, ok := m.serviceTraffic["svc-a"]; ok {
		t.Fatalf("expected stale svc-a traffic entry to be removed")
	}
	if _, ok := m.serviceTraffic["svc-b"]; !ok {
		t.Fatalf("expected active svc-b traffic entry to remain")
	}
}

func TestGlobalTrafficManagerAddTrafficIgnoresUnregisteredService(t *testing.T) {
	m := &GlobalTrafficManager{serviceTraffic: make(map[string]*ServiceTraffic)}

	m.AddTraffic("deleted-service", 10, 20)

	if _, ok := m.serviceTraffic["deleted-service"]; ok {
		t.Fatalf("expected unregistered service traffic to be ignored")
	}
}

func TestGlobalTrafficManagerCollectAndReportDropsStaleEntriesAfterReporting(t *testing.T) {
	origReportDo := reportDo
	origReportURL := httpReportURL
	origAESCrypto := httpAESCrypto
	defer func() {
		reportDo = origReportDo
		httpReportURL = origReportURL
		httpAESCrypto = origAESCrypto
	}()

	httpReportURL = "http://panel.example.com/flow/upload?secret=abc"
	httpAESCrypto = nil

	var requestBody string
	var batchHeader string
	reportDo = func(_ context.Context, req *http.Request, _ time.Duration) (*http.Response, error) {
		body, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		requestBody = string(body)
		batchHeader = req.Header.Get(trafficBatchIDHeader)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader("ok")),
		}, nil
	}

	m := &GlobalTrafficManager{
		serviceTraffic: map[string]*ServiceTraffic{
			"stale-service": {ServiceName: "stale-service", UpBytes: 10, DownBytes: 20},
		},
		ctx: context.Background(),
	}

	m.collectAndReport()

	if !strings.Contains(requestBody, "stale-service") {
		t.Fatalf("expected pending stale traffic to be reported first, body=%s", requestBody)
	}
	if batchHeader == "" {
		t.Fatalf("expected the upload to carry a %s header", trafficBatchIDHeader)
	}
	if _, ok := m.serviceTraffic["stale-service"]; ok {
		t.Fatalf("expected stale traffic entry to be removed after report collection")
	}
	if m.pending != nil {
		t.Fatalf("an acknowledged batch must not stay pending")
	}
}

// A failed upload must not lose traffic, and the retry must be the very same
// batch (same ID, same counters) so the panel can de-duplicate it.
func TestCollectAndReportRetriesSameBatchUntilAcknowledged(t *testing.T) {
	orig := sendBatchTrafficReportFn
	defer func() { sendBatchTrafficReportFn = orig }()

	m := &GlobalTrafficManager{serviceTraffic: map[string]*ServiceTraffic{}, ctx: context.Background()}
	m.serviceTraffic["svc-a"] = &ServiceTraffic{ServiceName: "svc-a", UpBytes: 100, DownBytes: 200}
	m.serviceTraffic["svc-b"] = &ServiceTraffic{ServiceName: "svc-b", UpBytes: 5, DownBytes: 0}

	type attempt struct {
		id    string
		items []TrafficReportItem
	}
	var sent []attempt
	sendBatchTrafficReportFn = func(_ context.Context, id string, items []TrafficReportItem) (bool, error) {
		sent = append(sent, attempt{id, items})
		switch len(sent) {
		case 1:
			return false, errors.New("panel unreachable")
		case 2:
			return false, nil // HTTP 200 without "ok"
		}
		return true, nil
	}

	m.collectAndReport()
	// Traffic that arrives while the first batch is still unacknowledged must
	// not be merged into it: the retry has to stay byte-identical. (The test
	// services are not in the registry, so the drained entry was dropped as
	// stale; AddTraffic would recreate it in production.)
	m.serviceTraffic["svc-a"] = &ServiceTraffic{ServiceName: "svc-a", UpBytes: 7}
	m.collectAndReport()
	m.collectAndReport()

	if len(sent) != 3 {
		t.Fatalf("expected 3 upload attempts, got %d", len(sent))
	}
	if sent[0].id == "" {
		t.Fatal("batch ID must not be empty")
	}
	for i, a := range sent {
		if a.id != sent[0].id {
			t.Fatalf("attempt %d used batch ID %q, want the original %q", i+1, a.id, sent[0].id)
		}
		got := map[string][2]int64{}
		for _, item := range a.items {
			got[item.N] = [2]int64{item.U, item.D}
		}
		if got["svc-a"] != [2]int64{100, 200} || got["svc-b"] != [2]int64{5, 0} {
			t.Fatalf("attempt %d reported %v, want the original counters each time", i+1, got)
		}
	}
	if m.pending != nil {
		t.Fatal("pending batch must be cleared after a successful upload")
	}

	// The bytes that arrived meanwhile go out as a new batch with a new ID.
	m.collectAndReport()
	if len(sent) != 4 {
		t.Fatalf("expected the deferred traffic to be uploaded as a 4th batch, got %d attempts", len(sent))
	}
	if sent[3].id == sent[0].id {
		t.Fatal("a new batch must get a new ID")
	}
	if len(sent[3].items) != 1 || sent[3].items[0].N != "svc-a" || sent[3].items[0].U != 7 || sent[3].items[0].D != 0 {
		t.Fatalf("unexpected deferred batch: %+v", sent[3].items)
	}

	m.collectAndReport()
	if len(sent) != 4 {
		t.Fatalf("nothing left to upload, got %d attempts", len(sent))
	}
}

func TestCollectAndReportSkipsEmptyCounters(t *testing.T) {
	orig := sendBatchTrafficReportFn
	defer func() { sendBatchTrafficReportFn = orig }()

	calls := 0
	sendBatchTrafficReportFn = func(_ context.Context, _ string, _ []TrafficReportItem) (bool, error) {
		calls++
		return true, nil
	}
	m := &GlobalTrafficManager{serviceTraffic: map[string]*ServiceTraffic{"idle": {ServiceName: "idle"}}, ctx: context.Background()}
	m.collectAndReport()
	if calls != 0 {
		t.Fatalf("no upload expected for zero counters, got %d", calls)
	}
}

func TestNewTrafficBatchIDShape(t *testing.T) {
	seen := map[string]struct{}{}
	for i := 0; i < 1000; i++ {
		id := newTrafficBatchID()
		if len(id) == 0 || len(id) > 64 {
			t.Fatalf("bad batch id length: %q", id)
		}
		for _, c := range id {
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c == '-') {
				t.Fatalf("batch id %q has a character the panel rejects: %q", id, c)
			}
		}
		if _, dup := seen[id]; dup {
			t.Fatalf("duplicate batch id %q", id)
		}
		seen[id] = struct{}{}
	}
}
