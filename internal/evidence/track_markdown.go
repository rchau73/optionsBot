package evidence

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"optionsbot/internal/perf"
)

// WriteTrackMarkdown writes the track record: the whole span first, then
// one row per week and the counts. Every figure names its source.
func WriteTrackMarkdown(w io.Writer, t TrackRecord) error {
	b := &strings.Builder{}
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	coin := strings.ToUpper(t.Bot) // the coin held in the benchmark
	u := AmountUnit(t.Bot, t.Unit) // the amounts' unit: the coin, USDC for SOL/XRP (#1004)

	p("# Track record — %s %s", t.Env, coin)
	if t.Known {
		p(", %s → %s UTC", t.From.Format(time.DateOnly), t.To.Format(time.DateOnly))
	}
	p("\n\n**%s.** Past figures, net of fees. Account: %s.\n\n", t.Disclaimer, t.Account)
	p("Span: %s (%s). Weekly rows: %s. Amounts in %s unless marked USD. ", t.History, t.Inception, t.Weekly, u)
	if t.Equity > 0 {
		p("Equity at the start: %.4f %s (%s).\n\n", t.Equity, u, t.EquitySource)
	} else {
		p("Equity at the start: **unknown** (%s) — every %% of equity is unknown.\n\n", t.EquitySource)
	}
	if !t.Known {
		p("No P&L history point: nothing to report.\n")
		_, err := io.WriteString(w, b.String())
		return err
	}

	p("## Missing days\n\n")
	if len(t.MissingDays) == 0 {
		p("Every UTC day of the span has a P&L history point.\n\n")
	} else {
		p("**%d UTC day(s) with no P&L history point** — %s. Nothing is interpolated: the figures span them from the points around.\n\n",
			len(t.MissingDays), strings.Join(t.MissingDays, ", "))
	}

	s := t.Perf
	known := s.EquityKnown
	p("## Whole span\n\nSource: `perf.Summarize` over %s, first point to last (%d points, %d of %d days).\n\n", t.History, s.Points, s.DaysCovered, s.Days)
	switch t.FuturesHedge {
	case FuturesCounted:
		o := *t.OptionsPerf
		p("Options + the futures hedge's perpetual, rebuilt from the journal (%s). Options alone: net %+.4f (%s of equity), max drawdown %.4f (%s).\n\n",
			FuturesPricing(t.Account), o.NetPnL, pctOrUnknown(o.ReturnPct, known), o.MaxDrawdown, pctOrUnknown(o.MaxDrawdownPct, known))
	case FuturesNotRebuilt:
		p("**Options only: the futures hedge was not rebuilt** (%s); its result is unknown, not 0.\n\n", t.FuturesNote)
	}
	p("- net **%+.4f** ($%+.0f at the last spot) · %s of equity\n", s.NetPnL, s.NetPnLUSD, pctOrUnknown(s.ReturnPct, known))
	if s.HoldKnown {
		p("- holding the coin: %s %.0f → %.0f, **%+.2f %%** in USD · the strategy in USD %s · excess over holding %s\n",
			coin, s.SpotStart, s.SpotEnd, s.HoldReturnUSDPct, pctOrUnknown(s.ReturnUSDPct, known), ppOrUnknown(s.ExcessReturnPct, known))
	} else {
		p("- holding the coin: no point with a spot\n")
	}
	p("- max drawdown %.4f (%s)", s.MaxDrawdown, pctOrUnknown(s.MaxDrawdownPct, known))
	if s.WorstWeekKnown {
		p(" · worst 7 days %+.4f (%s), %s → %s\n", s.WorstWeek, pctOrUnknown(s.WorstWeekPct, known),
			s.WorstWeekStart.UTC().Format("Jan 02 15:04"), s.WorstWeekEnd.UTC().Format("Jan 02 15:04"))
	} else {
		p(" · worst 7 days: the history does not span 7 days\n")
	}
	writeROMLine(p, "return on margin", t.ROM)
	if t.Util.MeanPct != nil {
		p("- margin utilisation (`history.Utilisation`): mean IM ÷ limit while entries were allowed **%.1f %%**\n", *t.Util.MeanPct)
	} else {
		p("- margin utilisation (`history.Utilisation`): no allowed time measured\n")
	}
	p("\n")

	p("## Weeks\n\nOne row per ISO week of the span, read from its weekly report; %% of the margin balance at that week's start. ")
	p("\"%s\": no weekly report for the week (not recomputed). \"%s\": the report predates the field. \"unknown\": the report has no value (e.g. equity unknown).\n\n", NotReported, NotMeasured)
	p("| Week | Net %s | Net %% | Net USD %% | Hold %% | Excess pp | Max DD %% | RoM live %% | RoM replay %% | Gap %s | Gap %% | Utilisation %% | Stops %% of buy-backs | Stops, delta exits, sheds | Reconciliation gap %% | Days missing | Settings | Hedge only |\n", u, u)
	p("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range t.Weeks {
		if !r.Reported {
			p("| %s | %s | | | | | | | | | | | | | | | %s | |\n", r.Week, NotReported, settingsCell(r))
			continue
		}
		p("| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %d | %s | %s | %s | %s |\n", r.Week,
			coinCell(r.Net), cell(r, r.NetPct, ""), cell(r, r.NetUSDPct, "hold"), cell(r, r.HoldPct, "hold"), cell(r, r.ExcessPP, "hold"),
			cell(r, r.MaxDDPct, ""), cell(r, r.ROMLivePct, "rom_live"), cell(r, r.ROMReplPct, "rom_replay"),
			coinCellOr(r, r.Gap, "gap"), cell(r, r.GapPct, "gap"), unsignedCell(r, r.UtilPct, "utilisation"), unsignedCell(r, r.StopShare, "stop_share"), r.TailEvents, reconCell(r), daysCell(r.MissingDays), settingsCell(r), hedgeOnlyCell(r))
	}
	p("\n")
	writeReconNote(p)
	writeSettingsNote(p, t.Settings, t.Counts, len(t.Weeks))
	writeHedgeWeeksNote(p, t.Counts)
	writeHedgeOnlyNote(p, t.Counts)
	writeCounts(p, t.Counts, "net in "+amountWord(t.Bot, t.Unit))
	writeUnreadable(p, t.Unreadable)

	_, err := io.WriteString(w, b.String())
	return err
}

