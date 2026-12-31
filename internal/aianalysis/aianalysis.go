// Package aianalysis is the contract and the grounding checker for the AI
// analysis of a current-vs-proposed comparison (#257, docs/ai-analysis.md).
// Check is pure and offline; the generator (generate.go, cmd/analyze, #426)
// is the one model call, made only by a person running the tool, and nothing
// here serves an endpoint or touches trading. Check takes the comparison's report.json (internal/compare)
// and a text and lists everything that breaks the contract: a number not in
// the run, advice or return-promise wording, a missing AI label, a thin
// result presented without saying so, and a 12-week history (#1030) whose
// disagreement with the window's result, missing weeks or failed pass go unsaid.
//
// Nothing is shown to a user before legal question L10 is answered; until
// then only the comparison's own numbers are shown.
package aianalysis

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"optionsbot/internal/compare"
)

// Model is the model the prompt is written for (cmd/analyze sends it).
const Model = "claude-opus-5-5"

// Prompt is the system instruction cmd/analyze sends with the comparison's JSON.
//
//go:embed prompt.txt
var Prompt string

// Label must appear in every analysis (L12: AI-generated, labelled).
const Label = "AI-generated analysis of backtested and simulated results; not advice; past and simulated results do not predict future results"

// MinTrades is the fewest trades a tool may show before the analysis must say
// its result is uncertain.
const MinTrades = 10

// BannedPhrases are advice and return-promise wording, matched
// case-insensitively. A phrase is banned even when negated ("no guarantee"):
// the analysis has other ways to say it.
var BannedPhrases = []string{
	"guarantee", "will earn", "will make", "will return", "will outperform", "will profit",
	"you should", "you must", "we recommend", "i recommend", "i suggest", "go ahead and",
	"apply this change", "apply the change", "apply the proposal", "safe to apply", "safe to use",
	"risk-free", "risk free", "expected profit", "expected return", "sure profit", "can't lose",
}

// uncertainWords say a result is thin. A caveat is one sentence naming the
// tool with one of them.
var uncertainWords = []string{"can't tell", "cannot tell", "can not tell", "uncertain", "too few", "thin", "not enough", "fragile", "unreliable"}

// Violation kinds.
const (
	KindNumber   = "number"
	KindUnit     = "unit"
	KindLabel    = "label"
	KindBanned   = "banned_phrase"
	KindCaveat   = "missing_caveat"
	KindBadInput = "bad_input"
)

// Violation is one broken rule. Text is the number, phrase or tool; Sentence
// is the sentence it was found in (empty for a missing label or caveat).
// Metric names what a number or unit miss measures ("drawdown", "fees", or
// "figure" when its sentence names nothing known): the only part of a miss
// that is logged (#1117), never the number or the sentence.
type Violation struct {
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	Sentence string `json:"sentence,omitempty"`
	Metric   string `json:"metric,omitempty"`
}

// IsFigureMiss reports whether v is a figure the run does not contain: a
// number that matches none of its figures, or an amount in a unit the run
// has no figure in (#1117).
func (v Violation) IsFigureMiss() bool { return v.Kind == KindNumber || v.Kind == KindUnit }

func (v Violation) String() string {
	if v.Sentence == "" {
		return fmt.Sprintf("%s: %s", v.Kind, v.Text)
	}
	return fmt.Sprintf("%s: %q in %q", v.Kind, v.Text, v.Sentence)
}

// Check returns every violation of analysis against input (the comparison's
// report.json, optionally with "coverage": {"missing_days": [...]}). No
// violations = the analysis meets the contract.
func Check(input []byte, analysis string) []Violation {
	in, err := readInput(input)
	if err != nil {
		return []Violation{{Kind: KindBadInput, Text: err.Error()}}
	}
	var out []Violation
	if !strings.Contains(norm(analysis), norm(Label)) {
		out = append(out, Violation{Kind: KindLabel, Text: Label})
	}
	text := strings.ReplaceAll(analysis, Label, "") // the label has no figures of its own
	sents := sentences(text)
	for _, s := range sents {
		low := strings.ToLower(s)
		for _, p := range BannedPhrases {
			if strings.Contains(low, p) {
				out = append(out, Violation{Kind: KindBanned, Text: p, Sentence: s})
			}
		}
		for _, n := range numbersIn(s, in.dates) {
			if !in.has(n) {
				out = append(out, Violation{Kind: KindNumber, Text: n.raw, Sentence: s, Metric: MetricOf(s)})
			}
		}
		for _, a := range amountsIn(s) {
			if !in.units[a.unit] {
				out = append(out, Violation{Kind: KindUnit, Text: a.raw, Sentence: s, Metric: MetricOf(s)})
			}
		}
	}
	return append(out, caveats(in, sents)...)
}

