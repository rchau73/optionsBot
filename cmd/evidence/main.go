// Command evidence writes the weekly evidence report of each bot of an
// environment (#176): live P&L net of fees from the journal and the P&L
// history, the bot's rules replayed on the recorded mainnet books of the
// same week, the replay − live gap, the standard stress shocks of the book
// (cmd/stress) and the hold-the-coin benchmark, each with its source. It
// reads the environment's files only (no Deribit call, no order) and writes
// data/evidence/<week>/<bot>.md and .json under the environment clone —
// amounts stay in data/ (gitignored). See README "Evidence report".
//
//	go run ./cmd/evidence -env stable -week 2026-W42
//	go run ./cmd/evidence -env mvp -from 2026-10-12 -to 2026-10-18 -books-root ~/dev/go/optionsBot-env/stable
//
// -compare-direction writes the direction trial scorecard instead (#245):
// stable's BTC and mvp's live (each row named by the gex_direction its
// journal's config_loaded lines say it ran that week, #1026), and stable's
// books replayed with each source, as percentages only →
// <stable>/data/evidence/direction/. The trial was decided on 2026-11-29
// (#574, last week 2026-W48): the weekly job no longer runs it; by hand it
// still does.
//
//	go run ./cmd/evidence -compare-direction -week 2026-W43
//
// -compare-hedge-only writes the hedge-only A/B side by side instead (#1061):
// per coin, mvp's hedge only against stable's strangles + hedge, copied from
// both clones' weekly reports (nothing recomputed), percentages only, with the
// running total since 2026-W50 and each week left out named with its reason →
// <stable>/data/evidence/hedge-only/<week>.md|json (docs/hedge-only-trial.md).
//
//	go run ./cmd/evidence -compare-hedge-only -week 2026-W51
//
// -track-record (#279) and -trend (#323) join the weekly reports already
// written: the whole P&L history with one row per ISO week, and the weeks'
// percentages side by side → <root>/data/evidence/track-record/ and trend/.
//
//	go run ./cmd/evidence -env stable -track-record -trend
//
// -pack (#700) joins those files and the latest weekly report into one
// document, internal until counsel approves, every figure as read, with its
// source, window and caveat → <root>/data/evidence/pack/<bot>.md and .json.
// With -track-record -trend they are written first.
//
//	go run ./cmd/evidence -env stable -track-record -trend -pack
package main

import (
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"optionsbot/internal/evidence"
)

