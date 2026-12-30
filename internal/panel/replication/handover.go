package replication

import (
	"errors"
	"time"
)

// Pair is a deterministic handover model. Time and confirmations are supplied
// by the caller. It has no authority to grant production node access.
type Pair struct {
	Primary, Standby, Writer, Isolated string
	Phase                              string
	Epoch                              uint64
	Until, Deadline                    time.Time
}
type Evidence struct {
	OfflineFor, Lag, Timeout                                                                               time.Duration
	Healthy, Consistent, Maintenance, Manual, Auto, PrimaryLocked, StandbyLocked, Verified, ConflictsSaved bool
}

var ErrUnsafe = errors.New("handover preconditions not met")

func NewPair(a, b string, now time.Time) Pair {
	if a == "" || b == "" || a == b {
		return Pair{}
	}
	return Pair{Primary: a, Standby: b, Writer: a, Phase: "primary", Epoch: 1, Until: now.Add(30 * time.Second)}
}
func (p Pair) CanWrite(node string, epoch uint64, now time.Time) bool {
	return node != "" && node == p.Writer && epoch == p.Epoch && now.Before(p.Until)
}
func (p *Pair) Step(action string, epoch uint64, now time.Time, e Evidence) error {
	if epoch != p.Epoch || p.Primary == "" {
		return ErrUnsafe
	}
	set := func(phase, writer string) {
		p.Phase = phase
		p.Writer = writer
		p.Epoch++
		p.Until = time.Time{}
		p.Deadline = time.Time{}
		if writer != "" {
			p.Until = now.Add(30 * time.Second)
		}
	}
	switch action {
	case "takeover":
		if p.Phase != "primary" || p.Standby == "" || !e.Healthy || !e.Consistent || e.Lag < 0 || e.Lag > 5*time.Minute || now.Before(p.Until) {
			return ErrUnsafe
		}
		if e.Maintenance {
			if !e.Manual || !e.PrimaryLocked {
				return ErrUnsafe
			}
		} else if e.OfflineFor < 90*time.Second || (!e.Manual && !e.Auto) {
			return ErrUnsafe
		}
		set("standby", p.Standby)
	case "lock":
		if p.Phase != "standby" || !e.Healthy || !e.PrimaryLocked || !e.StandbyLocked || !e.Manual || e.Timeout < 0 {
			return ErrUnsafe
		}
		set("locked", "")
		if e.Timeout > 0 {
			p.Deadline = now.Add(e.Timeout)
		}
	case "return":
		if p.Phase != "locked" || !e.Verified || !e.ConflictsSaved || !e.PrimaryLocked || !e.StandbyLocked || !e.Healthy || (!p.Deadline.IsZero() && !now.Before(p.Deadline)) {
			return ErrUnsafe
		}
		set("primary", p.Primary)
	case "cancel":
		if p.Phase != "locked" || !e.Healthy || !e.StandbyLocked {
			return ErrUnsafe
		}
		set("standby", p.Standby)
	case "promote":
		if p.Phase != "standby" || !e.Manual || !e.Healthy || !e.Verified {
			return ErrUnsafe
		}
		p.Isolated = p.Primary
		p.Primary = p.Standby
		p.Standby = ""
		set("primary", p.Primary)
	default:
		return ErrUnsafe
	}
	return nil
}

// Drill uses synthetic clocks and never updates the production routing table.
func Drill(a, b string) error {
	now := time.Unix(0, 0)
	p := NewPair(a, b, now)
	good := Evidence{OfflineFor: 90 * time.Second, Healthy: true, Consistent: true, Manual: true, Timeout: time.Hour, PrimaryLocked: true, StandbyLocked: true, ConflictsSaved: true, Verified: true}
	old := p.Epoch
	if p.Step("takeover", old, now, good) == nil {
		return ErrUnsafe
	}
	now = now.Add(90 * time.Second)
	if p.Step("takeover", old, now, good) != nil || p.CanWrite(a, old, now) || !p.CanWrite(b, p.Epoch, now) {
		return ErrUnsafe
	}
	promoted := p
	if promoted.Step("promote", p.Epoch, now, good) != nil || promoted.Isolated != a || promoted.Primary != b {
		return ErrUnsafe
	}
	if p.Step("lock", p.Epoch, now, good) != nil || p.Writer != "" {
		return ErrUnsafe
	}
	failed := p
	if failed.Step("return", failed.Epoch, failed.Deadline, good) == nil || failed.Step("cancel", failed.Epoch, failed.Deadline, good) != nil || failed.Writer != b {
		return ErrUnsafe
	}
	if p.Step("return", p.Epoch, now, good) != nil || !p.CanWrite(a, p.Epoch, now) || p.CanWrite(b, p.Epoch, now) {
		return ErrUnsafe
	}
	return nil
}
