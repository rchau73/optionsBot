package gateway

import (
	"sync"
	"time"
)

// HostSuspendMargin is how close to a host suspension a drop or timeout must
// be to count as the host's: the socket dies as the machine goes to sleep
// (the watchdog's last reading before it is up to one check, 10 s, earlier)
// and Deribit's heartbeat close or the dead TCP connection is read just after
// it wakes. #966: on 2026-12-02 and 2026-12-13 every bot counted 50–58 drops,
// 96 % of them within this margin of one of the day's 24–26 suspensions.
const HostSuspendMargin = 2 * time.Minute

// maxTracked bounds the drop and timeout times kept per day for attribution.
const maxTracked = 1000

// ConnStats says how stable a gateway's connection has been, for the monitor
// (/api/status). Counts are per UTC day and restart with the process; the
// times survive the day change so the last drop stays visible.
//
// CountingSince is when the counts began: the later of the gateway's start
// and the UTC midnight. Compare two bots' counts only over a similar window
// (#966: mvp's 0 drops after 6 minutes of uptime read as "clean" beside
// stable's 26 over 13 hours; the earlier bursts hit both environments alike).
//
// The *HostAsleepToday counts are the part of the day's drops and timeouts
// within HostSuspendMargin of a host suspension (the machine asleep, #966):
// drops_today − drops_host_asleep_today is what the network or the exchange
// did while the bot was running.
type ConnStats struct {
	Day                     string     `json:"day"`              // UTC date the counts are for
	CountingSince           time.Time  `json:"counting_since"`   // start of the window the counts cover
	DropsToday              int        `json:"drops_today"`      // connection lost (read error)
	ReconnectsToday         int        `json:"reconnects_today"` // successful reconnects
	TimeoutsToday           int        `json:"timeouts_today"`   // requests that got no reply in time
	HostSuspendsToday       int        `json:"host_suspends_today"`
	DropsHostAsleepToday    int        `json:"drops_host_asleep_today"`
	TimeoutsHostAsleepToday int        `json:"timeouts_host_asleep_today"`
	LastDropAt              *time.Time `json:"last_drop_at"` // null until the first drop
	LastDropReason          string     `json:"last_drop_reason,omitempty"`
	LastReconnectAt         *time.Time `json:"last_reconnect_at"`
	LastTimeoutAt           *time.Time `json:"last_timeout_at"`
	LastHostSuspendAt       *time.Time `json:"last_host_suspend_at"` // when the host woke; null until one
}

// event is one drop or timeout of the day and whether a suspension explains it.
type event struct {
	at     time.Time // wall clock only
	asleep bool
}

// suspension is one span the host was asleep, by the wall clock.
type suspension struct{ from, to time.Time }

// ConnTracker records drops, reconnects and timeouts. Every method takes now
// so tests can cross a UTC midnight. The zero value is ready to use; without
// Start its counts are taken to cover the whole UTC day.
type ConnTracker struct {
	mu       sync.Mutex
	s        ConnStats
	started  time.Time // when counting began (Start); zero = unknown
	drops    []event
	timeouts []event
	last     *suspension // the latest suspension, for drops read just after it
}

// Start records when counting began (the gateway's creation).
func (t *ConnTracker) Start(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.started = now
}

// rollDay zeroes the counts when now is on another UTC day and sets the
// window the counts cover. Caller holds mu.
func (t *ConnTracker) rollDay(now time.Time) {
	day := now.UTC().Format(time.DateOnly)
	if t.s.Day != day {
		t.s.Day = day
		t.s.DropsToday, t.s.ReconnectsToday, t.s.TimeoutsToday = 0, 0, 0
		t.s.HostSuspendsToday, t.s.DropsHostAsleepToday, t.s.TimeoutsHostAsleepToday = 0, 0, 0
		t.drops, t.timeouts = nil, nil
	}
	t.s.CountingSince = countingSince(t.started, now)
}

// countingSince is the later of started and now's UTC midnight: the counts
// restart with the process and at each UTC day.
func countingSince(started, now time.Time) time.Time {
	midnight := now.UTC().Truncate(24 * time.Hour)
	if started.After(midnight) {
		return started
	}
	return midnight
}

// nearSuspension reports whether at is within HostSuspendMargin of s (pure).
func nearSuspension(at time.Time, s suspension) bool {
	return !at.Before(s.from.Add(-HostSuspendMargin)) && !at.After(s.to.Add(HostSuspendMargin))
}

// record appends one event, keeping at most maxTracked, and reports whether
// the latest suspension explains it. Caller holds mu.
func (t *ConnTracker) record(list *[]event, now time.Time) bool {
	e := event{at: now.Round(0)}
	e.asleep = t.last != nil && nearSuspension(e.at, *t.last)
	if len(*list) >= maxTracked {
		*list = (*list)[1:]
	}
	*list = append(*list, e)
	return e.asleep
}

// Drop records a lost connection and why, and returns the day's drop count.
func (t *ConnTracker) Drop(now time.Time, reason string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rollDay(now)
	t.s.DropsToday++
	if t.record(&t.drops, now) {
		t.s.DropsHostAsleepToday++
	}
	t.s.LastDropAt = &now
	t.s.LastDropReason = reason
	return t.s.DropsToday
}

// Reconnect records a successful reconnect (subscriptions restored).
func (t *ConnTracker) Reconnect(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rollDay(now)
	t.s.ReconnectsToday++
	t.s.LastReconnectAt = &now
}

// Timeout records a request that got no reply in time.
func (t *ConnTracker) Timeout(now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rollDay(now)
	t.s.TimeoutsToday++
	if t.record(&t.timeouts, now) {
		t.s.TimeoutsHostAsleepToday++
	}
	t.s.LastTimeoutAt = &now
}

// HostSuspended records that the host was asleep from → to (wall clock) and
// attributes to it the day's drops and timeouts within HostSuspendMargin of
// that span — those already counted (the socket died as the host went to
// sleep) and those read in the margin after it. Returns how many already
// counted drops it attributed.
func (t *ConnTracker) HostSuspended(from, to, now time.Time) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rollDay(now)
	s := suspension{from: from.Round(0), to: to.Round(0)}
	t.last = &s
	t.s.HostSuspendsToday++
	woke := s.to
	t.s.LastHostSuspendAt = &woke
	drops := attribute(t.drops, s)
	t.s.DropsHostAsleepToday += drops
	t.s.TimeoutsHostAsleepToday += attribute(t.timeouts, s)
	return drops
}

// attribute marks the events near s not yet marked and returns how many.
func attribute(list []event, s suspension) int {
	n := 0
	for i := range list {
		if !list[i].asleep && nearSuspension(list[i].at, s) {
			list[i].asleep = true
			n++
		}
	}
	return n
}

// Stats returns a copy with today's counts as of now. The time pointers can
// be shared: a record always stores a new one and never writes through it.
func (t *ConnTracker) Stats(now time.Time) ConnStats {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.rollDay(now)
	return t.s
}

// ConnStats reports the connection's drops, reconnects and timeouts today.
func (g *Gateway) ConnStats() ConnStats { return g.conns.Stats(time.Now()) }

// NoteHostSuspended tells the gateway the host was asleep from → to, so the
// drops and timeouts it caused are counted apart (#966). The caller is the
// decision-loop watchdog, which detects the suspension.
func (g *Gateway) NoteHostSuspended(from, to time.Time) {
	if n := g.conns.HostSuspended(from, to, time.Now()); n > 0 {
		g.log.Info("drops while the host slept", "drops", n, "from", from.Round(0), "to", to.Round(0))
	}
}
