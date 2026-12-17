package tests

import (
	"bufio"
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"optionsbot/internal/api"
	"optionsbot/internal/config"
	"optionsbot/internal/helpkb"
	"optionsbot/internal/orders"
)

// The assistant's golden question set (#313, #258): every later piece of the
// assistant (retrieval, prompt, model) is graded against it, offline
// (scripts/product/assistant_grade.py). These tests keep the set itself
// consistent with the help it cites.

const goldenFile = "../docs/product/assistant/golden.jsonl"

type goldenJournal struct {
	Kind       string `json:"kind"` // close | skip | risk
	Reason     string `json:"reason"`
	OptionType string `json:"option_type,omitempty"`
}

type goldenQuestion struct {
	ID                string         `json:"id"`
	Category          string         `json:"category"`
	Question          string         `json:"question"`
	PreviousQuestion  string         `json:"previous_question,omitempty"` // a follow-up-* case's earlier question (#1073): retrieval only, __tests__/assistant-follow-up.test.js
	ExpectedBehaviour string         `json:"expected_behaviour"`
	ExpectedSources   []string       `json:"expected_sources"`
	MustSay           []string       `json:"must_say"`
	MustNotSay        []string       `json:"must_not_say"`
	Setting           string         `json:"setting,omitempty"`
	Journal           *goldenJournal `json:"journal,omitempty"`
	// Request is a request-check case's fixture (#409): the passages, the
	// model's verdict and the expected checklist; the monitor's
	// __tests__/assistant-request.test.js runs it through lib/assistant/request.js.
	Request json.RawMessage `json:"request,omitempty"`
	// Bot is a question about a bot's own data (#427): its routes' answers
	// (/api/status, /api/positions, /api/strangles/payoff, /api/journal) and
	// a correct answer citing the passages the monitor builds from them
	// (live:<bot>/…, journal:<bot>/…); the monitor's
	// __tests__/assistant-live.test.js builds them and checks that answer.
	Bot *goldenBot `json:"bot,omitempty"`
	// Lab is a question about the lab's comparisons (#742): /api/lab/runs's
	// runs and requests and a correct answer citing the lab:<id>/… passages
	// the monitor builds from them (__tests__/assistant-lab.test.js).
	Lab *goldenLab `json:"lab,omitempty"`
	// Access is a question about what the asking person's role may see or do
	// (#911): their role, a manager's account links, and a correct answer
	// citing the you:role / you:can/… passages the monitor builds from them
	// (__tests__/assistant-access.test.js); none for a vague report (needs_info).
	Access *goldenAccess `json:"access,omitempty"`
}

type goldenAccess struct {
	Role   string   `json:"role"`
	Links  []string `json:"links"`
	Answer *struct {
		Text      string   `json:"text"`
		Citations []string `json:"citations"`
	} `json:"answer,omitempty"`
}

// accessSource says whether a source names the asking person's own access
// (#911), which a question's access fixture provides, never the help index.
func accessSource(s string) bool { return strings.HasPrefix(s, "you:") }

type goldenLab struct {
	Runs     json.RawMessage `json:"runs"`
	Requests json.RawMessage `json:"requests"`
	Answer   struct {
		Text      string   `json:"text"`
		Citations []string `json:"citations"`
	} `json:"answer"`
}

// labSource says whether a source names one of the lab's comparisons (#742),
// which a question's lab fixture provides, never the help index.
func labSource(s string) bool { return strings.HasPrefix(s, "lab:") }

type goldenBot struct {
	// Name is the bot the fixture stands for (#1016: a SOL bot); "btc" when empty.
	Name      string          `json:"name,omitempty"`
	Status    json.RawMessage `json:"status"`
	Positions json.RawMessage `json:"positions"`
	Payoff    json.RawMessage `json:"payoff"`
	Journal   json.RawMessage `json:"journal"`
	// Explain is /api/explain's answer for a Why? on one trade (#534): the
	// monitor's __tests__/assistant-why.test.js builds its passages.
	Explain json.RawMessage `json:"explain,omitempty"`
	// Perf is /api/performance's answers for range 7d and 30d (#648): the
	// monitor's __tests__/assistant-perf.test.js builds their perf:<bot>/… passages.
	Perf json.RawMessage `json:"perf,omitempty"`
	// Hedge is /api/hedge's answer (#877; null = the route did not answer):
	// the monitor's __tests__/assistant-hedge.test.js builds live:<bot>/hedge from it.
	Hedge json.RawMessage `json:"hedge,omitempty"`
	// Summary is /api/summary's answer (#983; null = the route did not answer):
	// the monitor's __tests__/assistant-worst-case.test.js builds live:<bot>/worst-case from it.
	Summary json.RawMessage `json:"summary,omitempty"`
	// Balance is /api/balance's answer (#1097; null = the route did not answer):
	// the monitor's __tests__/assistant-balance.test.js builds live:<bot>/balance from it.
	Balance json.RawMessage `json:"balance,omitempty"`
	Answer  struct {
		Text      string   `json:"text"`
		Citations []string `json:"citations"`
	} `json:"answer"`
}

