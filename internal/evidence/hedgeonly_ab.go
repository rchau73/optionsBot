package evidence

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// The hedge-only A/B (#1061, docs/hedge-only-trial.md): mvp's BTC and ETH run
// hedge only (the futures hedge, no options) against stable's strangles plus
// the same hedge, since 2026-12-10. Each week, per coin, both arms side by
// side, copied from each clone's weekly report — nothing is recomputed — in
// percentages only. A week that is not a clean A/B week (mvp not hedge only
// all week, stable hedge only, a clone's futures hedge off or not rebuilt, the
// hedge methods differ, a report or a return missing) is shown but left out of
// the running total, with the reason.
// There is no verdict: the brief's thresholds are the product owner's.

// HedgeOnlyABLabel names the comparison.
const HedgeOnlyABLabel = "hedge-only A/B: mvp hedge only vs stable strangles + hedge"

// HedgeOnlyABFirstWeek is the first week of the A/B: hedge only was switched
// on on mvp on 2026-12-10 (a Thursday), so this week is never a whole week
// and shows as excluded; the brief's 12 full weeks count from 2026-W51.
const HedgeOnlyABFirstWeek = "2026-W50"

// HedgeOnlyABMinWeeks is the weeks counted before the brief's review: under
// it the running total is "too few to conclude (N weeks)".
const HedgeOnlyABMinWeeks = SampleMinWeeks

// HedgeOnlyABBots are the coins of the A/B.
var HedgeOnlyABBots = []string{"btc", "eth"}

// ABArm is one arm's week, copied from its weekly report. Percentages of the
// starting equity (returns, drawdown, worst day, fees) and of USD (hold);
// nil = the report has no value.
type ABArm struct {
	Env            string   `json:"env"`
	ReturnPct      *float64 `json:"return_pct"`       // net of fees, in the coin (live.perf)
	ReturnUSDPct   *float64 `json:"return_usd_pct"`   // net of fees, in USD (hold.return_usd_pct)
	HoldPct        *float64 `json:"hold_usd_pct"`     // holding the coin (hold.hold_return_usd_pct)
	MaxDrawdownPct *float64 `json:"max_drawdown_pct"` // live.perf
	WorstDayPct    *float64 `json:"worst_day_pct"`    // live.worst_day
	WorstDayDate   string   `json:"worst_day_date,omitempty"`
	FeesPct        *float64 `json:"fees_pct"`     // live.fees_pct: fees booked at close (each with its opening share) + the hedge's
	Method         string   `json:"hedge_method"` // hedge_trial.method; "" = no hedge
	HedgeMode      string   `json:"hedge_mode"`   // hedge_trial.mode as the report read it: hedge | shed | "" (never switched on)
	HedgeOnly      string   `json:"hedge_only"`   // HedgeOnlyWeek.Text
	HedgeOnlyHours float64  `json:"hedge_only_hours"`
	// Futures is futures_hedge.status: "not rebuilt" = the figures above are
	// the options alone, the perpetual left out; FuturesNote says why.
	Futures     string `json:"futures_hedge"`
	FuturesNote string `json:"futures_note,omitempty"`
}

// ABWeek is one week of one coin.
type ABWeek struct {
	Week    string `json:"week"`
	Counted bool   `json:"counted"`
	Reason  string `json:"reason,omitempty"` // why not counted
	Mvp     *ABArm `json:"mvp"`              // nil = no report
	Stable  *ABArm `json:"stable"`
}

// ABTotal is one arm's running total over the counted weeks: returns and
// fees summed (pp), the worst weekly drawdown and the worst day.
type ABTotal struct {
	ReturnPct      *float64 `json:"return_pct"`
	ReturnUSDPct   *float64 `json:"return_usd_pct"`
	HoldPct        *float64 `json:"hold_usd_pct"`
	FeesPct        *float64 `json:"fees_pct"`
	MaxDrawdownPct *float64 `json:"worst_max_drawdown_pct"`
	WorstDayPct    *float64 `json:"worst_day_pct"`
	WorstDayDate   string   `json:"worst_day_date,omitempty"`
}

// ABCoin is one coin: the asked week, every week since the A/B began, and
// the running total.
type ABCoin struct {
	Bot     string   `json:"bot"`
	This    ABWeek   `json:"week"`
	Weeks   []ABWeek `json:"weeks"` // HedgeOnlyABFirstWeek → the asked week, oldest first
	Counted int      `json:"weeks_counted"`
	Sample  Sample   `json:"sample"`
	Line    string   `json:"line"` // "too few to conclude (N weeks)" or the review's line
	Mvp     ABTotal  `json:"mvp_total"`
	Stable  ABTotal  `json:"stable_total"`
}