// WriteTrendMarkdown writes the trend: percentages only.
func WriteTrendMarkdown(w io.Writer, tr Trend) error {
	b := &strings.Builder{}
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("# Evidence trend — %s %s\n\n", tr.Env, strings.ToUpper(tr.Bot))
	p("**%s.** Past figures, net of fees. Percentages only, of the margin balance at each week's start. Source: %s.\n\n", tr.Disclaimer, tr.Weekly)
	if len(tr.Weeks) == 0 {
		p("No weekly report found.\n")
		_, err := io.WriteString(w, b.String())
		return err
	}
	var missing []string
	for _, r := range tr.Weeks {
		if !r.Reported {
			missing = append(missing, r.Week)
		}
	}
	if len(missing) > 0 {
		p("**Weeks with no report:** %s (listed, never filled in).\n\n", strings.Join(missing, ", "))
	}
	p("\"%s\": the report predates the field. \"unknown\": the report has no value (e.g. equity unknown).\n\n", NotMeasured)
	p("| Week | Net %% | Net USD %% | RoM live %% | RoM replay %% | Gap (replay − live) %% | Hold %% | Excess pp | Max DD %% | Utilisation %% | Stops %% of buy-backs | Stops, delta exits, sheds | Reconciliation gap %% | Days missing | Settings | Hedge only |\n")
	p("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range tr.Weeks {
		if !r.Reported {
			p("| %s | %s | | | | | | | | | | | | | %s | |\n", r.Week, NotReported, settingsCell(r))
			continue
		}
		p("| %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %d | %s | %s | %s | %s |\n", r.Week,
			cell(r, r.NetPct, ""), cell(r, r.NetUSDPct, "hold"), cell(r, r.ROMLivePct, "rom_live"), cell(r, r.ROMReplPct, "rom_replay"),
			cell(r, r.GapPct, "gap"), cell(r, r.HoldPct, "hold"), cell(r, r.ExcessPP, "hold"), cell(r, r.MaxDDPct, ""),
			unsignedCell(r, r.UtilPct, "utilisation"), unsignedCell(r, r.StopShare, "stop_share"), r.TailEvents, reconCell(r), daysCell(r.MissingDays), settingsCell(r), hedgeOnlyCell(r))
	}
	p("\n")
	writeReconNote(p)
	writeSettingsNote(p, tr.Settings, tr.Counts, len(tr.Weeks))
	writeHedgeWeeksNote(p, tr.Counts)
	writeHedgeOnlyNote(p, tr.Counts)
	writeCounts(p, tr.Counts, "net %")
	writeUnreadable(p, tr.Unreadable)
	_, err := io.WriteString(w, b.String())
	return err
}

func writeROMLine(p func(string, ...any), name string, m perf.MarginReturn) {
	if !m.Known {
		p("- %s: not known — %s\n", name, m.Reason)
		return
	}
	p("- %s (%s): **%+.2f %%** of a mean IM used of %.4f (%.1f %% of equity) · %+.2f %% per 30 days over %.1f h\n",
		name, perf.MarginApprox, m.ReturnPct, m.MeanIM, m.MeanIMPct, m.Return30dPct, m.SpanHours)
}

// reconCell is the week's reconciliation gap % with its transfers (#1096).
func reconCell(r WeekRow) string {
	c := cell(r, r.ReconGapPct, "recon")
	if r.ReconGapPct != nil && r.ReconTransfers != "" {
		c += " · " + r.ReconTransfers
	}
	return c
}