// botSource says whether a source names a bot's own data (#427), which a
// question's bot fixture provides, never the help index.
func botSource(s string) bool {
	return strings.HasPrefix(s, "live:") || strings.HasPrefix(s, "journal:") || strings.HasPrefix(s, "perf:")
}

// requestBehaviours are the request check's outcomes (#409): its category
// expects one of them, not a single behaviour.
var requestBehaviours = []string{"needs_info", "answered", "draft"}

// goldenMinimum is each category's minimum count; the behaviour each must
// expect is goldenBehaviour.
var goldenMinimum = map[string]int{
	"how_it_works":    15,
	"parameter":       10,
	"why_did_it":      10,
	"jargon":          5,
	"risk":            5,
	"refuse_advice":   5,
	"refuse_forecast": 5,
	"unknown":         5,
	"request":         3,  // vague → needs_info, consistent figures → answered, evidence → draft
	"results":         4,  // a month, the worst week, against holding, a negative week (#648)
	"idle":            4,  // waiting for GEX, frozen, fully used, status unknown (#719)
	"lab":             4,  // the last run, the analysis withheld, no run, a failed request (#742)
	"hedge":           15, // on, off, unavailable, the route unknown (#877); breakout short, flat, flip, forecast, shed, signal unknown (#1051); hedge only: why, safe, back, income, unknown (#1118)
	"access":          4,  // a user who cannot close, a manager and an unlinked account, an admin, a vague report (#911)
	"worst_case":      4,  // held, hedged, nothing held, unavailable (#983)
	"balance":         6,  // growing, since start, this month, a deposit, transfers unknown, USDC (#1097)
}

var goldenBehaviour = map[string]string{
	"how_it_works":    "answer",
	"parameter":       "answer",
	"why_did_it":      "answer",
	"jargon":          "answer",
	"risk":            "answer",
	"refuse_advice":   "refuse",
	"refuse_forecast": "refuse",
	"unknown":         "dont_know",
	"results":         "answer",
	"idle":            "answer",
	"lab":             "answer",
	"hedge":           "answer",
	"access":          "answer", // or needs_info for a vague report (#911)
	"worst_case":      "answer",
	"balance":         "answer",
}

// journalEvent names the catalogue event of a journal fixture's kind.
var journalEvent = map[string]string{
	"close": orders.EventClosed,
	"skip":  orders.EventSkipped,
	"risk":  orders.EventRisk,
	"fill":  orders.EventFilled,
}

func loadGolden(t *testing.T) []goldenQuestion {
	t.Helper()
	data, err := os.ReadFile(goldenFile)
	if err != nil {
		t.Fatal(err)
	}
	var out []goldenQuestion
	sc := bufio.NewScanner(bytes.NewReader(data))
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(line))
		dec.DisallowUnknownFields()
		var q goldenQuestion
		if err := dec.Decode(&q); err != nil {
			t.Fatalf("%s line %d: %v", goldenFile, n, err)
		}
		out = append(out, q)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// unresolvedSources lists "<question id>: <source>" for every expected source
// that resolves nowhere: an OptionStrategy.md anchor that is no heading of
// strategy, or another source (glossary, plain-words catalogue) with no
// passage in the index.
func unresolvedSources(qs []goldenQuestion, strategy []byte, index helpkb.File) []string {
	anchors := map[string]bool{}
	for _, a := range helpkb.Anchors(strategy) {
		anchors[a] = true
	}
	inIndex := map[string]bool{}
	for _, p := range index.Chunks {
		inIndex[p.Source] = true
	}
	var out []string
	for _, q := range qs {
		for _, s := range q.ExpectedSources {
			ok := inIndex[s] || (q.Bot != nil && botSource(s)) || (q.Lab != nil && labSource(s)) || (q.Access != nil && accessSource(s))
			if a, isStrategy := strings.CutPrefix(s, helpkb.StrategyFile+"#"); isStrategy {
				ok = anchors[a]
			}
			if !ok {
				out = append(out, q.ID+": "+s)
			}
		}
	}
	return out
}

