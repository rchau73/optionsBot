package evidence

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// WriteDirectionMarkdown writes the scorecard as Markdown: the live rows and
// the replay rows in two tables, each row naming its files. Facts only.
func WriteDirectionMarkdown(w io.Writer, r DirectionReport) error {
	b := &strings.Builder{}
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	u := strings.ToUpper(r.Bot)
	last := r.To.Add(-time.Nanosecond)

	p("# Direction trial scorecard — %s, %s (%s → %s UTC)\n\n", u, r.Week, r.From.Format(time.DateOnly), last.Format(time.DateOnly))
	p("The GEX direction sources side by side: `bias` and `sma`. Units: %s. Facts only; a person decides the trial.\n\n", r.Units)
	if DirectionTrialEnded(r.Week) {
		p("**%s** — this week is after the trial's last week (%s), built by hand: no counter or ticket reads it.\n\n", DirectionTrialDecision, DirectionTrialLastWeek)
	}
	p("Each live row is named by the `gex_direction` its journal's `config_loaded` lines say the bot ran that week (\"%s\" without one).\n\n", SettingsNotRecorded)

	if r.Verdict != nil {
		writeDirectionVerdict(p, *r.Verdict)
	}

	p("## Missing inputs\n\n")
	missing := func(name string, days []string) {
		if len(days) == 0 {
			p("- %s: every day present\n", name)
		} else {
			p("- %s: **%d day(s) missing** — %s (not filled in: the replay uses the other days)\n", name, len(days), strings.Join(days, ", "))
		}
	}
	missing("recorded books", r.Missing.BookDays)
	missing("minute GEX records", r.Missing.GEXDays)
	p("\n")

	p("## Live — %s\n\n", LiveRowLabel)
	p("| Source | Env | GEX sheds | Shed repairs | Stop-losses | Shed calls h | Shed puts h | History covers h | Realised net %% | Marked net %% | Replay net %% | Live − replay pp |\n")
	p("|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, l := range r.Live {
		p("| %s | %s | %d | %d | %d | %.1f | %.1f | %.1f | %s | %s | %s | %s |\n", l.Source, l.Env, l.Sheds, l.Repairs, l.Stops,
			l.Shed.Calls, l.Shed.Puts, l.Shed.Covered, pctCell(l.RealisedPct), pctCell(l.MarkedPct), pctCell(l.ReplayPct), pctCell(l.GapPP))
	}
	p("\n")
	for _, l := range r.Live {
		p("- **%s (%s)** — sources: %s; equity: %s", l.Source, l.Env, strings.Join(l.Files, ", "), l.EquitySource)
		if !l.EquityKnown {
			p(" (**unknown**: no percentage)")
		}
		p("\n")
		if len(l.BySlotPct) > 0 {
			keys := make([]string, 0, len(l.BySlotPct))
			for k := range l.BySlotPct {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			p("  - realised net by slot:")
			for _, k := range keys {
				p(" %s %+.2f %%;", k, l.BySlotPct[k])
			}
			p("\n")
		}
		if l.Shadow.Source != "" {
			p("  - shadow: %s would have shed calls %.1f h, puts %.1f h (live action, unconfirmed)\n", l.Shadow.Source, l.Shadow.Calls, l.Shadow.Puts)
		}
		if l.GapSource != "" {
			p("  - marked net: %s\n", l.GapSource)
		}
	}
	p("\n")

	p("## Replay — %s\n\n", ReplayRowLabel)
	p("| Source | Ran | Start legs | Books read | Decisions (minute GEX) | Sheds | Repairs | Stops | Net %% | Max drawdown %% | IM max %% |\n")
	p("|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, rp := range r.Replay {
		if !rp.Ran {
			p("| %s | not run: %s | | | | | | | | | |\n", rp.Source, strings.ReplaceAll(rp.Note, "|", "/"))
			continue
		}
		p("| %s | %s → %s | %d | %d | %d (%d) | %d | %d | %d | %s | %s | %.1f |\n", rp.Source,
			rp.Start.Format("Jan 02 15:04"), rp.End.Format("Jan 02 15:04"), rp.StartLegs, rp.BooksRead,
			rp.Decisions, rp.GEXMinutes, rp.Sheds, rp.Repairs, rp.Stops, pctCell(rp.NetPct), pctCell(rp.MaxDDPct), rp.MaxIMPct)
	}
	p("\n")
	for _, rp := range r.Replay {
		p("- **%s** — sources: %s\n", rp.Source, strings.Join(rp.Files, ", "))
	}
	p("- both replays start from the same book and read the same recorded books; only `gex_direction` differs. Not modelled: %s\n", strings.Join(Unmodelled, "; "))

	_, err := io.WriteString(w, b.String())
	return err
}

// writeDirectionVerdict writes the verdict block: the status, the figures it
// used (running only while weeks are missing), every week and the
// thresholds as assumptions. It only proposes.
func writeDirectionVerdict(p func(string, ...any), v DirectionVerdict) {
	p("## Verdict\n\n")
	p("**%s** — %s.\n\n", v.Status, v.Why)
	running := ""
	if v.Status == DirectionVerdictMoreWeeks {
		running = " (running figures, not a conclusion)"
	}
	p("- weeks counted: %d of %d%s\n", v.Counted, v.Needed, running)
	p("- d (bias − sma, replay net, mean of the counted weeks): %s pp · noise (mean |live − replay|): %s pp\n", pctCell(v.DPP), plainCell(v.NoisePP))
	p("- tail: worst week bias %s %% / sma %s %% · max drawdown bias %s %% / sma %s %%\n",
		pctCell(v.BiasWorstWeekPct), pctCell(v.SMAWorstWeekPct), plainCell(v.BiasMaxDDPct), plainCell(v.SMAMaxDDPct))
	if v.SpanTooShort {
		p("- **span too short: extend by %d weeks** — the sign of bias − sma changed on %d of %d week-to-week steps, no trend\n", DirectionExtendWeeks, v.SignChanges, v.SignSteps)
	} else {
		p("- span: the sign of bias − sma changed on %d of %d week-to-week steps\n", v.SignChanges, v.SignSteps)
	}
	if len(v.KillWeeks) > 0 {
		p("- kill rule: **hit** in %s (%s)\n", strings.Join(v.KillWeeks, ", "), DirectionHalfReplay)
	}
	switch lh := v.LiveDrawdown; lh.Status {
	case DirectionLiveFired:
		p("- kill rule, %s: **hit** in %s — stable BTC's live max drawdown over %g× mvp BTC's (%s)\n", DirectionHalfLive, v.liveFiredText(), DirectionLiveDDRatio, lh.Sample.Text())
	case DirectionLiveNotFired:
		p("- kill rule, %s: not hit — stable BTC's live max drawdown at most %g× mvp BTC's in every week checked (%s)\n", DirectionHalfLive, DirectionLiveDDRatio, lh.Sample.Text())
	default:
		p("- kill rule, %s: not checked — no week had both bots' live max drawdown\n", DirectionHalfLive)
	}
	if v.NotChecked != "" {
		p("- not checked here: %s\n", v.NotChecked)
	}
	p("\n")

	p("| Week | Counted | bias net %% | sma net %% | bias − sma pp | bias max DD %% | sma max DD %% | live − replay, size pp | live max DD stable / mvp %% | Why |\n")
	p("|---|---|---|---|---|---|---|---|---|---|\n")
	for _, w := range v.Weeks {
		gaps := make([]string, 0, len(w.GapsPP))
		for _, g := range w.GapsPP {
			gaps = append(gaps, fmt.Sprintf("%.2f", g))
		}
		counted := "no"
		if w.Counted {
			counted = "yes"
		}
		p("| %s | %s | %s | %s | %s | %s | %s | %s | %s / %s · %s | %s |\n", w.Week, counted, pctCell(w.BiasNetPct), pctCell(w.SMANetPct), pctCell(w.DPP),
			plainCell(w.BiasDDPct), plainCell(w.SMADDPct), strings.Join(gaps, ", "),
			pctCell(w.StableLiveDDPct), pctCell(w.MVPLiveDDPct), w.LiveHalf, w.Why)
	}
	p("\nAssumptions (%s): %s. The verdict only proposes: it files nothing and changes no config; a person decides.\n\n",
		v.Rule, strings.Join(v.Assumptions, "; "))
}

func plainCell(v *float64) string {
	if v == nil {
		return "n/a"
	}
	return fmt.Sprintf("%.2f", *v)
}

func pctCell(v *float64) string {
	if v == nil {
		return "n/a"
	}
	return fmt.Sprintf("%+.2f", *v)
}
