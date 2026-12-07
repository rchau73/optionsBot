// Command resends counts, for one bot, the sells (entries, repairs, top-ups)
// re-sent again and again after their fill timeout (#1002): per ISO week, the
// sells re-sent -min times or more, whether they filled and their time to
// fill. Research tool: it reads orders.log only and changes nothing.
//
//	go run ./cmd/resends -journal data/eth/orders.log -days 7
//	go run ./cmd/resends -journal data/eth/orders.log -from 2026-11-30 -to 2026-12-07 -json
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"optionsbot/internal/resend"
)

func main() {
	journal := flag.String("journal", "", "the bot's journal (orders.log)")
	name := flag.String("name", "", "bot name in the title (default: the journal's directory)")
	fromStr := flag.String("from", "", "window start, YYYY-MM-DD or RFC 3339 (default: -days before -to)")
	toStr := flag.String("to", "", "window end, YYYY-MM-DD or RFC 3339 (default: now)")
	days := flag.Int("days", 7, "window length when -from is not set")
	minResends := flag.Int("min", resend.DefaultMinResends, "a sell counts as looped when re-sent this many times or more")
	gap := flag.Duration("gap", resend.DefaultGap, "a new entry or repair sell of the same leg within this time of a timeout is its re-send (a rebalance top-up: at least resend.TopUpGap)")
	asJSON := flag.Bool("json", false, "print the report as JSON instead of Markdown")
	flag.Parse()

	if err := run(os.Stdout, *journal, *name, *fromStr, *toStr, *days, *minResends, *gap, *asJSON); err != nil {
		fmt.Fprintln(os.Stderr, "resends:", err)
		os.Exit(1)
	}
}

func run(w io.Writer, journal, name, fromStr, toStr string, days, minResends int, gap time.Duration, asJSON bool) error {
	if journal == "" {
		return fmt.Errorf("-journal is required")
	}
	if minResends < 1 {
		return fmt.Errorf("-min must be at least 1")
	}
	if gap <= 0 {
		return fmt.Errorf("-gap must be positive")
	}
	to := time.Now().UTC()
	if toStr != "" {
		t, err := parseTime(toStr)
		if err != nil {
			return fmt.Errorf("-to: %w", err)
		}
		to = t
	}
	from := to.AddDate(0, 0, -days)
	if fromStr != "" {
		t, err := parseTime(fromStr)
		if err != nil {
			return fmt.Errorf("-from: %w", err)
		}
		from = t
	}
	if !to.After(from) {
		return fmt.Errorf("window %s → %s is empty", from, to)
	}

	lines, bad, end, err := resend.ReadJournalFile(journal)
	if err != nil {
		return err
	}
	if bad > 0 {
		fmt.Fprintf(os.Stderr, "resends: skipped %d unreadable journal lines\n", bad)
	}
	r := resend.Build(resend.Chains(lines, gap, end), from, to, minResends, gap)
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(r)
	}
	if name == "" {
		name = filepath.Base(filepath.Dir(journal))
	}
	_, err = io.WriteString(w, r.Markdown(name))
	return err
}

func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	return time.Parse(time.DateOnly, s)
}
