package opscenter

import (
	"context"
	"encoding/json"
	"errors"
)

// Store is a single-controller persistent state slot. No network calls occur
// until both the state transition and notification claim have been persisted.
type IncidentStore interface {
	Read() (string, error)
	Write(string, int64) error
}
type IncidentSender interface {
	Send(context.Context, []IncidentEvent) error
}

func ReadIncidents(store IncidentStore) (IncidentState, error) {
	raw, err := store.Read()
	if err != nil {
		return IncidentState{}, err
	}
	return ParseIncidents(raw)
}
func writeIncidents(store IncidentStore, s IncidentState, now int64) error {
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return store.Write(string(b), now)
}
func PollIncidents(ctx context.Context, store IncidentStore, samples []NodeSample, now int64, sender IncidentSender) error {
	return PollIncidentsWithThresholds(ctx, store, samples, now, sender, DefaultThresholds())
}

func PollIncidentsWithThresholds(ctx context.Context, store IncidentStore, samples []NodeSample, now int64, sender IncidentSender, rules AlertThresholds) error {
	return PollIncidentsWithNodeThresholds(ctx, store, samples, now, sender, rules, nil)
}
func PollIncidentsWithNodeThresholds(ctx context.Context, store IncidentStore, samples []NodeSample, now int64, sender IncidentSender, rules AlertThresholds, overrides NodeThresholds) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, err := ReadIncidents(store)
	if err != nil {
		return err
	}
	if err = s.AdvanceWithNodeThresholds(samples, now, sender != nil, rules, overrides); err != nil {
		return err
	}
	if sender == nil {
		s.DisablePending()
	}
	var batch []IncidentEvent
	if sender != nil {
		batch = s.Claim(now)
	}
	if err = writeIncidents(store, s, now); err != nil {
		return err
	}
	if len(batch) == 0 {
		return nil
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	sendErr := sender.Send(ctx, batch)
	s.Finish(batch, sendErr == nil, now)
	if err = writeIncidents(store, s, now); err != nil {
		return err
	}
	if sendErr != nil {
		return errors.New("Telegram delivery failed; see incident history")
	}
	return nil
}
