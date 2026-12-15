// Command labrun is the lab's runner (#641, epic E9): it takes the run
// requests the monitor queued (POST /api/lab/requests →
// data/compare/requests/<id>.json) one at a time and runs cmd/compare on each
// — the shipped config of its coin against the same config with the proposed
// values (-set), -neighbours for every changed setting (#1017: numbers checked
// within -neighbours-timeout, the others listed as not checked), over the last -days
// whole UTC days — and writes the status back: running, then done with the
// report's id, or failed with a short reason. A request queued more than a
// day ago is expired. At most one runner works at a time (a lock folder in
// the queue). A done run gets its 12-week history (#982, a second
// cmd/compare call with -history-into, bounded by -history-timeout, the
// whole process group killed past it): marked running in the report while it
// runs, a failure leaves the run done with a history_note. Then it writes the
// AI analysis beside the report (#792, cmd/analyze's code, ANTHROPIC_API_KEY),
// after the history so it judges the change on the 12 weeks too (#1030): best
// effort, one call per run, a failure only noted on the request; a run left
// with its analysis pending by a stopped runner gets it on the next pass; the
// monitor withholds it until legal question L10.
// It writes no config and applies no setting. Run by
// scripts/lab_runner.sh.
//
//	go run ./cmd/labrun -queue data/compare/requests -out data/compare
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"time"

	"optionsbot/internal/aianalysis"
	"optionsbot/internal/compare"
)

func main() {
	o := compare.LabRunOptions{}
	flag.StringVar(&o.QueueDir, "queue", "data/compare/requests", "the monitor's request queue")
	flag.StringVar(&o.OutDir, "out", "data/compare", "cmd/compare's reports folder (the monitor's COMPARE_DIR)")
	flag.StringVar(&o.Base, "base", "config_{u}.yaml", "the current config, {u} = the coin in lower case")
	flag.StringVar(&o.Replay, "replay", "data/{u}/data/market", "recorded books (skipped when the folder is missing)")
	flag.StringVar(&o.Stress, "stress", "data/stress/{u}", "captured book for the stress shocks (skipped when the folder is missing)")
	flag.StringVar(&o.CSV, "csv", "", "backtest data (empty = cmd/compare's default)")
	flag.IntVar(&o.Days, "days", 7, "the window: the last N whole UTC days")
	flag.BoolVar(&o.History, "history", true, "after a done run, compare the last 12 whole ISO weeks week by week into its report (#982)")
	flag.DurationVar(&o.HistoryTimeout, "history-timeout", compare.LabHistoryTimeout, "longest the history pass may take; past it the run stays done, with a note")
	flag.DurationVar(&o.NeighboursTimeout, "neighbours-timeout", compare.LabNeighboursTimeout, "longest a run's fragility checks may take together (#1017); a setting not finished by then is listed as not checked, the run stays done")
	compareCmd := flag.String("compare-cmd", "go run ./cmd/compare", "command that runs cmd/compare, from the repository")
	timeout := flag.Duration("timeout", 3*time.Hour, "longest one comparison may take")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	slog.SetDefault(log)
	model, modelName, err := aianalysis.ModelFor("", os.Getenv("ANTHROPIC_API_KEY"))
	if err != nil {
		log.Warn("lab runner: no ANTHROPIC_API_KEY, runs get no analysis", "component", "lab")
	}
	analyze := aianalysis.LabAnalyzer(model, modelName, time.Now)
	sum, err := compare.RunLabQueue(context.Background(), o, time.Now, compare.CommandRunner(*compareCmd, *timeout, log), analyze)
	if errors.Is(err, compare.ErrRunnerBusy) {
		log.Info("lab runner: another run is in progress, nothing taken", "component", "lab")
		return
	}
	if err != nil {
		log.Error("lab runner failed", "component", "lab", "error", err)
		os.Exit(1)
	}
	log.Info("lab runner pass done", "component", "lab", "done", sum.Done, "failed", sum.Failed, "expired", sum.Expired, "orphaned", sum.Orphaned)
}
