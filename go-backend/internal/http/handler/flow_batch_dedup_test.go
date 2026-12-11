package handler

import (
	"testing"
	"time"
)

// A traffic upload the agent retries with the same batch ID (its "ok" was lost)
// must be applied once; a different ID, another node, or an expired entry is
// applied again. Uploads without an ID are always applied.
func TestAcceptFlowUploadBatchDeduplicatesPerNode(t *testing.T) {
	h := &Handler{}
	now := time.Unix(1_700_000_000, 0)

	if !h.acceptFlowUploadBatch(1, "b1", now) {
		t.Fatal("first delivery of a batch must be applied")
	}
	if h.acceptFlowUploadBatch(1, "b1", now.Add(time.Second)) {
		t.Fatal("a retried batch with the same ID must not be applied twice")
	}
	if !h.acceptFlowUploadBatch(2, "b1", now) {
		t.Fatal("the same batch ID from another node is a different batch")
	}
	if !h.acceptFlowUploadBatch(1, "b2", now) {
		t.Fatal("a new batch ID must be applied")
	}
	if !h.acceptFlowUploadBatch(1, "b1", now.Add(flowBatchSeenTTL+time.Second)) {
		t.Fatal("an expired batch ID must be accepted again")
	}
}

func TestAcceptFlowUploadBatchIgnoresMissingOrMalformedIDs(t *testing.T) {
	h := &Handler{}
	now := time.Now()

	for _, id := range []string{"", "   ", "has space", "bad/char", string(make([]byte, flowBatchIDMaxLen+1))} {
		if !h.acceptFlowUploadBatch(1, id, now) || !h.acceptFlowUploadBatch(1, id, now) {
			t.Fatalf("batch id %q must never be de-duplicated", id)
		}
	}
	if len(h.flowBatchSeen) != 0 {
		t.Fatalf("malformed ids must not be recorded, got %d entries", len(h.flowBatchSeen))
	}
}

func TestAcceptFlowUploadBatchBoundsMemory(t *testing.T) {
	h := &Handler{}
	now := time.Now()
	for i := 0; i < flowBatchSeenMaxItems+500; i++ {
		h.acceptFlowUploadBatch(int64(i), "x", now)
	}
	if len(h.flowBatchSeen) > flowBatchSeenMaxItems {
		t.Fatalf("seen set grew to %d entries, cap is %d", len(h.flowBatchSeen), flowBatchSeenMaxItems)
	}
	// The newest entry must still be recorded after eviction.
	if h.acceptFlowUploadBatch(int64(flowBatchSeenMaxItems+499), "x", now) {
		t.Fatal("the most recent batch must survive eviction")
	}
}
