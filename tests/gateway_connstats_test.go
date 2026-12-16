package tests

import (
	"context"
	"errors"
	"testing"
	"time"

	gw "optionsbot/internal/gateway"
)

// Scenario: a drop is visible — the gateway loses the connection, reconnects,
// and its stats show the drop and the reconnect (#87).
func TestGateway_DropIsVisibleAfterReconnect(t *testing.T) {
	m := newMockDeribit(t)
	g := connectGateway(t, m, testGatewayConfig())
	if s := g.ConnStats(); s.DropsToday != 0 || s.ReconnectsToday != 0 || s.LastDropAt != nil {
		t.Fatalf("fresh gateway: %+v", s)
	}

	before := time.Now()
	m.dropConnections()
	eventually(t, 3*time.Second, "reconnect counted", func() bool { return g.ConnStats().ReconnectsToday == 1 })

	s := g.ConnStats()
	if s.DropsToday != 1 {
		t.Errorf("drops_today = %d, want 1", s.DropsToday)
	}
	if s.LastDropAt == nil || s.LastDropAt.Before(before) {
		t.Errorf("last_drop_at = %v, want after %v", s.LastDropAt, before)
	}
	if s.LastDropReason == "" {
		t.Error("last_drop_reason is empty; the monitor should say why it dropped")
	}
	if s.LastReconnectAt == nil || s.LastReconnectAt.Before(*s.LastDropAt) {
		t.Errorf("last_reconnect_at = %v, want after the drop %v", s.LastReconnectAt, s.LastDropAt)
	}
	if s.Day != time.Now().UTC().Format(time.DateOnly) {
		t.Errorf("day = %q", s.Day)
	}
}

func TestGateway_TimeoutIsCounted(t *testing.T) {
	m := newMockDeribit(t)
	m.on("private/get_account_summary", func(gw.JSONRPCRequest) mockReply { return mockReply{noReply: true} })
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	g := gw.New(testGatewayConfig(), gw.WithEndpoint(m.url()), gw.WithRequestTimeout(100*time.Millisecond))
	if err := g.Connect(ctx); err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { g.Close() })

	_, err := g.Call(ctx, "private/get_account_summary", map[string]any{}, gw.PriorityLow)
	if !errors.Is(err, gw.ErrRequestTimeout) {
		t.Fatalf("want ErrRequestTimeout, got %v", err)
	}
	s := g.ConnStats()
	if s.TimeoutsToday < 1 || s.LastTimeoutAt == nil {
		t.Errorf("timeout not counted: %+v", s)
	}
	if s.DropsToday != 0 {
		t.Errorf("a timeout is not a drop: drops_today = %d", s.DropsToday)
	}
}

func TestConnTracker_CountsResetAtUTCMidnight(t *testing.T) {
	var tr gw.ConnTracker
	day1 := time.Date(2026, 10, 14, 23, 50, 0, 0, time.UTC)
	tr.Drop(day1, "EOF")
	tr.Reconnect(day1.Add(time.Second))
	tr.Timeout(day1.Add(2 * time.Second))
	tr.Drop(day1.Add(5*time.Minute), "reset by peer")

	s := tr.Stats(day1.Add(6 * time.Minute))
	if s.Day != "2026-10-14" || s.DropsToday != 2 || s.ReconnectsToday != 1 || s.TimeoutsToday != 1 {
		t.Fatalf("day 1: %+v", s)
	}
	if s.LastDropReason != "reset by peer" || !s.LastDropAt.Equal(day1.Add(5*time.Minute)) {
		t.Errorf("last drop = %v %q", s.LastDropAt, s.LastDropReason)
	}

	s = tr.Stats(day1.Add(20 * time.Minute)) // 00:10 UTC next day
	if s.Day != "2026-10-15" || s.DropsToday != 0 || s.ReconnectsToday != 0 || s.TimeoutsToday != 0 {
		t.Errorf("counts must restart on a new UTC day: %+v", s)
	}
	if s.LastDropAt == nil || s.LastReconnectAt == nil || s.LastTimeoutAt == nil {
		t.Errorf("the last times stay visible across the day change: %+v", s)
	}
}