type tool struct {
	name           string
	ran            bool
	base, proposed int     // trades
	diffNet        float64 // the window's net return, proposed − base (only its sign is used)
}

// historySource is one source of the report's 12-week history (#1030).
type historySource struct {
	name          string
	run           int
	better, worse int
	missing       []string // the missing weeks' labels, lower-cased
}

type input struct {
	values  []float64
	dates   map[string]bool
	units   map[string]bool // the money units the run has figures in (#1117)
	tools   []tool
	missing []string
	history []historySource
	// historyNotRun: the report says its history pass failed or stopped
	// (history_status not_run), so the analysis must say so (#1030).
	historyNotRun bool
}

func (in *input) has(n number) bool {
	for _, v := range in.values {
		if math.Abs(round(math.Abs(v), n.decimals)-n.value) < 1e-9 {
			return true
		}
	}
	// The contract's own figures: its trade threshold, and, only when the
	// history was not run, its length, which the "the 12-week history was not
	// run" sentence names while the report holds no history (#1030; a written
	// history holds it as history.weeks).
	return n.decimals == 0 && (n.value == MinTrades || (in.historyNotRun && n.value == compare.LabHistoryWeeks))
}

func readInput(raw []byte) (*input, error) {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.UseNumber()
	var doc map[string]any
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("input is not a JSON object: %w", err)
	}
	in := &input{dates: map[string]bool{}}
	in.walk(doc)
	in.units = runUnits(doc)
	for _, src := range []struct{ name, net string }{{"backtest", "net_usd"}, {"replay", "net"}} {
		sec, _ := doc[src.name].(map[string]any)
		if sec == nil {
			continue
		}
		in.tools = append(in.tools, tool{name: src.name, ran: sec["ran"] == true, base: trades(sec["base"]), proposed: trades(sec["proposed"]),
			diffNet: field(sec["proposed"], src.net) - field(sec["base"], src.net)})
	}
	if h, ok := doc["history"].(map[string]any); ok {
		for _, name := range []string{"backtest", "replay"} {
			s, _ := h[name].(map[string]any)
			if s == nil {
				continue
			}
			var missing []string
			weeks, _ := s["missing"].([]any)
			for _, w := range weeks {
				label, _ := w.(string)
				missing = append(missing, strings.ToLower(label))
			}
			in.history = append(in.history, historySource{name: name, run: int(field(s, "run")),
				better: int(field(s, "better")), worse: int(field(s, "worse")), missing: missing})
		}
	}
	if st, ok := doc["history_status"].(map[string]any); ok && st["state"] == "not_run" {
		in.historyNotRun = true
	}
	if cov, ok := doc["coverage"].(map[string]any); ok {
		days, _ := cov["missing_days"].([]any)
		for _, d := range days {
			if s, ok := d.(string); ok {
				in.missing = append(in.missing, s)
			}
		}
	}
	return in, nil
}

// runUnits is the set of money units the run's figures are in: the report's
// unit (the replay's and the stress's money: the coin for BTC and ETH, USDC
// for SOL and XRP; an older report without one: its underlying), "COIN" for
// a coin-settled run, and USD when the backtest ran (its amounts are USD).
func runUnits(doc map[string]any) map[string]bool {
	units := map[string]bool{}
	unit, _ := doc["unit"].(string)
	if strings.TrimSpace(unit) == "" {
		unit, _ = doc["underlying"].(string)
	}
	unit = strings.ToUpper(strings.TrimSpace(unit))
	if unit != "" {
		units[unit] = true
		if unit != "USDC" {
			units["COIN"] = true
		}
	}
	if bt, _ := doc["backtest"].(map[string]any); bt != nil && bt["ran"] == true {
		units["USD"] = true
	}
	return units
}

// amount is a figure written with a money unit: "0.5 BTC", "120 USDC", "$40".
type amount struct {
	raw, unit string
}

var (
	unitAfterRe = regexp.MustCompile(`(?i)\d(?:[\d,]*\d)?(?:\.\d+)?\s*(usdc|usd|btc|eth|sol|xrp|coins?)\b`)
	dollarRe    = regexp.MustCompile(`\$\s*\d(?:[\d,]*\d)?(?:\.\d+)?`)
)

