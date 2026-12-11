package assetplan

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

type diskStore struct{ dir, identity string }

func (s *diskStore) NodeIdentity(id int64) (string, error) {
	if id != 1 {
		return "", nil
	}
	return s.identity, nil
}
func (s *diskStore) Read(key string) (string, error) {
	b, e := os.ReadFile(filepath.Join(s.dir, key))
	if os.IsNotExist(e) {
		return "", nil
	}
	return string(b), e
}
func (s *diskStore) Write(key, value string, _ int64) error {
	return os.WriteFile(filepath.Join(s.dir, key), []byte(value), 0600)
}
func TestPersistenceAndNodeReplacement(t *testing.T) {
	st := &diskStore{t.TempDir(), Identity(1, 1, "test-secret")}
	s := Service{st}
	empty, err := s.Get(1)
	if err != nil || empty.Plan != Blank() || empty.SavedAt != 0 {
		t.Fatal(empty, err)
	}
	p := Plan{Monthly: " 321.30 ", QuotaGB: "6000", UsedGB: "4000", DaysLeft: "15", ExtraGB: "1000", ExtraCost: "100", CycleDays: 30}
	saved, err := s.Save(1, p)
	if err != nil || saved.SavedAt <= 0 || saved.Plan.Monthly != "321.30" {
		t.Fatal(saved, err)
	}
	// New service/store instance reads the actual persisted file.
	loaded, err := (Service{&diskStore{st.dir, st.identity}}).Get(1)
	if err != nil || loaded != saved {
		t.Fatal(loaded, err)
	}
	st.identity = Identity(1, 2, "different-secret")
	loaded, err = s.Get(1)
	if err != nil || loaded.Plan != Blank() || loaded.SavedAt != 0 {
		t.Fatal(loaded, err)
	}
	if _, err = s.Get(2); !errors.Is(err, ErrNodeMissing) {
		t.Fatal(err)
	}
}
func TestValidation(t *testing.T) {
	for _, p := range []Plan{{CycleDays: 0}, {CycleDays: 367}, {CycleDays: 30, Monthly: "NaN"}, {CycleDays: 30, Monthly: "-1"}, {CycleDays: 30, Monthly: "1e10"}, {CycleDays: 30, Monthly: "1.0000001"}, {CycleDays: 30, DaysLeft: "31"}, {CycleDays: 30, QuotaGB: "0"}, {CycleDays: 30, ExtraGB: "0"}, {CycleDays: 30, UsedGB: "1000000000001"}} {
		if _, e := p.Normalize(); !errors.Is(e, ErrInvalid) {
			t.Fatalf("accepted %+v", p)
		}
	}
	if _, e := (Plan{CycleDays: 30, Monthly: "0", DaysLeft: "0", UsedGB: "0", QuotaGB: "0.001"}).Normalize(); e != nil {
		t.Fatal(e)
	}
}