// #966: mvp's 0 drops six minutes after a deploy were read as "clean" beside
// stable's 26 over 13 hours. The counts say what window they cover: the later
// of the gateway's start and the UTC midnight.
func TestConnTracker_CountingSinceIsTheWindowTheCountsCover(t *testing.T) {
	midnight := time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC)
	restartedToday := time.Date(2026, 12, 2, 11, 54, 0, 0, time.UTC)
	cases := []struct {
		name    string
		started time.Time // zero = Start never called
		now     time.Time
		want    time.Time
	}{
		{"started today: since the start", restartedToday, restartedToday.Add(6 * time.Minute), restartedToday},
		{"started yesterday: since midnight", midnight.Add(-13 * time.Hour), midnight.Add(12 * time.Hour), midnight},
		{"started exactly at midnight", midnight, midnight.Add(time.Hour), midnight},
		{"next day after a start today: the new midnight", restartedToday, midnight.Add(25 * time.Hour), midnight.Add(24 * time.Hour)},
		{"never started: the whole UTC day", time.Time{}, restartedToday, midnight},
		{"a non-UTC clock: still the UTC midnight", time.Time{}, restartedToday.In(time.FixedZone("UTC-3", -3*3600)), midnight},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var tr gw.ConnTracker
			if !c.started.IsZero() {
				tr.Start(c.started)
			}
			if got := tr.Stats(c.now).CountingSince; !got.Equal(c.want) {
				t.Errorf("counting_since = %v, want %v", got, c.want)
			}
		})
	}
}

// Drop returns the day's count, which the read-error log line carries (#966).
func TestConnTracker_DropReturnsTheDaysCount(t *testing.T) {
	var tr gw.ConnTracker
	day := time.Date(2026, 12, 2, 23, 59, 0, 0, time.UTC)
	if n := tr.Drop(day, "EOF"); n != 1 {
		t.Errorf("first drop = %d, want 1", n)
	}
	if n := tr.Drop(day.Add(10*time.Second), "EOF"); n != 2 {
		t.Errorf("second drop = %d, want 2", n)
	}
	if n := tr.Drop(day.Add(2*time.Minute), "EOF"); n != 1 {
		t.Errorf("first drop of the next UTC day = %d, want 1", n)
	}
}

// A real gateway counts from its creation, so a fresh process's 0 reads as
// "0 in minutes", not "0 all day".
func TestGateway_CountingSinceIsItsStart(t *testing.T) {
	before := time.Now()
	g := gw.New(testGatewayConfig())
	after := time.Now()
	since := g.ConnStats().CountingSince
	midnight := after.UTC().Truncate(24 * time.Hour)
	if since.Before(before) && !since.Equal(midnight) {
		t.Errorf("counting_since = %v, want the gateway's start (%v–%v)", since, before, after)
	}
	if since.After(after) {
		t.Errorf("counting_since = %v is after the gateway was created (%v)", since, after)
	}
}

// #966: most drops were the Mac asleep — the socket dies as the host goes to
// sleep (seconds before the watchdog's last reading) or is read dead just
// after it wakes. Those are counted apart; the rest is the network's.
func TestConnTracker_DropsNearAHostSuspensionAreCountedApart(t *testing.T) {
	var tr gw.ConnTracker
	from := time.Date(2026, 12, 13, 13, 41, 50, 0, time.UTC)
	to := from.Add(57 * time.Minute)

	tr.Drop(from.Add(-30*time.Minute), "EOF")             // the network's: long before
	tr.Drop(from.Add(-15*time.Second), "heartbeat close") // going to sleep
	tr.Timeout(from.Add(-10 * time.Second))
	if s := tr.Stats(from); s.DropsHostAsleepToday != 0 || s.TimeoutsHostAsleepToday != 0 {
		t.Fatalf("no suspension known yet: %+v", s)
	}

	if n := tr.HostSuspended(from, to, to.Add(time.Second)); n != 1 {
		t.Errorf("HostSuspended attributed %d earlier drops, want 1", n)
	}
	tr.Drop(to.Add(20*time.Second), "EOF")                 // read dead on waking
	tr.Drop(to.Add(10*time.Minute), "EOF")                 // the network's again
	tr.Timeout(to.Add(gw.HostSuspendMargin + time.Second)) // just past the margin

	s := tr.Stats(to.Add(11 * time.Minute))
	if s.DropsToday != 4 || s.DropsHostAsleepToday != 2 {
		t.Errorf("drops = %d, while asleep = %d; want 4 and 2", s.DropsToday, s.DropsHostAsleepToday)
	}
	if s.TimeoutsToday != 2 || s.TimeoutsHostAsleepToday != 1 {
		t.Errorf("timeouts = %d, while asleep = %d; want 2 and 1", s.TimeoutsToday, s.TimeoutsHostAsleepToday)
	}
	if s.HostSuspendsToday != 1 || s.LastHostSuspendAt == nil || !s.LastHostSuspendAt.Equal(to) {
		t.Errorf("suspensions = %d, last = %v; want 1 at %v", s.HostSuspendsToday, s.LastHostSuspendAt, to)
	}

	// A second, overlapping report never counts a drop twice.
	if n := tr.HostSuspended(from, to, to.Add(12*time.Minute)); n != 0 {
		t.Errorf("a drop already attributed was counted again: %d", n)
	}
	if s := tr.Stats(to.Add(12 * time.Minute)); s.DropsHostAsleepToday != 2 {
		t.Errorf("while asleep = %d after a repeated report, want 2", s.DropsHostAsleepToday)
	}
}

