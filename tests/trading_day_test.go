package tests

import (
	"testing"
	"time"

	"optionsbot/internal/marketdata"
	"optionsbot/internal/orders"
	"optionsbot/internal/strategy"
)

// The bot's day is Deribit's: 08:00 UTC (05:00 BRT) to 08:00 UTC, named by
// the date it starts (2026-12-31: the breakout judged Deribit's candles at
// 00:00 UTC, 8 h before they closed, and the chart drew one rally twice).

var brt = time.FixedZone("BRT", -3*3600)

func TestTradingDay_StartsAt0800UTC(t *testing.T) {
	day := func(s string) time.Time { d, _ := time.Parse(time.DateOnly, s); return d }
	for _, tc := range []struct {
		at   time.Time
		want string
	}{
		{time.Date(2026, 12, 31, 4, 59, 0, 0, brt), "2026-12-30"}, // 07:59 UTC: yesterday's candle still open
		{time.Date(2026, 12, 31, 5, 0, 0, 0, brt), "2026-12-31"},  // 08:00 UTC: options expire, a new day
		{time.Date(2026, 12, 31, 21, 0, 0, 0, brt), "2026-12-31"}, // 00:00 UTC Jan 1: still Dec 31
		{time.Date(2027, 1, 1, 4, 59, 59, 0, brt), "2026-12-31"},  // the last second of Dec 31's day
		{time.Date(2027, 1, 1, 5, 0, 0, 0, brt), "2027-01-01"},
	} {
		if got := marketdata.TradingDay(tc.at); !got.Equal(day(tc.want)) {
			t.Errorf("TradingDay(%s) = %s, want %s", tc.at.Format("2006-01-02 15:04 MST"), got.Format(time.DateOnly), tc.want)
		}
	}
	if got := marketdata.TradingDayStart(day("2026-12-31")); !got.Equal(time.Date(2026, 12, 31, 8, 0, 0, 0, time.UTC)) {
		t.Errorf("TradingDayStart = %s, want 08:00 UTC", got)
	}
}

// Deribit's DVOL candles start at 00:00 UTC: at 03:00 UTC the one dated
// today is still today's trading day (yesterday's date), never a day ahead.
func TestVolCandleDay_NeverAheadOfToday(t *testing.T) {
	now := time.Date(2026, 12, 31, 3, 0, 0, 0, time.UTC)
	dec30, dec31 := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	if got := marketdata.VolCandleDay(dec31, now); !got.Equal(dec30) {
		t.Errorf("the candle dated today at 03:00 UTC = %s, want the current trading day 2026-12-30", got.Format(time.DateOnly))
	}
	if got := marketdata.VolCandleDay(dec30, now.Add(6*time.Hour)); !got.Equal(dec30) {
		t.Errorf("a past candle keeps its date, got %s", got.Format(time.DateOnly))
	}
	tr := marketdata.NewDVOLTracker(30)
	tr.RecordDay(marketdata.VolCandleDay(dec31, now), 60)
	tr.Record(now.Add(time.Minute), 61) // a live reading of the same trading day
	if tr.Current() != 61 {
		t.Errorf("a live reading after the seed is kept, got DVOL %v", tr.Current())
	}
}

// deribitDays is Deribit's 1D candles as GetDailyCloses names them: the date
// each starts on (08:00 UTC), the last one still open.
func deribitDays(from time.Time, closes ...float64) []orders.DailyClose {
	out := make([]orders.DailyClose, len(closes))
	for i, c := range closes {
		out[i] = orders.DailyClose{Date: from.AddDate(0, 0, i), Open: c, High: c + 10, Low: c - 10, Close: c}
	}
	return out
}

// The 2026-12-30 night: at 21:30 BRT Deribit's "Dec 30" candle (05:00 BRT
// Dec 30 → 05:00 BRT Dec 31) is still open — the breakout must not judge it.
func TestClosedCandles_OpenCandleBefore0800IsNotAClose(t *testing.T) {
	rows := deribitDays(time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), 48466.5, 48589.5, 51233.5) // Dec 28, 29, 30
	days, live := strategy.ClosedCandles(rows, time.Date(2026, 12, 30, 21, 30, 0, 0, brt))
	if len(days) != 2 || days[1].Date.Format(time.DateOnly) != "2026-12-29" {
		t.Errorf("closed days = %+v, want Dec 28 and 29 only", days)
	}
	if live.Date.Format(time.DateOnly) != "2026-12-30" || live.Close != 51233.5 {
		t.Errorf("today's open candle = %+v, want Dec 30's", live)
	}
	days, live = strategy.ClosedCandles(rows, time.Date(2026, 12, 31, 5, 0, 0, 0, brt))
	if len(days) != 3 || !live.Date.IsZero() {
		t.Errorf("at 05:00 BRT Dec 30 has closed: days %d, live %+v", len(days), live)
	}
}

// A start before 08:00 UTC: Deribit's open candle is today's live candle,
// not a close of the SMA trend; at 08:00 UTC it is committed once.
func TestGammaMonitor_SeedKeepsTheOpenCandleLive(t *testing.T) {
	rows := deribitDays(time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC), make([]float64, 23)...)
	for i := range rows {
		rows[i].Close = 100 + float64(i)
		rows[i].Open, rows[i].High, rows[i].Low = rows[i].Close, rows[i].Close, rows[i].Close
	}
	start := time.Date(2026, 12, 30, 21, 30, 0, 0, brt) // the last row, Dec 30, is still open
	g := strategy.NewGammaMonitor(120, 5)
	g.SeedDailyCloses(start, rows)
	g.PushPriceAt(start, 130)
	history := rows[:len(rows)-1]
	want := strategy.SMALevelsOf(history, 130, 5)
	if got := g.SMALevels(); got.SMA9 != want.SMA9 || got.SMA21 != want.SMA21 {
		t.Errorf("SMA from the closed days only: got %v/%v, want %v/%v", got.SMA9, got.SMA21, want.SMA9, want.SMA21)
	}
	c := g.Candles()
	if last := c[len(c)-1]; last.Date != "2026-12-30" || last.Close != 130 {
		t.Errorf("live candle = %+v, want Dec 30 moving to 130", last)
	}
	g.PushPriceAt(time.Date(2026, 12, 31, 5, 1, 0, 0, brt), 131)
	c = g.Candles()
	if len(c) != len(rows)+1 || c[len(c)-2].Date != "2026-12-30" || c[len(c)-2].Close != 130 || c[len(c)-1].Date != "2026-12-31" {
		t.Errorf("at 05:01 BRT Dec 30 is committed once and Dec 31 opens: last two %+v (%d candles)", c[len(c)-2:], len(c))
	}
}