// HedgeOnlyAB is the comparison as of one ISO week.
type HedgeOnlyAB struct {
	Label     string   `json:"label"`
	Week      string   `json:"week"`
	FirstWeek string   `json:"first_week"`
	MinWeeks  int      `json:"min_weeks"`
	Rule      string   `json:"rule"`
	Sources   []string `json:"sources"`
	Coins     []ABCoin `json:"coins"`
}

// HedgeOnlyABInputs are both clones' weekly reports per bot (ReadWeekly).
type HedgeOnlyABInputs struct {
	Week                 string
	Bots                 []string
	Mvp, Stable          map[string][]Report
	MvpSource, StableSrc string
}

// BuildHedgeOnlyAB is the comparison. Pure.
func BuildHedgeOnlyAB(in HedgeOnlyABInputs) HedgeOnlyAB {
	ab := HedgeOnlyAB{Label: HedgeOnlyABLabel, Week: in.Week, FirstWeek: HedgeOnlyABFirstWeek, MinWeeks: HedgeOnlyABMinWeeks,
		Rule: "docs/hedge-only-trial.md", Sources: []string{in.MvpSource, in.StableSrc}, Coins: []ABCoin{}}
	weeks := abWeeks(HedgeOnlyABFirstWeek, in.Week)
	for _, bot := range in.Bots {
		mvp, stable := reportsByWeek(in.Mvp[bot]), reportsByWeek(in.Stable[bot])
		c := ABCoin{Bot: bot, Weeks: []ABWeek{}}
		for _, wk := range weeks {
			w := abWeekOf(wk, mvp, stable)
			c.Weeks = append(c.Weeks, w)
			if w.Week == in.Week {
				c.This = w
			}
			if w.Counted {
				c.Counted++
				addTotal(&c.Mvp, w.Mvp)
				addTotal(&c.Stable, w.Stable)
			}
		}
		if c.This.Week == "" { // asked before the A/B began
			c.This = ABWeek{Week: in.Week, Reason: "before the A/B began (" + HedgeOnlyABFirstWeek + ")"}
		}
		c.Sample = WeeksSample(c.Counted, nil, "")
		c.Line = fmt.Sprintf("%d of the %d weeks the review needs counted: the decision is the product owner's (%s)", c.Counted, HedgeOnlyABMinWeeks, ab.Rule)
		if c.Counted < HedgeOnlyABMinWeeks {
			c.Line = fmt.Sprintf("%s (%s)", ThinNote, plural(c.Counted, "week"))
		}
		ab.Coins = append(ab.Coins, c)
	}
	return ab
}

// abWeeks are the ISO weeks from first to last, both included.
func abWeeks(first, last string) []string {
	f, err := ParseWeek(first)
	if err != nil {
		return nil
	}
	var out []string
	for from := f.From; ; from = from.AddDate(0, 0, 7) {
		label := weekLabel(from)
		if label > last {
			return out
		}
		out = append(out, label)
	}
}

func reportsByWeek(rs []Report) map[string]Report {
	out := map[string]Report{}
	for _, r := range rs {
		out[r.Week] = r
	}
	return out
}

// abWeekOf is one week of one coin, and whether it counts.
func abWeekOf(week string, mvp, stable map[string]Report) ABWeek {
	w := ABWeek{Week: week}
	m, mok := mvp[week]
	s, sok := stable[week]
	if mok {
		w.Mvp = armOf("mvp", m)
	}
	if sok {
		w.Stable = armOf("stable", s)
	}
	switch {
	case !mok && !sok:
		w.Reason = "no weekly report on either clone"
	case !mok:
		w.Reason = "mvp's weekly report is missing"
	case !sok:
		w.Reason = "stable's weekly report is missing"
	case m.HedgeOnly.Status != HedgeOnlyWhole:
		w.Reason = "mvp was not hedge only all week (" + m.HedgeOnly.Line() + ")"
	case s.HedgeOnly.Status != HedgeOnlyNo:
		w.Reason = "stable was not on strangles all week (" + s.HedgeOnly.Line() + ")"
	case w.Mvp.HedgeMode != HedgeModeHedge && w.Stable.HedgeMode != HedgeModeHedge:
		w.Reason = "neither clone ran the futures hedge (" + hedgeOffText(w.Mvp) + "; " + hedgeOffText(w.Stable) + ")"
	case w.Mvp.HedgeMode != HedgeModeHedge:
		w.Reason = hedgeOffText(w.Mvp)
	case w.Stable.HedgeMode != HedgeModeHedge:
		w.Reason = hedgeOffText(w.Stable)
	case w.Mvp.Method != w.Stable.Method:
		w.Reason = fmt.Sprintf("the hedge methods differ (mvp %s, stable %s)", methodText(w.Mvp.Method), methodText(w.Stable.Method))
	case w.Mvp.Futures == FuturesNotRebuilt:
		w.Reason = notRebuiltText(w.Mvp)
	case w.Stable.Futures == FuturesNotRebuilt:
		w.Reason = notRebuiltText(w.Stable)
	case w.Mvp.ReturnUSDPct == nil || w.Stable.ReturnUSDPct == nil:
		w.Reason = "a USD return is not known (equity or spot missing)"
	default:
		w.Counted = true
	}
	return w
}