// The margin's edges: exactly at it counts, a second beyond does not.
func TestConnTracker_HostSuspendMarginEdges(t *testing.T) {
	from := time.Date(2026, 12, 13, 10, 0, 0, 0, time.UTC)
	to := from.Add(10 * time.Minute)
	cases := []struct {
		name string
		at   time.Time
		want int
	}{
		{"margin before the span", from.Add(-gw.HostSuspendMargin), 1},
		{"a second earlier", from.Add(-gw.HostSuspendMargin - time.Second), 0},
		{"inside the span", from.Add(time.Minute), 1},
		{"margin after the span", to.Add(gw.HostSuspendMargin), 1},
		{"a second later", to.Add(gw.HostSuspendMargin + time.Second), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var before, after gw.ConnTracker
			// Attributed whether the drop is counted before the report or after it.
			before.Drop(c.at, "EOF")
			before.HostSuspended(from, to, to)
			after.HostSuspended(from, to, to)
			after.Drop(c.at, "EOF")
			for name, tr := range map[string]*gw.ConnTracker{"drop first": &before, "report first": &after} {
				if got := tr.Stats(to.Add(time.Hour)).DropsHostAsleepToday; got != c.want {
					t.Errorf("%s: drops while asleep = %d, want %d", name, got, c.want)
				}
			}
		})
	}
}

// The new counts restart at the UTC midnight with the others.
func TestConnTracker_HostAsleepCountsResetAtUTCMidnight(t *testing.T) {
	var tr gw.ConnTracker
	from := time.Date(2026, 12, 13, 23, 30, 0, 0, time.UTC)
	tr.Drop(from.Add(time.Minute), "EOF")
	tr.HostSuspended(from, from.Add(5*time.Minute), from.Add(5*time.Minute))
	s := tr.Stats(from.Add(40 * time.Minute)) // 00:10 the next day
	if s.Day != "2026-12-14" || s.DropsHostAsleepToday != 0 || s.HostSuspendsToday != 0 || s.TimeoutsHostAsleepToday != 0 {
		t.Errorf("counts must restart on a new UTC day: %+v", s)
	}
	if s.LastHostSuspendAt == nil {
		t.Error("the last suspension stays visible across the day change")
	}
}

// A real gateway takes the watchdog's report and shows it in its stats.
func TestGateway_NoteHostSuspendedAttributesADrop(t *testing.T) {
	m := newMockDeribit(t)
	g := connectGateway(t, m, testGatewayConfig())
	m.dropConnections()
	eventually(t, 3*time.Second, "reconnect counted", func() bool { return g.ConnStats().ReconnectsToday == 1 })
	now := time.Now()
	g.NoteHostSuspended(now.Add(-2*time.Minute), now)
	s := g.ConnStats()
	if s.DropsToday != 1 || s.DropsHostAsleepToday != 1 || s.HostSuspendsToday != 1 {
		t.Errorf("want the drop counted as the host's: %+v", s)
	}
}

// #966: the bot's two connections reach two Deribit servers, so both dropping
// within seconds is the host's network. Those are counted apart, whichever
// connection reports first; a drop alone stays the endpoint's.
func TestConnTracker_DropsWithTheOtherConnectionAreShared(t *testing.T) {
	var tr gw.ConnTracker
	at := time.Date(2026, 12, 14, 12, 0, 1, 0, time.UTC)

	tr.Drop(at, "EOF")                                    // this one first…
	tr.PeerDrop(at.Add(4 * time.Second))                  // …the other 4 s later
	tr.PeerDrop(at.Add(time.Hour))                        // the other alone
	tr.Drop(at.Add(time.Hour+gw.SharedDropWindow), "EOF") // the other first, at the window's edge
	tr.Drop(at.Add(3*time.Hour), "EOF")                   // this one alone

	s := tr.Stats(at.Add(4 * time.Hour))
	if s.DropsToday != 3 || s.DropsSharedToday != 2 {
		t.Errorf("drops = %d, shared = %d; want 3 and 2", s.DropsToday, s.DropsSharedToday)
	}
	if s.DropsHostAsleepToday != 0 {
		t.Errorf("no suspension: drops while asleep = %d", s.DropsHostAsleepToday)
	}
}

