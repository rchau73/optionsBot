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

func TestConnTracker_ZeroValue(t *testing.T) {
	var tr gw.ConnTracker
	s := tr.Stats(time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC))
	if s.Day != "2026-10-15" || s.DropsToday != 0 || s.LastDropAt != nil || s.LastReconnectAt != nil || s.LastTimeoutAt != nil {
		t.Errorf("zero tracker: %+v", s)
	}
}
