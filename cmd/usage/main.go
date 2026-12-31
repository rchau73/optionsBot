// Command usage writes the weekly monitor usage and cohort report (#295)
// from the analytics events the monitor collects (data/monitor/events.jsonl,
// docs/product/analytics/event-plan.md): active users, cohort retention,
// activation (#620), retention by activation (#818), the engagement alerts (#1113), panels opened, the notification bell (#1005), first answers, help, the manual-close
// and rebalance funnels and trust signals — counts and shares only, never a user or session id.
// The north star (#801, PRD §7) joins those visits with the days each bot ran,
// from the clone's data/<bot>/data/regime_history.jsonl (its days only, no amount).
// Repeated pains (#1031): the survey pain codes chosen by 5 people or more
// over the last 4 weeks, which usage.sh notifies and may file.
// It reads those files only and writes data/monitor/reports/<week>.md|json.
//
//	go run ./cmd/usage -week 2026-W43
//	go run ./cmd/usage -events ~/dev/go/optionsBot-env/stable/data/monitor/events.jsonl -env stable
//	go run ./cmd/usage -week 2026-W43 -alert   # + the engagement-drop check (#341): DROPS {json}
//	go run ./cmd/usage -week 2026-W43 -flat-step-pts 3   # study the cohort flattening check (#607)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"optionsbot/internal/evidence"
	"optionsbot/internal/usage"
)

func main() {
	events := flag.String("events", "data/monitor/events.jsonl", "the monitor's analytics events file")
	week := flag.String("week", "", "ISO week, e.g. 2026-W43 (default: the last complete week)")
	out := flag.String("out", "data/monitor/reports", "folder for <week>.md and <week>.json")
	alert := flag.Bool("alert", false, "also compare the week with the weeks before it and print the drops as JSON on a DROPS line (#341)")
	rules := usage.DefaultRules()
	flag.Float64Var(&rules.CountPct, "alert-count-pct", rules.CountPct, "study: a count (active users, help used) drops when this % under the base weeks' mean")
	flag.Float64Var(&rules.FunnelPts, "alert-funnel-pts", rules.FunnelPts, "study: a funnel drops when its completion share is this many points under the base weeks'")
	flag.IntVar(&rules.MinBase, "alert-min-base", rules.MinBase, "study: the fewest users or funnel starts a rule judges")
	flat := usage.DefaultFlatRules()
	flag.IntVar(&flat.MinUsers, "flat-min-users", flat.MinUsers, "study: the fewest users a cohort needs before its curve is judged (#607)")
	flag.IntVar(&flat.Weeks, "flat-weeks", flat.Weeks, "study: how many of a cohort's last ended weeks are compared with the week before")
	flag.Float64Var(&flat.StepPts, "flat-step-pts", flat.StepPts, "study: a week within this many points of the one before is flat; a bigger fall is falling")
	baseWeeks := flag.Int("alert-base-weeks", usage.DropBaseWeeks, "study: how many weeks before the report's are its base")
	bots := flag.String("bots", "", "the clone's data folder holding each bot's data/"+usage.RunningFile+" for the north star (#801; default: two levels above -events)")
	env := flag.String("env", "", "the environment the -bots folder belongs to (stable|mvp; default: the one the window's visits name)")
	exits := flag.String("exits", "", "the monitor's anonymous exit-reason counter for \"Why people left\" (#947; default: "+usage.ExitCountsFile+" beside -events)")
	flag.Parse()

	if *exits == "" {
		*exits = filepath.Join(filepath.Dir(*events), usage.ExitCountsFile)
	}
	dataDir := *bots
	if dataDir == "" {
		dataDir = filepath.Dir(filepath.Dir(*events))
	}
	running, err := usage.LoadRunning(*env, dataDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "usage:", err)
		os.Exit(1)
	}
	r, err := run(*events, *week, *out, rules, flat, *baseWeeks, []usage.Running{running}, *exits)
	if err != nil {
		fmt.Fprintln(os.Stderr, "usage:", err)
		os.Exit(1)
	}
	if *alert {
		// The drop check never fails the report: an error is printed, exit 0.
		if err := printDrops(r.Drops); err != nil {
			fmt.Fprintln(os.Stderr, "usage: drop check:", err)
		}
	}
}

// printDrops prints the week's drop check (the one written in the report's
// JSON as `drops`, #445) as one `DROPS {json}` line, after a line per drop
// for a person. Counts and shares only.
func printDrops(a *usage.Alert) error {
	if a == nil {
		return fmt.Errorf("the report carries no drop check")
	}
	for _, d := range a.Drops {
		fmt.Println("drop:", d)
	}
	for _, m := range a.Missing {
		fmt.Println("no events in", m)
	}
	js, err := json.Marshal(a)
	if err != nil {
		return err
	}
	fmt.Printf("DROPS %s\n", js)
	return nil
}

func window(week string) (evidence.Window, error) {
	if week == "" {
		return evidence.LastWeek(time.Now()), nil
	}
	return evidence.ParseWeek(week)
}

func run(events, week, out string, rules usage.Rules, flat usage.FlatRules, baseWeeks int, running []usage.Running, exits string) (usage.Report, error) {
	w, err := window(week)
	if err != nil {
		return usage.Report{}, err
	}
	r, paths, err := usage.RunWithRunning(events, w.From, w.To, w.Label, out, rules, flat, baseWeeks, running, exits)
	if err != nil {
		return usage.Report{}, err
	}
	fmt.Printf("%s: %d events in the week, %d lines rejected\n", w.Label, r.EventsInWeek, r.Source.RejectedTotal)
	if ns := r.NorthStar; ns != nil {
		fmt.Printf("north star: %d monthly active account(s), %d with visits and no running strategy, %d running without visits (%d days to %s)\n",
			ns.Active, ns.VisitsNotRunning, ns.RunningNoVisits, usage.MonthDays, ns.To.Format(time.DateOnly))
	}
	if r.EventsInWeek == 0 {
		fmt.Println(r.NoEvents)
	}
	if g := r.Engagement; g != nil {
		fmt.Printf("Engagement alerts (#1113): %d alert(s), %d recovered\n", g.Alerts, g.Recovered)
		for _, l := range g.Lines() {
			fmt.Println("  " + l)
		}
	}
	if a := r.Activation; a != nil && len(a.Weeks) > 0 {
		fmt.Println(a.Weeks[len(a.Weeks)-1].Line())
	}
	if ar := r.ActivationRetention; ar != nil {
		fmt.Println(ar.Headline())
	}
	if b := r.Bell; b != nil {
		fmt.Println("Notification bell (opened, followed by kind):")
		for _, l := range b.Lines() {
			fmt.Println("  " + l)
		}
	}
	if e := r.ExitsLeft; e != nil {
		fmt.Println("Why people left (exit reasons counted at account deletion):")
		for _, l := range e.Lines() {
			fmt.Println("  " + l)
		}
	}
	if p := r.RepeatedPains; p != nil {
		fmt.Printf("Repeated pains (%d people or more over %d weeks, #1031):\n", p.Floor, usage.PainWeeks)
		for _, l := range p.Lines() {
			fmt.Println("  " + l)
		}
	}
	for _, p := range paths {
		fmt.Println("wrote", p)
	}
	return r, nil
}