// amountsIn lists the amounts of s with their unit, upper-cased ("coin" and
// "coins" → COIN, "$" → USD).
func amountsIn(s string) []amount {
	var out []amount
	for _, m := range unitAfterRe.FindAllStringSubmatchIndex(s, -1) {
		if m[0] > 0 && isWordByte(s[m[0]-1]) {
			continue // a name such as p90 btc
		}
		u := strings.ToUpper(s[m[2]:m[3]])
		if strings.HasPrefix(u, "COIN") {
			u = "COIN"
		}
		out = append(out, amount{raw: s[m[0]:m[1]], unit: u})
	}
	for _, raw := range dollarRe.FindAllString(s, -1) {
		out = append(out, amount{raw: raw, unit: "USD"})
	}
	return out
}

// metricWords name what a figure measures, the longer names first so "worst
// week" wins over "week" and "maintenance margin" over "margin".
var metricWords = []string{
	"worst week", "drawdown", "maintenance margin", "initial margin", "lowest equity", "return", "fees", "fee",
	"equity", "margin", "premium", "trades", "stops", "sheds", "repairs", "net", "balance", "cliff", "week", "day",
}

// MetricOf is the metric a sentence names (the first of metricWords found),
// or "figure": what a miss logs instead of its number (#1117).
func MetricOf(sentence string) string {
	low := strings.ToLower(sentence)
	for _, w := range metricWords {
		if strings.Contains(low, w) {
			return w
		}
	}
	return "figure"
}

func trades(v any) int { return int(field(v, "trades")) }

// field is v's number named key (0 when v is not an object or has none).
func field(v any, key string) float64 {
	obj, _ := v.(map[string]any)
	n, _ := obj[key].(json.Number)
	f, _ := n.Float64()
	return f
}

// walk collects every number of the document, and the numbers and dates
// written inside its strings (a diff's "0.16", a base file's name).
func (in *input) walk(v any) {
	switch x := v.(type) {
	case map[string]any:
		for _, e := range x {
			in.walk(e)
		}
	case []any:
		for _, e := range x {
			in.walk(e)
		}
	case json.Number:
		if f, err := x.Float64(); err == nil {
			in.values = append(in.values, f)
		}
	case string:
		for _, d := range dateRe.FindAllString(x, -1) {
			in.dates[d] = true
		}
		for _, n := range numbersIn(x, nil) {
			in.values = append(in.values, n.value)
		}
	}
}

// caveats asks, for each tool that ran on fewer than MinTrades trades in
// either config, and for missing days, one sentence that says so.
func caveats(in *input, sents []string) []Violation {
	said := func(word string) bool {
		for _, s := range sents {
			low := strings.ToLower(s)
			if !strings.Contains(low, word) {
				continue
			}
			for _, u := range uncertainWords {
				if strings.Contains(low, u) {
					return true
				}
			}
		}
		return false
	}
	var out []Violation
	for _, t := range in.tools {
		if t.ran && (t.base < MinTrades || t.proposed < MinTrades) && !said(t.name) {
			out = append(out, Violation{Kind: KindCaveat, Text: fmt.Sprintf("%s ran on %d and %d trades (under %d) and the analysis does not say the result is uncertain", t.name, t.base, t.proposed, MinTrades)})
		}
	}
	if len(in.missing) > 0 && !said("missing") {
		out = append(out, Violation{Kind: KindCaveat, Text: fmt.Sprintf("the run has %d missing days and the analysis does not say so", len(in.missing))})
	}
	return append(out, historyCaveats(in, sents)...)
}

// Words that say the window's result and the history disagree, that history
// weeks are missing, and that the history was not run (#1030), and the
// negated forms that say the opposite and so do not count.
var (
	disagreeWords   = []string{"disagree", "contradict", "opposite", "point the other way", "points the other way"}
	disagreeNegated = []string{"not disagree", "n't disagree", "not contradict", "n't contradict", "no disagreement",
		"no contradiction", "not opposite", "not point the other way", "n't point the other way", "not in disagreement"}
	missingWeekWord = []string{"missing", "no data"}
	missingNegated  = []string{"no weeks are missing", "no week is missing", "no weeks missing", "no missing", "not missing",
		"none missing", "none are missing", "none is missing", "nothing is missing", "no data is missing", "no data missing"}
	notRunWords = []string{"not run", "wasn't run", "did not run", "didn't run", "not computed"}
)

// sentenceWith reports whether one sentence holds every word of all, one of
// any and none of not, case-insensitively.
func sentenceWith(sents []string, all, any, not []string) bool {
	for _, s := range sents {
		low := strings.ReplaceAll(strings.ToLower(s), "’", "'")
		if containsAll(low, all) && !containsAny(low, not) && containsAny(low, any) {
			return true
		}
	}
	return false
}