func TestConnTracker_SharedDropWindowEdges(t *testing.T) {
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		peer time.Duration
		want int
	}{
		{"same second", 0, 1},
		{"window before", -gw.SharedDropWindow, 1},
		{"a second beyond, before", -gw.SharedDropWindow - time.Second, 0},
		{"window after", gw.SharedDropWindow, 1},
		{"a second beyond, after", gw.SharedDropWindow + time.Second, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			var tr gw.ConnTracker
			tr.Drop(at, "EOF")
			tr.PeerDrop(at.Add(c.peer))
			if got := tr.Stats(at.Add(time.Hour)).DropsSharedToday; got != c.want {
				t.Errorf("shared = %d, want %d", got, c.want)
			}
		})
	}
}

// A drop both shared and near a suspension is the host's sleep only: the
// three parts (asleep, shared, the endpoint's) add up to drops_today.
func TestConnTracker_SharedAndAsleepCountOnce(t *testing.T) {
	var tr gw.ConnTracker
	from := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	to := from.Add(time.Hour) // the Mac woke for the 09:00 local review
	tr.PeerDrop(to.Add(time.Second))
	tr.Drop(to.Add(2*time.Second), "EOF")
	tr.HostSuspended(from, to, to.Add(10*time.Second))
	s := tr.Stats(to.Add(time.Minute))
	if s.DropsToday != 1 || s.DropsHostAsleepToday != 1 || s.DropsSharedToday != 0 {
		t.Errorf("want the drop counted as the host's sleep only: %+v", s)
	}
}

func TestConnTracker_SharedResetsAtUTCMidnight(t *testing.T) {
	var tr gw.ConnTracker
	at := time.Date(2026, 12, 13, 23, 59, 50, 0, time.UTC)
	tr.PeerDrop(at)
	tr.Drop(at, "EOF")
	next := at.Add(20 * time.Second) // 00:00:10 the next day
	tr.Drop(next, "EOF")             // within the window of yesterday's peer drop
	if s := tr.Stats(next); s.Day != "2026-12-14" || s.DropsToday != 1 || s.DropsSharedToday != 0 {
		t.Errorf("yesterday's drops must not count today: %+v", s)
	}
}

// Two real gateways, paired: one drop each within seconds counts as shared on
// both; an unpaired gateway counts nothing shared.
func TestGateway_PairedConnectionsCountSharedDrops(t *testing.T) {
	m1, m2, m3 := newMockDeribit(t), newMockDeribit(t), newMockDeribit(t)
	a := connectGateway(t, m1, testGatewayConfig())
	b := connectGateway(t, m2, testGatewayConfig())
	alone := connectGateway(t, m3, testGatewayConfig())
	gw.PairConnections(a, b)
	gw.PairConnections(a, a) // a gateway is never its own peer
	gw.PairConnections(nil, alone)

	m1.dropConnections()
	m2.dropConnections()
	m3.dropConnections()
	eventually(t, 3*time.Second, "all reconnected", func() bool {
		return a.ConnStats().ReconnectsToday == 1 && b.ConnStats().ReconnectsToday == 1 && alone.ConnStats().ReconnectsToday == 1
	})
	for name, g := range map[string]*gw.Gateway{"a": a, "b": b} {
		if s := g.ConnStats(); s.DropsToday != 1 || s.DropsSharedToday != 1 {
			t.Errorf("%s: want its drop shared: %+v", name, s)
		}
	}
	if s := alone.ConnStats(); s.DropsToday != 1 || s.DropsSharedToday != 0 {
		t.Errorf("unpaired: want its drop its own: %+v", s)
	}
}

func TestConnTracker_ZeroValue(t *testing.T) {
	var tr gw.ConnTracker
	s := tr.Stats(time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC))
	if s.Day != "2026-10-15" || s.DropsToday != 0 || s.LastDropAt != nil || s.LastReconnectAt != nil || s.LastTimeoutAt != nil {
		t.Errorf("zero tracker: %+v", s)
	}
}