func main() {
	env := flag.String("env", "", "environment: stable | mvp")
	root := flag.String("root", "", "the environment's clone (default ~/dev/go/optionsBot-env/<env>)")
	booksRoot := flag.String("books-root", "", "clone whose data/<bot>/data/market books the replay reads (default -root; mvp records none: pass stable's)")
	bots := flag.String("bot", "btc,eth", "bots, comma-separated")
	week := flag.String("week", "", "ISO week, e.g. 2026-W42 (default: the last complete week)")
	from := flag.String("from", "", "first day, YYYY-MM-DD (with -to, instead of -week)")
	to := flag.String("to", "", "last day, YYYY-MM-DD (included)")
	equity := flag.Float64("equity", 0, "starting margin balance in the coin (one -bot only; default account.json of data/stress/<bot>)")
	stressCmd := flag.String("stress-cmd", "go run ./cmd/stress", "command that runs cmd/stress, from the repository (none = skip the stress section)")
	compare := flag.Bool("compare-direction", false, "the direction trial scorecard (#245): stable's bot (bias) vs mvp's (sma), live and replayed both ways on stable's books → <stable>/data/evidence/direction/<week>.md|.json")
	compareHedgeOnly := flag.Bool("compare-hedge-only", false, "the hedge-only A/B (#1061): mvp hedge only vs stable strangles + hedge, per coin, from both clones' weekly reports, % only → <stable>/data/evidence/hedge-only/<week>.md|.json")
	stableRoot := flag.String("stable-root", "", "with -compare-direction or -compare-hedge-only: the stable clone (default ~/dev/go/optionsBot-env/stable)")
	mvpRoot := flag.String("mvp-root", "", "with -compare-direction or -compare-hedge-only: the mvp clone (default ~/dev/go/optionsBot-env/mvp)")
	track := flag.Bool("track-record", false, "the track record (#279): the whole P&L history and one row per ISO week from the weekly reports → <root>/data/evidence/track-record/<bot>.md|.json")
	trend := flag.Bool("trend", false, "the evidence trend (#323): the weekly reports week by week, percentages only → <root>/data/evidence/trend/<bot>.md|.json")
	pack := flag.Bool("pack", false, "the evidence pack (#700): the track record, the trend and the latest weekly report's scoreboard, replay vs live and hedge trial as read → <root>/data/evidence/pack/<bot>.md|.json")
	flag.Parse()

	if *track || *trend {
		if err := runTrack(*env, *root, *bots, *track, *trend); err != nil {
			fmt.Fprintln(os.Stderr, "evidence:", err)
			os.Exit(1)
		}
	}
	if *pack {
		if err := runPack(*env, *root, *bots); err != nil {
			fmt.Fprintln(os.Stderr, "evidence:", err)
			os.Exit(1)
		}
	}
	if *track || *trend || *pack {
		return
	}
	if *compareHedgeOnly {
		if err := runCompareHedgeOnly(*stableRoot, *mvpRoot, *bots, *week); err != nil {
			fmt.Fprintln(os.Stderr, "evidence:", err)
			os.Exit(1)
		}
		return
	}
	if *compare {
		if err := runCompare(*stableRoot, *mvpRoot, *bots, *week, *from, *to); err != nil {
			fmt.Fprintln(os.Stderr, "evidence:", err)
			os.Exit(1)
		}
		return
	}
	if err := run(*env, *root, *booksRoot, *bots, *week, *from, *to, *equity, *stressCmd); err != nil {
		fmt.Fprintln(os.Stderr, "evidence:", err)
		os.Exit(1)
	}
}

func run(env, root, booksRoot, bots, week, from, to string, equity float64, stressCmd string) error {
	if env != "stable" && env != "mvp" {
		return fmt.Errorf("-env %q: stable | mvp", env)
	}
	if root == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		root = filepath.Join(home, "dev", "go", "optionsBot-env", env)
	}
	if booksRoot == "" {
		booksRoot = root
	}
	w, err := window(week, from, to)
	if err != nil {
		return err
	}
	names := strings.Split(bots, ",")
	if equity > 0 && len(names) != 1 {
		return fmt.Errorf("-equity is in one coin: give a single -bot")
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil))) // the bot's rules log; the report says it all
	for _, bot := range names {
		bot = strings.ToLower(strings.TrimSpace(bot))
		in := evidence.Load(env, bot, evidence.BotPaths(root, booksRoot, bot), w, equity, os.Stderr)
		in.Account = evidence.DeribitAccount(root) // live → the replay vs live section shows % only (#488)
		evidence.RunStress(&in, stressCmd)
		md, js := evidence.OutPaths(root, w.Label, bot)
		if err := evidence.Write(evidence.Build(in), md, js); err != nil {
			return err
		}
		fmt.Printf("%s %s %s: %s, %s\n", env, bot, w.Label, md, js)
	}
	return nil
}

// runTrack writes the track record and/or the trend of each bot from the
// files already in the clone (the history and the weekly reports).
func runTrack(env, root, bots string, track, trend bool) error {
	if env != "stable" && env != "mvp" {
		return fmt.Errorf("-env %q: stable | mvp", env)
	}
	root, err := envRoot(root, env)
	if err != nil {
		return err
	}
	for _, bot := range strings.Split(bots, ",") {
		bot = strings.ToLower(strings.TrimSpace(bot))
		in := evidence.LoadTrack(env, bot, root, os.Stderr)
		if track {
			md, js := evidence.TrackOutPaths(root, bot)
			if err := evidence.WriteTrack(evidence.BuildTrackRecord(in), md, js); err != nil {
				return err
			}
			fmt.Printf("%s %s track record: %s, %s\n", env, bot, md, js)
		}
		if trend {
			md, js := evidence.TrendOutPaths(root, bot)
			tr := evidence.WithTrendSettings(evidence.BuildTrend(env, bot, in.WeeklySource, in.Weekly, in.Unreadable), in.Settings)
			if err := evidence.WriteTrend(tr, md, js); err != nil {
				return err
			}
			fmt.Printf("%s %s trend: %s, %s\n", env, bot, md, js)
		}
	}
	return nil
}

