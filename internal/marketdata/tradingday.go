package marketdata

import "time"

// The bot's day is Deribit's: it starts at 08:00 UTC (05:00 BRT), when
// options settle and Deribit's daily candles open (public/
// get_tradingview_chart_data's 1D ticks are at 08:00 UTC). Every daily rule
// reads this day — the SMA trend and the breakout hedge's candles, the DVOL
// and regime daily closes of the margin bands, the monitor's chart — so a
// day the rules call closed is a candle Deribit has closed (2026-12-31: the
// breakout judged Deribit's candles at 00:00 UTC, 8 h before they closed,
// and a re-read could undo a flip it had traded).

// TradingDayStartUTC is when the trading day starts: SettlementHourUTC.
const TradingDayStartUTC = SettlementHourUTC

// TradingDay is the trading day t falls in, named as Deribit names its daily
// candle: the date it starts on, at 00:00 UTC. TradingDay of 2026-12-31
// 07:59 UTC is 2026-12-30; of 08:00 UTC, 2026-12-31. A name (a value
// TradingDay returned) is not a time in its day: never pass one back in.
func TradingDay(t time.Time) time.Time {
	return t.UTC().Add(-TradingDayStartUTC).Truncate(24 * time.Hour)
}

// TradingDayStart is when the trading day named day starts (08:00 UTC that date).
func TradingDayStart(day time.Time) time.Time {
	return day.UTC().Truncate(24 * time.Hour).Add(TradingDayStartUTC)
}

// VolCandleDay is the trading day of a DVOL daily candle that started at
// start (Deribit's DVOL candles run 00:00 → 00:00 UTC, so a date's candle
// closes inside that date's trading day), seen at now: never a day after
// now's — before 08:00 UTC the candle Deribit dates today is still today's
// trading day's latest value, and a day ahead would make the tracker drop
// every live reading until 08:00.
func VolCandleDay(start, now time.Time) time.Time {
	day, today := start.UTC().Truncate(24*time.Hour), TradingDay(now)
	if day.After(today) {
		return today
	}
	return day
}