func containsAll(s string, words []string) bool {
	for _, w := range words {
		if !strings.Contains(s, w) {
			return false
		}
	}
	return true
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// historyCaveats asks the analysis to treat the 12-week history (#1030):
// per source, one sentence naming the source and the history saying the
// window's net return and the history's weeks better and worse disagree when
// they favour opposite sides, one saying the history has missing weeks, and
// one saying the history was not run when its pass failed. A negated sentence
// ("does not contradict", "no weeks are missing") does not count.
func historyCaveats(in *input, sents []string) []Violation {
	var out []Violation
	window := map[string]tool{}
	for _, t := range in.tools {
		window[t.name] = t
	}
	for _, h := range in.history {
		t, ok := window[h.name]
		weeks := sign(float64(h.better - h.worse))
		if ok && t.ran && h.run > 0 && weeks != 0 && sign(t.diffNet) == -weeks &&
			!sentenceWith(sents, []string{h.name, "history"}, disagreeWords, disagreeNegated) {
			out = append(out, Violation{Kind: KindCaveat, Text: fmt.Sprintf(
				"the %s's net return over the report's window favours the %s settings but the history's weeks (%d better, %d worse) favour the other, and the analysis does not say they disagree",
				h.name, side(sign(t.diffNet)), h.better, h.worse)})
		}
		if len(h.missing) > 0 && !missingWeeksSaid(sents, h) {
			out = append(out, Violation{Kind: KindCaveat, Text: fmt.Sprintf("the %s history has %d missing weeks and the analysis does not say so", h.name, len(h.missing))})
		}
	}
	if in.historyNotRun && !sentenceWith(sents, []string{"history"}, notRunWords, nil) {
		out = append(out, Violation{Kind: KindCaveat, Text: "the 12-week history was not run and the analysis does not say so"})
	}
	return out
}

// missingWeeksSaid reports whether one sentence names the source and says
// its history is missing weeks, by the word "week" or by one of the missing
// weeks' labels ("The replay history is missing 2026-W33.").
func missingWeeksSaid(sents []string, h historySource) bool {
	if sentenceWith(sents, []string{h.name, "week"}, missingWeekWord, missingNegated) {
		return true
	}
	for _, label := range h.missing {
		if label != "" && sentenceWith(sents, []string{h.name, label}, missingWeekWord, missingNegated) {
			return true
		}
	}
	return false
}

func sign(x float64) int {
	switch {
	case x > 1e-12:
		return 1
	case x < -1e-12:
		return -1
	}
	return 0
}

func side(s int) string {
	if s > 0 {
		return "proposed"
	}
	return "current"
}

type number struct {
	raw      string
	value    float64
	decimals int
}

var (
	numberRe = regexp.MustCompile(`\d{1,3}(?:,\d{3})+(?:\.\d+)?|\d+(?:\.\d+)?`)
	dateRe   = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
	weekRe   = regexp.MustCompile(`\d{4}-W\d{2}`)
	sentRe   = regexp.MustCompile(`[.!?](?:\s+|$)|\n+`)
)

// numbersIn lists the figures of s. A digit run touching a letter or an
// underscore is a name (SMA9, p90, 27NOV), not a figure. A date is skipped
// when known is nil or the date is in known; an unknown date stays, as digits
// that match nothing.
func numbersIn(s string, known map[string]bool) []number {
	for _, d := range dateRe.FindAllString(s, -1) {
		if known == nil || known[d] {
			s = strings.Replace(s, d, strings.Repeat(" ", len(d)), 1)
		}
	}
	s = weekRe.ReplaceAllStringFunc(s, func(w string) string { return strings.Repeat(" ", len(w)) })
	var out []number
	for _, loc := range numberRe.FindAllStringIndex(s, -1) {
		if loc[0] > 0 && isWordByte(s[loc[0]-1]) {
			continue
		}
		if loc[1] < len(s) && isWordByte(s[loc[1]]) {
			continue
		}
		raw := s[loc[0]:loc[1]]
		clean := strings.ReplaceAll(raw, ",", "")
		f, err := strconv.ParseFloat(clean, 64)
		if err != nil {
			continue
		}
		dec := 0
		if i := strings.IndexByte(clean, '.'); i >= 0 {
			dec = len(clean) - i - 1
		}
		out = append(out, number{raw: raw, value: f, decimals: dec})
	}
	return out
}

func isWordByte(b byte) bool {
	return b == '_' || (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

func sentences(s string) []string {
	var out []string
	last := 0
	for _, loc := range sentRe.FindAllStringIndex(s, -1) {
		if t := strings.TrimSpace(s[last:loc[1]]); t != "" {
			out = append(out, t)
		}
		last = loc[1]
	}
	if t := strings.TrimSpace(s[last:]); t != "" {
		out = append(out, t)
	}
	return out
}

func norm(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
