package resend

import (
	"fmt"
	"strings"
)

// Markdown renders the report: one row per ISO week, then every looped
// chain. Sizes and prices are the journal's (contracts, option price in its
// unit); no account figure appears.
func (r Report) Markdown(name string) string {
	var b strings.Builder
	title := "Re-sent sells"
	if name != "" {
		title += " — " + name
	}
	fmt.Fprintf(&b, "# %s\n\n", title)
	fmt.Fprintf(&b, "Window %s → %s (UTC). A sell is looped when re-sent %d times or more after a fill timeout; "+
		"a re-send counts within %.0f min of the timeout (%.0f min for a rebalance top-up, whose retry backs off).\n\n",
		r.From.UTC().Format("2006-01-02 15:04"), r.To.UTC().Format("2006-01-02 15:04"), r.MinResends, r.GapMinutes, r.TopUpGapMinutes)
	fmt.Fprintf(&b, "Looped: %d of %d sells.\n\n", r.Looped, r.Chains)

	b.WriteString("| Week | Sells | Looped | Looped % | Filled | Median min to fill | Max min to fill | Most re-sends |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|\n")
	for _, w := range r.Weeks {
		med, max := "–", "–"
		if w.Filled > 0 {
			med, max = fmt.Sprintf("%.0f", w.MedianToFill), fmt.Sprintf("%.0f", w.MaxToFill)
		}
		pct := "–"
		if w.Chains > 0 {
			pct = fmt.Sprintf("%.1f", w.LoopedPct)
		}
		fmt.Fprintf(&b, "| %s | %d | %d | %s | %d | %s | %s | %d |\n",
			w.Week, w.Chains, w.Looped, pct, w.Filled, med, max, w.MaxResends)
	}

	b.WriteString("\n## Looped sells\n\n")
	if len(r.Loops) == 0 {
		b.WriteString("None.\n")
		return b.String()
	}
	b.WriteString("| Start (UTC) | Slot | Trigger | Instrument | Qty | Re-sends | Outcome | Min to fill | First → last price | Fill price |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|\n")
	for _, c := range r.Loops {
		slot := "–"
		if c.Slot != nil {
			slot = fmt.Sprintf("%dd/%g", c.Slot.DTE, c.Slot.Delta)
		}
		outcome, toFill, fill := c.Outcome, "–", "–"
		if c.CancelReason != "" {
			outcome += " (" + c.CancelReason + ")"
		}
		if c.Outcome == OutcomeFilled {
			toFill = fmt.Sprintf("%.0f", c.MinutesToFill)
			if c.FillPrice > 0 {
				fill = fmt.Sprintf("%g", c.FillPrice)
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %g | %d | %s | %s | %g → %g | %s |\n",
			c.Start.UTC().Format("2006-01-02 15:04"), slot, c.Trigger, strings.Join(c.Instruments, ", "),
			c.Qty, c.Resends, outcome, toFill, c.FirstPrice, c.LastPrice, fill)
	}
	return b.String()
}