// writeReconNote stands under a weeks table (#1096).
func writeReconNote(p func(string, ...any)) {
	p("Reconciliation gap: the account's balance change − the journal's booked P&L − the deposits and withdrawals netted, %% of the week's starting balance, as its report wrote it. "+
		"\"%s\": the report predates netting transfers (never recomputed). \"%s\": the transfer file was not read, so the gap may hold money moved in or out.\n\n", NotMeasured, TransfersNotKnown)
}

// writeSettingsNote stands under a weeks table (#1026): the settings
// column's source, the weeks it changed and that a change splits the record.
func writeSettingsNote(p func(string, ...any), source string, c Counts, weeks int) {
	if source == "" {
		source = "not read"
	}
	changed := "none"
	if len(c.SettingsChangedWeeks) > 0 {
		changed = strings.Join(c.SettingsChangedWeeks, ", ")
	}
	p("Settings: from %s — a first record or a restart with the same settings is no change; \"%s\": no config_loaded line at or before the week. "+
		"Status known for %d of %d weeks; changed in: %s. **%s**\n\n", source, SettingsNotRecorded, c.SettingsKnown, weeks, changed, SettingsCaveat)
}

// writeHedgeWeeksNote stands under a weeks table (#1045): the weekly figures
// count the futures hedge's perpetual, except in the weeks it names.
func writeHedgeWeeksNote(p func(string, ...any), c Counts) {
	list := func(ws []string) string {
		if len(ws) == 0 {
			return "none"
		}
		return strings.Join(ws, ", ")
	}
	p("Futures hedge: each week's figures are options + the hedge's perpetual when its report counted it. "+
		"Reports produced before the hedge was counted (options only): %s. Hedge not rebuilt (options only, the hedge unknown): %s.\n\n",
		list(c.HedgeBefore), list(c.HedgeNotRebuilt))
}

// writeHedgeOnlyNote stands under a weeks table (#1061): the weeks a bot
// ran hedge only are no strangle-engine weeks.
func writeHedgeOnlyNote(p func(string, ...any), c Counts) {
	weeks := "none"
	if len(c.HedgeOnlyWeeks) > 0 {
		weeks = strings.Join(c.HedgeOnlyWeeks, ", ")
	}
	p("Hedge only: each week's status as its report wrote it (the journal's hedge_mode_changed lines; \"%s\": the report predates it). "+
		"Weeks with hedge-only time sold no options for that time: their figures are the futures hedge's, not the strangle engine's, and the scoreboard does not count them: %s.\n\n",
		NotMeasured, weeks)
}

func writeCounts(p func(string, ...any), c Counts, lostBy string) {
	p("## Counts\n\nFacts over the reported weeks, no forecast.\n\n")
	p("- weeks reported %d · not reported %d · %s in them %d\n", c.Reported, c.NotReported, TailEventsName, c.TailEvents)
	p("- weeks beating holding the coin: %d of %d with the excess known\n", c.BeatHold, c.HoldKnown)
	p("- weeks lost (%s < 0): %d · longest losing streak %d (a week not reported, or without a net, ends a streak)\n", lostBy, c.Lost, c.LongestLosing)
	if c.WorstWeek != "" {
		p("- worst week: %s", c.WorstWeek)
		if c.WorstWeekPct != nil {
			p(" (%+.2f %%)", *c.WorstWeekPct)
		}
		p("\n")
	}
	p("\n")
}

func writeUnreadable(p func(string, ...any), files []string) {
	if len(files) > 0 {
		p("Weekly files not read (their weeks show as not reported): %s\n", strings.Join(files, ", "))
	}
}

// cell is a signed % of a reported row: the value, NotMeasured when the
// report lacks field, else "unknown".
func cell(r WeekRow, v *float64, field string) string {
	if v != nil {
		return fmt.Sprintf("%+.2f", *v)
	}
	if field != "" && slices.Contains(r.NotMeasured, field) {
		return NotMeasured
	}
	return "unknown"
}

func unsignedCell(r WeekRow, v *float64, field string) string {
	if v != nil {
		return fmt.Sprintf("%.1f", *v)
	}
	return cell(r, nil, field)
}

func coinCell(v *float64) string {
	if v == nil {
		return "no point"
	}
	return fmt.Sprintf("%+.4f", *v)
}

func coinCellOr(r WeekRow, v *float64, field string) string {
	if v != nil {
		return fmt.Sprintf("%+.4f", *v)
	}
	return cell(r, nil, field)
}

func daysCell(days []string) string {
	if len(days) == 0 {
		return "0"
	}
	return fmt.Sprintf("%d (%s)", len(days), strings.Join(days, ", "))
}

func pctOrUnknown(v float64, known bool) string {
	if !known {
		return "unknown %"
	}
	return fmt.Sprintf("%+.2f %%", v)
}

func ppOrUnknown(v float64, known bool) string {
	if !known {
		return "unknown"
	}
	return fmt.Sprintf("%+.2f pp", v)
}
