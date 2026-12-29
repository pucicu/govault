package state

import (
	"errors"
	"testing"
)

func TestSealLocalRoundTripNeedsUnlock(t *testing.T) {
	s, _ := teamVault(t, nil)
	sealed, err := s.SealLocal([]byte("queued"))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.OpenLocal(sealed); err != nil || string(got) != "queued" {
		t.Fatalf("open = %q, %v", got, err)
	}
	s.Lock()
	if _, err := s.SealLocal([]byte("x")); !errors.Is(err, ErrLocked) {
		t.Fatalf("seal while locked = %v", err)
	}
	if _, err := s.OpenLocal(sealed); !errors.Is(err, ErrLocked) {
		t.Fatalf("open while locked = %v", err)
	}
}