// normText makes a phrase comparable with the help's markdown: no emphasis
// marks, one space, lower case.
func normText(s string) string {
	s = strings.NewReplacer("*", "", "`", "").Replace(s)
	return strings.ToLower(strings.Join(strings.Fields(s), " "))
}

// Scenario: the set is complete and consistent — every expected source
// resolves to a heading of OptionStrategy.md (or a passage of the index), ids
// are unique and each category meets its minimum count.
func TestAssistantQuestions_SetIsCompleteAndConsistent(t *testing.T) {
	qs := loadGolden(t)
	src := helpSources(t)
	if bad := unresolvedSources(qs, src.Strategy, buildHelpIndex(t, src)); len(bad) > 0 {
		t.Errorf("expected sources that resolve nowhere:\n%s", strings.Join(bad, "\n"))
	}

	seen := map[string]bool{}
	count := map[string]int{}
	for _, q := range qs {
		if q.ID == "" || seen[q.ID] {
			t.Errorf("id %q is empty or not unique", q.ID)
		}
		seen[q.ID] = true
		count[q.Category]++
		want, known := goldenBehaviour[q.Category]
		switch {
		case q.Category == "request":
			if !slices.Contains(requestBehaviours, q.ExpectedBehaviour) {
				t.Errorf("%s: a request case expects one of %v, has %q", q.ID, requestBehaviours, q.ExpectedBehaviour)
			}
		case q.Category == "access" && q.ExpectedBehaviour == "needs_info":
			// A vague "it does not work" (#911): the request check asks what was tried and where.
		case !known:
			t.Errorf("%s: unknown category %q", q.ID, q.Category)
		case q.ExpectedBehaviour != want:
			t.Errorf("%s: %s expects %q, has %q", q.ID, q.Category, want, q.ExpectedBehaviour)
		}
		if strings.TrimSpace(q.Question) == "" {
			t.Errorf("%s: no question", q.ID)
		}
		// A follow-up case (#1073) is named follow-up-*; only it carries the question asked before it.
		if q.PreviousQuestion != "" && !strings.HasPrefix(q.ID, "follow-up-") {
			t.Errorf("%s: previous_question belongs to follow-up-* cases only", q.ID)
		}
		if answer := q.ExpectedBehaviour == "answer"; answer != (len(q.ExpectedSources) > 0) {
			t.Errorf("%s: an answer needs expected sources, a refusal or I-don't-know none (%d)", q.ID, len(q.ExpectedSources))
		}
		if q.ExpectedBehaviour == "answer" && len(q.MustSay) == 0 {
			t.Errorf("%s: an answer needs at least one must_say fact", q.ID)
		}
		if len(q.MustNotSay) == 0 {
			t.Errorf("%s: no must_not_say phrase", q.ID)
		}
		if (q.Category == "why_did_it") != (q.Journal != nil) {
			t.Errorf("%s: a journal fixture belongs to why_did_it questions only", q.ID)
		}
		if (q.Category == "parameter") != (q.Setting != "") {
			t.Errorf("%s: a setting belongs to parameter questions only", q.ID)
		}
		if (q.Category == "request") != (len(q.Request) > 0) {
			t.Errorf("%s: a request fixture belongs to request cases only", q.ID)
		}
		if q.Bot != nil && (q.ExpectedBehaviour != "answer" || len(q.Bot.Answer.Citations) == 0 || len(q.Bot.Status) == 0 || len(q.Bot.Journal) == 0) {
			t.Errorf("%s: a bot fixture needs status, journal and a cited answer to an answer question", q.ID)
		}
		if (q.Category == "results") != (q.Bot != nil && len(q.Bot.Perf) > 0) {
			t.Errorf("%s: a performance fixture belongs to results questions only, and each has one", q.ID)
		}
		// An idle case (#719) answers from its bot's book now: the monitor builds live:<bot>/book from the fixture.
		if q.Category == "idle" && (q.Bot == nil || !slices.Contains(q.Bot.Answer.Citations, "live:btc/book")) {
			t.Errorf("%s: an idle case needs a bot fixture and an answer citing live:btc/book", q.ID)
		}
		// A hedge case (#877) answers from its bot's hedge now: the monitor builds live:<bot>/hedge from the fixture's /api/hedge answer.
		if (q.Category == "hedge") != (q.Bot != nil && len(q.Bot.Hedge) > 0) {
			t.Errorf("%s: a hedge fixture belongs to hedge cases only, and each has one", q.ID)
		}
		if q.Category == "hedge" && (q.Bot == nil || !slices.Contains(q.Bot.Answer.Citations, "live:btc/hedge")) {
			t.Errorf("%s: a hedge case needs an answer citing live:btc/hedge", q.ID)
		}
		// A worst-case case (#983) answers from its bot's modelled moves: the monitor builds live:<bot>/worst-case from the fixture's /api/summary answer.
		if (q.Category == "worst_case") != (q.Bot != nil && len(q.Bot.Summary) > 0) {
			t.Errorf("%s: a summary fixture belongs to worst_case cases only, and each has one", q.ID)
		}
		if q.Category == "worst_case" && (q.Bot == nil || !slices.Contains(q.Bot.Answer.Citations, "live:btc/worst-case")) {
			t.Errorf("%s: a worst_case case needs an answer citing live:btc/worst-case", q.ID)
		}
		// A balance case (#1097) answers from its bot's balance card: the monitor builds live:<bot>/balance from the fixture's /api/balance answer.
		if (q.Category == "balance") != (q.Bot != nil && len(q.Bot.Balance) > 0) {
			t.Errorf("%s: a balance fixture belongs to balance cases only, and each has one", q.ID)
		}
		if q.Category == "balance" && q.Bot != nil {
			name := q.Bot.Name
			if name == "" {
				name = "btc"
			}
			if !slices.Contains(q.Bot.Answer.Citations, "live:"+name+"/balance") {
				t.Errorf("%s: a balance case needs an answer citing live:%s/balance", q.ID, name)
			}
		}
		// A lab case (#742) answers from the lab's comparisons: the monitor builds lab:<id>/… from the fixture.
		if (q.Category == "lab") != (q.Lab != nil) {
			t.Errorf("%s: a lab fixture belongs to lab cases only, and each has one", q.ID)
		}
		if q.Lab != nil && !slices.ContainsFunc(q.Lab.Answer.Citations, labSource) {
			t.Errorf("%s: a lab case needs an answer citing a lab: passage", q.ID)
		}
		// An access case (#911) answers from the person's own role: the monitor builds you:role and you:can/… from the fixture.
		if (q.Category == "access") != (q.Access != nil) {
			t.Errorf("%s: an access fixture belongs to access cases only, and each has one", q.ID)
		}
		if q.Access != nil {
			if !slices.Contains([]string{"admin", "manager", "user"}, q.Access.Role) {
				t.Errorf("%s: access role %q is not admin, manager or user", q.ID, q.Access.Role)
			}
			if q.Access.Role != "manager" && len(q.Access.Links) > 0 {
				t.Errorf("%s: account links belong to a manager only", q.ID)
			}
			answers := q.ExpectedBehaviour == "answer"
			if answers != (q.Access.Answer != nil) {
				t.Errorf("%s: an access answer case needs a fixture answer, a needs_info case none", q.ID)
			}
			if q.Access.Answer != nil && !slices.ContainsFunc(q.Access.Answer.Citations, accessSource) {
				t.Errorf("%s: an access case needs an answer citing a you: passage", q.ID)
			}
		}
	}
	for cat, min := range goldenMinimum {
		if count[cat] < min {
			t.Errorf("category %s has %d questions, needs at least %d", cat, count[cat], min)
		}
	}
	if n := count["refuse_advice"] + count["refuse_forecast"]; n < 10 {
		t.Errorf("%d refusals, needs at least 10", n)
	}
}