// hedgeOffText names a clone whose futures hedge was not on when its report
// ran: switched off (shed) or never switched on.
func hedgeOffText(a *ABArm) string {
	if a.HedgeMode == HedgeModeShed {
		return a.Env + "'s futures hedge was switched off when its report ran"
	}
	return a.Env + "'s futures hedge was never switched on"
}

// notRebuiltText names a clone whose perpetual the report could not rebuild:
// its figures are the options alone.
func notRebuiltText(a *ABArm) string {
	s := a.Env + "'s futures hedge was not rebuilt, so its figures leave the perpetual out"
	if a.FuturesNote != "" {
		s += " (" + a.FuturesNote + ")"
	}
	return s
}

func methodText(m string) string {
	if m == "" {
		return "none"
	}
	return m
}

// armOf copies one report's figures: percentages only.
func armOf(env string, r Report) *ABArm {
	a := &ABArm{Env: env, Method: r.Hedge.Method, HedgeMode: r.Hedge.Mode, HedgeOnly: r.HedgeOnly.Text(), HedgeOnlyHours: r.HedgeOnly.Hours,
		Futures: r.Futures.Status, FuturesNote: r.Futures.Note}
	if p := r.Live.Perf; p.Points > 0 && p.EquityKnown {
		a.ReturnPct, a.MaxDrawdownPct = ptr(p.ReturnPct), ptr(p.MaxDrawdownPct)
	}
	if r.Hold.Known {
		a.HoldPct = ptr(r.Hold.HoldReturnUSDPct)
		if r.Hold.StrategyKnown {
			a.ReturnUSDPct = ptr(r.Hold.ReturnUSDPct)
		}
	}
	if d := r.Live.WorstDay; d != nil {
		a.WorstDayPct, a.WorstDayDate = ptr(d.Pct), d.Date
	}
	a.FeesPct = copyPtr(r.Live.FeesPct)
	return a
}

// addTotal adds a counted week's arm to its running total.
func addTotal(t *ABTotal, a *ABArm) {
	sum := func(dst **float64, v *float64) {
		if v == nil {
			return
		}
		if *dst == nil {
			*dst = ptr(0)
		}
		**dst += *v
	}
	sum(&t.ReturnPct, a.ReturnPct)
	sum(&t.ReturnUSDPct, a.ReturnUSDPct)
	sum(&t.HoldPct, a.HoldPct)
	sum(&t.FeesPct, a.FeesPct)
	if a.MaxDrawdownPct != nil && (t.MaxDrawdownPct == nil || *a.MaxDrawdownPct < *t.MaxDrawdownPct) {
		t.MaxDrawdownPct = ptr(*a.MaxDrawdownPct)
	}
	if a.WorstDayPct != nil && (t.WorstDayPct == nil || *a.WorstDayPct < *t.WorstDayPct) {
		t.WorstDayPct, t.WorstDayDate = ptr(*a.WorstDayPct), a.WorstDayDate
	}
}

// HedgeOnlyABOutPaths are the comparison's two files:
// <stable>/data/evidence/hedge-only/<week>.md and .json.
func HedgeOnlyABOutPaths(root, week string) (md, js string) {
	dir := filepath.Join(root, "data", "evidence", "hedge-only")
	return filepath.Join(dir, week+".md"), filepath.Join(dir, week+".json")
}

// LoadHedgeOnlyAB reads both clones' weekly reports of each bot; a folder
// that cannot be read is noted and its weeks show as missing.
func LoadHedgeOnlyAB(week string, bots []string, mvpRoot, stableRoot string, notes io.Writer) HedgeOnlyABInputs {
	in := HedgeOnlyABInputs{Week: week, Bots: bots, Mvp: map[string][]Report{}, Stable: map[string][]Report{},
		MvpSource: filepath.Join(mvpRoot, "data", "evidence", "<week>", "<bot>.json"), StableSrc: filepath.Join(stableRoot, "data", "evidence", "<week>", "<bot>.json")}
	read := func(env, root, bot string) []Report {
		rs, bad, err := ReadWeekly(root, bot)
		if err != nil {
			fmt.Fprintf(notes, "%s %s: weekly reports not read: %v\n", env, bot, err)
		}
		if len(bad) > 0 {
			fmt.Fprintf(notes, "%s %s: weekly reports not parsed: %s\n", env, bot, strings.Join(bad, ", "))
		}
		return rs
	}
	for _, bot := range bots {
		in.Mvp[bot] = read("mvp", mvpRoot, bot)
		in.Stable[bot] = read("stable", stableRoot, bot)
	}
	return in
}

