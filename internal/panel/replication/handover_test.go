package replication

import (
	"testing"
	"time"
)

func TestHandover(t *testing.T) {
	if err := Drill("a", "b"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := NewPair("a", "b", now)
	now = now.Add(2 * time.Minute)
	e := Evidence{Healthy: true, Consistent: true, Auto: true, OfflineFor: 2 * time.Minute}
	for _, mutate := range []func(*Evidence){
		func(x *Evidence) { x.Healthy = false }, func(x *Evidence) { x.Consistent = false }, func(x *Evidence) { x.Auto = false },
		func(x *Evidence) { x.Lag = 6 * time.Minute }, func(x *Evidence) { x.OfflineFor = time.Second }, func(x *Evidence) { x.Maintenance = true },
	} {
		bad := e
		mutate(&bad)
		if p.Step("takeover", 1, now, bad) == nil {
			t.Fatal(bad)
		}
	}
	e.Maintenance = true
	e.Manual = true
	e.PrimaryLocked = true
	if p.Step("takeover", 1, now, e) != nil {
		t.Fatal(p)
	}
	if p.Step("lock", 1, now, e) == nil || p.Step("lock", 2, now, e) == nil {
		t.Fatal("accepted stale epoch or missing lock")
	}
	e.StandbyLocked = true
	if p.Step("lock", 2, now, e) != nil || p.Step("return", 3, now, e) == nil {
		t.Fatal("unverified return")
	}
	e.Verified = true
	if p.Step("return", 3, now, e) == nil {
		t.Fatal("unresolved conflicts")
	}
}