// runPack writes each bot's evidence pack from the reports already in the
// clone.
func runPack(env, root, bots string) error {
	if env != "stable" && env != "mvp" {
		return fmt.Errorf("-env %q: stable | mvp", env)
	}
	root, err := envRoot(root, env)
	if err != nil {
		return err
	}
	for _, bot := range strings.Split(bots, ",") {
		bot = strings.ToLower(strings.TrimSpace(bot))
		md, js := evidence.PackOutPaths(root, bot)
		if err := evidence.WritePack(evidence.BuildPack(evidence.LoadPack(env, bot, root, os.Stderr)), md, js); err != nil {
			return err
		}
		fmt.Printf("%s %s pack: %s, %s\n", env, bot, md, js)
	}
	return nil
}

// runCompare writes the direction trial scorecard of one bot (BTC unless
// -bot names another single bot).
func runCompare(stableRoot, mvpRoot, bots, week, from, to string) error {
	bot := strings.ToLower(strings.TrimSpace(bots))
	if bot == "btc,eth" {
		bot = "btc" // the trial's bot (#168)
	}
	if strings.Contains(bot, ",") {
		return fmt.Errorf("-compare-direction: give a single -bot")
	}
	var err error
	if stableRoot, err = envRoot(stableRoot, "stable"); err != nil {
		return err
	}
	if mvpRoot, err = envRoot(mvpRoot, "mvp"); err != nil {
		return err
	}
	w, err := window(week, from, to)
	if err != nil {
		return err
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(io.Discard, nil)))
	envs := []evidence.DirectionEnvRoot{{Env: "stable", Root: stableRoot}, {Env: "mvp", Root: mvpRoot}}
	in := evidence.LoadDirection(bot, envs, "stable", stableRoot, w, os.Stderr)
	md, js := evidence.DirectionOutPaths(stableRoot, w.Label)
	r := evidence.WithDirectionVerdict(evidence.BuildDirection(in), stableRoot, mvpRoot)
	if err := evidence.WriteDirection(r, md, js); err != nil {
		return err
	}
	fmt.Printf("direction %s %s: %s, %s\n", bot, w.Label, md, js)
	return nil
}

// runCompareHedgeOnly writes the hedge-only A/B of one ISO week.
func runCompareHedgeOnly(stableRoot, mvpRoot, bots, week string) error {
	if week == "" {
		week = evidence.LastWeek(time.Now()).Label
	}
	w, err := evidence.ParseWeek(week)
	if err != nil || w.Label != week {
		return fmt.Errorf("-compare-hedge-only needs -week <YYYY-Www> (%q)", week)
	}
	if stableRoot, err = envRoot(stableRoot, "stable"); err != nil {
		return err
	}
	if mvpRoot, err = envRoot(mvpRoot, "mvp"); err != nil {
		return err
	}
	var names []string
	for _, b := range strings.Split(bots, ",") {
		if b = strings.ToLower(strings.TrimSpace(b)); b != "" {
			names = append(names, b)
		}
	}
	in := evidence.LoadHedgeOnlyAB(w.Label, names, mvpRoot, stableRoot, os.Stderr)
	md, js := evidence.HedgeOnlyABOutPaths(stableRoot, w.Label)
	if err := evidence.WriteHedgeOnlyAB(evidence.BuildHedgeOnlyAB(in), md, js); err != nil {
		return err
	}
	fmt.Printf("hedge-only A/B %s: %s, %s\n", w.Label, md, js)
	return nil
}

func envRoot(root, env string) (string, error) {
	if root != "" {
		return root, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "dev", "go", "optionsBot-env", env), nil
}

func window(week, from, to string) (evidence.Window, error) {
	switch {
	case week != "" && (from != "" || to != ""):
		return evidence.Window{}, fmt.Errorf("-week or -from/-to, not both")
	case week != "":
		return evidence.ParseWeek(week)
	case from != "" || to != "":
		return evidence.ParseDays(from, to)
	}
	return evidence.LastWeek(time.Now()), nil
}