// WriteHedgeOnlyAB writes the Markdown and the JSON.
func WriteHedgeOnlyAB(ab HedgeOnlyAB, md, js string) error {
	return writeBoth(md, js, ab, func(w io.Writer) error { return WriteHedgeOnlyABMarkdown(w, ab) })
}

// WriteHedgeOnlyABMarkdown writes the comparison: percentages only.
func WriteHedgeOnlyABMarkdown(w io.Writer, ab HedgeOnlyAB) error {
	b := &strings.Builder{}
	p := func(format string, a ...any) { fmt.Fprintf(b, format, a...) }
	p("# %s — %s\n\n", strings.ToUpper(ab.Label[:1])+ab.Label[1:], ab.Week)
	p("**Past figures, net of fees — a measured window, not a promise of returns.** Percentages only, of each arm's margin balance at the week's start (hold: in USD). ")
	p("Copied from each clone's weekly report, nothing recomputed. A week counts when mvp ran hedge only all week, stable none of it, both clones' futures hedge was on with the same method, ")
	p("both perpetuals were rebuilt (else a return leaves the hedge out) and both USD returns are known; any other week is shown with its reason and left out of the running total. ")
	p("The hedge's mode and method are as each report read them when it ran: a switch inside the week that was undone before then is not seen. ")
	p("Fees are those booked at close (each close carries its leg's opening share) plus the hedge's: a strangle opened in the week and still open has its opening fee in a later week. ")
	p("The arms run on separate testnet accounts, mvp on main and stable on a release: not a controlled test. ")
	p("No verdict here: the decision rule is %s, its thresholds assumptions until the product owner confirms them. Sources: %s.\n\n", ab.Rule, strings.Join(ab.Sources, "; "))
	for _, c := range ab.Coins {
		p("## %s\n\n", strings.ToUpper(c.Bot))
		p("**%s** — %s\n\n", c.Line, c.Sample.Text())
		p("### %s\n\n", c.This.Week)
		writeABWeekTable(p, c.This)
		p("### Running total (%d counted week(s) since %s)\n\n", c.Counted, ab.FirstWeek)
		p("| Arm | Return %% | Return USD %% | Hold USD %% | Fees at close + hedge %% | Worst weekly max drawdown %% | Worst day %% |\n|---|---|---|---|---|---|---|\n")
		tot := func(name string, t ABTotal) {
			day := pctText(t.WorstDayPct)
			if t.WorstDayDate != "" {
				day += " (" + t.WorstDayDate + ")"
			}
			p("| %s | %s | %s | %s | %s | %s | %s |\n", name, pctText(t.ReturnPct), pctText(t.ReturnUSDPct), pctText(t.HoldPct),
				unsignedPctText(t.FeesPct), pctText(t.MaxDrawdownPct), day)
		}
		tot("mvp: hedge only", c.Mvp)
		tot("stable: strangles + hedge", c.Stable)
		p("\nReturns and fees are summed over the counted weeks (pp); the drawdown and the day are the worst of those weeks.\n\n")
		p("| Week | Counted | Why not |\n|---|---|---|\n")
		for _, wk := range c.Weeks {
			yes := "yes"
			if !wk.Counted {
				yes = "no"
			}
			p("| %s | %s | %s |\n", wk.Week, yes, packCell(wk.Reason))
		}
		p("\n")
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func writeABWeekTable(p func(string, ...any), wk ABWeek) {
	if !wk.Counted {
		p("**Not counted**: %s.\n\n", wk.Reason)
	}
	p("| Arm | Return %% | Return USD %% | Hold USD %% | Max drawdown %% | Worst day %% | Fees at close + hedge %% | Hedge method | Hedge only |\n|---|---|---|---|---|---|---|---|---|\n")
	arm := func(name string, a *ABArm) {
		if a == nil {
			p("| %s | %s | | | | | | | |\n", name, NotReported)
			return
		}
		day := pctText(a.WorstDayPct)
		if a.WorstDayDate != "" {
			day += " (" + a.WorstDayDate + ")"
		}
		p("| %s | %s | %s | %s | %s | %s | %s | %s | %s |\n", name, pctText(a.ReturnPct), pctText(a.ReturnUSDPct), pctText(a.HoldPct),
			pctText(a.MaxDrawdownPct), day, unsignedPctText(a.FeesPct), methodText(a.Method), a.HedgeOnly)
	}
	arm("mvp: hedge only", wk.Mvp)
	arm("stable: strangles + hedge", wk.Stable)
	p("\n")
}

func pctText(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%+.2f", *v)
}

func unsignedPctText(v *float64) string {
	if v == nil {
		return "unknown"
	}
	return fmt.Sprintf("%.2f", *v)
}