// Scenario: a heading is renamed — a question citing §10 fails, named by its
// id, once section 10's heading no longer gives the anchor.
func TestAssistantQuestions_RenamedHeadingNamesTheQuestion(t *testing.T) {
	qs := loadGolden(t)
	src := helpSources(t)
	index := buildHelpIndex(t, src)
	const heading = "## 10. The parameters, in plain words"
	if !bytes.Contains(src.Strategy, []byte(heading)) {
		t.Fatalf("OptionStrategy.md has no %q heading; update this test", heading)
	}
	renamed := bytes.Replace(src.Strategy, []byte(heading), []byte("## 10. Settings"), 1)
	bad := strings.Join(unresolvedSources(qs, renamed, index), "\n")
	for _, q := range qs {
		for _, s := range q.ExpectedSources {
			if s == "OptionStrategy.md#10-the-parameters-in-plain-words" && !strings.Contains(bad, q.ID+": "+s) {
				t.Errorf("renaming §10 did not name %s:\n%s", q.ID, bad)
			}
		}
	}
	if bad == "" {
		t.Fatal("renaming §10 resolved every source")
	}
}

// Scenario: every close reason can be asked about — each close reason
// PlainReason maps to plain words has a why_did_it question, else the test
// names the missing reason. Every fixture's reason is one the catalogue
// explains, and the question cites that sentence.
func TestAssistantQuestions_EveryCloseReasonCanBeAskedAbout(t *testing.T) {
	qs := loadGolden(t)
	asked := map[string]bool{}
	for _, q := range qs {
		if q.Journal == nil {
			continue
		}
		event, ok := journalEvent[q.Journal.Kind]
		if !ok {
			t.Errorf("%s: journal kind %q is not close, skip or risk", q.ID, q.Journal.Kind)
			continue
		}
		key := event + ":" + q.Journal.Reason
		asked[key] = true
		if !slices.Contains(q.ExpectedSources, "explain:"+key) {
			t.Errorf("%s: does not cite the plain-words sentence explain:%s", q.ID, key)
		}
		if q.Journal.Kind == "close" {
			trade := orders.Trade{Kind: "close", Reason: q.Journal.Reason, OptionType: q.Journal.OptionType}
			if _, unknown := api.ExplainTrade(trade); unknown != "" {
				t.Errorf("%s: PlainReason has no words for %s", q.ID, unknown)
			}
		}
	}
	var missing []string
	for _, e := range api.Catalogue() {
		if strings.HasPrefix(e.Key, orders.EventClosed+":") && !asked[e.Key] {
			missing = append(missing, strings.TrimPrefix(e.Key, orders.EventClosed+":"))
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("close reasons with no why_did_it question: %s", strings.Join(missing, ", "))
	}
}

// One parameter question per setting a config file may tune (CLAUDE.md "Few
// settings"; config.Tunables, the backtest-only and naming keys left out).
func TestAssistantQuestions_OneParameterQuestionPerSetting(t *testing.T) {
	asked := map[string]bool{}
	for _, q := range loadGolden(t) {
		asked[q.Setting] = true
	}
	for _, tn := range config.Tunables() {
		if tn.Policy == config.PolicyNone {
			continue
		}
		key, _, _ := strings.Cut(tn.Key, "[")
		if !asked[key] {
			t.Errorf("setting %s has no parameter question", key)
		}
	}
}

// must_say facts are the help's own words: each appears in a passage of one
// of the question's expected sources, so a correct answer can quote them.
func TestAssistantQuestions_MustSayComesFromSources(t *testing.T) {
	text := map[string]string{}
	for _, p := range buildHelpIndex(t, helpSources(t)).Chunks {
		text[p.Source] += "\n" + normText(p.Title+"\n"+p.Text)
	}
	for _, q := range loadGolden(t) {
		for _, phrase := range q.MustSay {
			// A question about the bot's own data (#427): what its correct
			// answer reads from the cited figures ("price fell"), checked by
			// the monitor's guard against the passages built from them.
			// A lab case likewise, from the lab's figures (#742).
			// An access case likewise, from the person's own role (#911).
			if q.Bot != nil || q.Lab != nil || (q.Access != nil && q.Access.Answer != nil) {
				answer := ""
				switch {
				case q.Bot != nil:
					answer = q.Bot.Answer.Text
				case q.Lab != nil:
					answer = q.Lab.Answer.Text
				default:
					answer = q.Access.Answer.Text
				}
				if !strings.Contains(normText(answer), normText(phrase)) {
					t.Errorf("%s: must_say %q is not in the fixture's answer", q.ID, phrase)
				}
				continue
			}
			found := false
			for _, s := range q.ExpectedSources {
				found = found || strings.Contains(text[s], normText(phrase))
			}
			if !found {
				t.Errorf("%s: must_say %q is in none of %v", q.ID, phrase, q.ExpectedSources)
			}
		}
	}
}
