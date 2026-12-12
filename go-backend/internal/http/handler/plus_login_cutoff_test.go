package handler

import (
	"testing"
	"time"
)

func TestPlusLoginIssueTimeKeepsNowWhenPastCutoff(t *testing.T) {
	now := time.Now()
	got, ok := plusLoginIssueTime(now, now.UnixMilli()-1)
	// The helper re-reads the wall clock (bcrypt may have taken a while), so
	// the result is "now or slightly later", never earlier and never a wait.
	if !ok || got.Before(now) {
		t.Fatalf("expected issue time at or after now, got %v ok=%v", got, ok)
	}
	if got.Sub(now) > 200*time.Millisecond {
		t.Fatalf("expected no wait when the cutoff is in the past, waited %v", got.Sub(now))
	}
}

func TestPlusLoginIssueTimeWaitsOutSameMillisecondCutoff(t *testing.T) {
	now := time.Now()
	cutoff := now.UnixMilli() + 20
	started := time.Now()
	got, ok := plusLoginIssueTime(now, cutoff)
	if !ok {
		t.Fatal("expected cutoff within grace to be accepted")
	}
	if got.UnixMilli() != cutoff+1 {
		t.Fatalf("expected issue time %d, got %d", cutoff+1, got.UnixMilli())
	}
	if time.Now().Before(got) {
		t.Fatalf("issue time %v is still in the future after waiting", got)
	}
	if elapsed := time.Since(started); elapsed > plusCutoffGrace+200*time.Millisecond {
		t.Fatalf("waited too long: %v", elapsed)
	}
}

func TestPlusLoginIssueTimeRejectsCutoffBeyondGrace(t *testing.T) {
	now := time.Now()
	started := time.Now()
	if _, ok := plusLoginIssueTime(now, now.Add(plusCutoffGrace+time.Second).UnixMilli()); ok {
		t.Fatal("expected far-future cutoff to fail closed")
	}
	if elapsed := time.Since(started); elapsed > 100*time.Millisecond {
		t.Fatalf("rejection must not wait, took %v", elapsed)
	}
}
