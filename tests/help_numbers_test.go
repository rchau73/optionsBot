package tests

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"optionsbot/internal/config"
)

// Numbers in the help cannot go stale (#981, epic E11): every number in the
// glossary, the tips, the video captions, the empty states, the confirm notes
// and the monitor guide has a line in testdata/help_numbers.json saying where
// it comes from, and the test fails when that source no longer says it.
//
// A manifest line is ["a quote of the text", "source", …]: one source for each
// number of the quote, in order. The quote must stay in the entry, and every
// number of the entry must be inside exactly one quote. A source is
//
//	config:<Field.path>   the effective setting of config_btc.yaml and config_eth.yaml (equal in both)
//	btc:<Field.path>      one coin's setting; when the two differ the entry must give both and name both coins
//	eth:<Field.path>
//	code:<file>#<Name>    a Go or JS constant (name = number, or a product of numbers and time units)
//	match:<file>#<regexp> the number the regexp's group captures, for a value not
//	                      written "Name = number" (no spaces in it: use \s)
//	example:<reason>      an illustrative figure or a definition, with why
//
// Every source but example takes steps after a space: "*100" for a fraction
// shown in %, "/time.Minute" for a duration shown in minutes, "-1".
//
// Only figures written in digits are checked: a value spelled in words
// ("twelve weeks") is not seen.

const helpNumbersManifest = "tests/testdata/help_numbers.json"

// numberedTexts is file → entry → text.
type numberedTexts map[string]map[string]string

// numberManifest is file → entry → lines ([quote, source, …]).
type numberManifest map[string]map[string][][]string

// numberSources is what a source can quote.
type numberSources struct {
	btc, eth *config.Config
	read     func(path string) (string, error)
}

var helpNumber = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

// numberSpans finds the numbers of a text; digits glued to a letter belong to
// a name (SMA9, Q2), not to a figure.
func numberSpans(text string) [][]int {
	var out [][]int
	for _, s := range helpNumber.FindAllStringIndex(text, -1) {
		if s[0] > 0 {
			if c := text[s[0]-1] | 0x20; c >= 'a' && c <= 'z' {
				continue
			}
		}
		out = append(out, s)
	}
	return out
}

func loadNumberedTexts(t *testing.T) numberedTexts {
	t.Helper()
	out := numberedTexts{}
	jsonEntries := func(file string, fields ...string) {
		var m map[string]map[string]any
		if err := json.Unmarshal(readRepoFile(t, file), &m); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		out[file] = map[string]string{}
		for key, e := range m {
			for _, f := range fields {
				if s, ok := e[f].(string); ok {
					out[file][key+"."+f] = s
				}
			}
		}
	}
	jsonEntries("frontend/content/glossary.json", "short", "long", "risk_income")
	// The monitor serves copies of tips.json and videos.json; the jest route
	// tests fail on a stale copy, so the originals are checked here.
	jsonEntries("docs/product/education/tips.json", "meaning", "unit", "raise_risk", "raise_income", "policy_note")
	jsonEntries("docs/product/education/videos.json", "title", "task")
	jsonEntries("frontend/content/empty-states.json", "empty", "loading", "stale", "error")
	jsonEntries("frontend/content/confirm-notes.json", "does", "risks", "follows", "follows_last_leg", "dry_run")
	for _, v := range loadVideos(t) {
		out[v.Captions] = map[string]string{"captions": strings.Join(captionText(string(readRepoFile(t, v.Captions))), "\n")}
	}
	out["frontend/content/monitor-guide.md"] = guideSectionTexts(string(readRepoFile(t, "frontend/content/monitor-guide.md")))
	return out
}

// guideSectionTexts splits the guide at its "## " headings, without the
// <!-- guide: … --> markers.
func guideSectionTexts(md string) map[string]string {
	out := map[string]string{}
	section := "intro"
	for _, line := range strings.Split(md, "\n") {
		switch {
		case strings.HasPrefix(line, "## "):
			section = strings.TrimPrefix(line, "## ")
		case strings.HasPrefix(line, "<!--"):
		default:
			out[section] += line + "\n"
		}
	}
	return out
}

func loadNumberSources(t *testing.T) numberSources {
	t.Helper()
	t.Setenv("DERIBIT_ENV", "testnet")
	load := func(coin string) *config.Config {
		cfg, err := loadWithDummyCreds(t, filepath.Join("..", "config_"+coin+".yaml"))
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	return numberSources{btc: load("btc"), eth: load("eth"), read: func(path string) (string, error) {
		return string(readRepoFile(t, path)), nil
	}}
}

// configNumber reads a dotted path ("IVMarginBands.0.max_im_pct") of a config.
func configNumber(cfg *config.Config, path string) (float64, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return 0, err
	}
	var node any
	if err := json.Unmarshal(raw, &node); err != nil {
		return 0, err
	}
	for _, part := range strings.Split(path, ".") {
		switch n := node.(type) {
		case map[string]any:
			node = n[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(n) {
				return 0, fmt.Errorf("no setting %q", path)
			}
			node = n[i]
		default:
			node = nil
		}
	}
	v, ok := node.(float64)
	if !ok {
		return 0, fmt.Errorf("no number at setting %q", path)
	}
	return v, nil
}

// codeUnits are the factors a constant's expression may use, in seconds for
// the Go durations.
var codeUnits = map[string]float64{"time.Millisecond": 0.001, "time.Second": 1, "time.Minute": 60, "time.Hour": 3600}

// A factor may name another constant, which resolve reads.
func codeProduct(expr string, resolve func(string) (float64, error)) (float64, error) {
	v := 1.0
	for _, f := range strings.Split(expr, "*") {
		f = strings.TrimSpace(f)
		if u, ok := codeUnits[f]; ok {
			v *= u
			continue
		}
		n, err := strconv.ParseFloat(strings.ReplaceAll(f, "_", ""), 64)
		if err != nil && resolve != nil {
			n, err = resolve(f)
		}
		if err != nil {
			return 0, fmt.Errorf("cannot read %q as a number", f)
		}
		v *= n
	}
	return v, nil
}

// codeNumber reads "file#Name": the first "Name = expression" of the file.
func (s numberSources) codeNumber(ref string) (float64, error) {
	file, name, ok := strings.Cut(ref, "#")
	if !ok {
		return 0, fmt.Errorf("code source %q is not file#Name", ref)
	}
	src, err := s.read(file)
	if err != nil {
		return 0, err
	}
	re := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `(?:[ \t]+[\w.]+)?[ \t]*(?::=|=|:)[ \t]*([0-9][^\n;,/}]*|time\.\w+)`)
	m := re.FindStringSubmatch(src)
	if m == nil {
		return 0, fmt.Errorf("%s has no constant %s with a number", file, name)
	}
	return codeProduct(m[1], func(other string) (float64, error) {
		if other == name {
			return 0, fmt.Errorf("%s names itself", name)
		}
		return s.codeNumber(file + "#" + other)
	})
}

// matchNumber reads "file#regexp": the number its first group captures.
func (s numberSources) matchNumber(ref string) (float64, error) {
	file, pattern, ok := strings.Cut(ref, "#")
	if !ok {
		return 0, fmt.Errorf("match source %q is not file#regexp", ref)
	}
	re, err := regexp.Compile(pattern)
	if err != nil || re.NumSubexp() != 1 {
		return 0, fmt.Errorf("match source %q needs a regexp with one group", ref)
	}
	src, err := s.read(file)
	if err != nil {
		return 0, err
	}
	m := re.FindStringSubmatch(src)
	if m == nil {
		return 0, fmt.Errorf("%s no longer matches %q", file, pattern)
	}
	return codeProduct(strings.ReplaceAll(m[1], ",", ""), nil)
}

// current is the value a source says now.
func (s numberSources) current(source string) (float64, error) {
	kind, rest, _ := strings.Cut(source, ":")
	steps := strings.Fields(rest)
	if len(steps) == 0 {
		return 0, fmt.Errorf("source %q names nothing", source)
	}
	var v float64
	var err error
	switch kind {
	case "btc":
		v, err = configNumber(s.btc, steps[0])
	case "eth":
		v, err = configNumber(s.eth, steps[0])
	case "config":
		var eth float64
		if v, err = configNumber(s.btc, steps[0]); err == nil {
			eth, err = configNumber(s.eth, steps[0])
		}
		if err == nil && eth != v {
			err = fmt.Errorf("%s is %v for BTC and %v for ETH: the sentence must name both (btc: and eth: sources)", steps[0], v, eth)
		}
	case "code":
		v, err = s.codeNumber(steps[0])
	case "match":
		v, err = s.matchNumber(steps[0])
	default:
		err = fmt.Errorf("unknown source kind %q", source)
	}
	if err != nil {
		return 0, err
	}
	for _, step := range steps[1:] {
		k, err := codeProduct(step[1:], nil)
		switch {
		case err != nil:
			return 0, err
		case step[0] == '*':
			v *= k
		case step[0] == '/':
			v /= k
		case step[0] == '+':
			v += k
		case step[0] == '-':
			v -= k
		default:
			return 0, fmt.Errorf("source %q: a step starts with *, /, + or -", source)
		}
	}
	return v, nil
}

// checkSource returns what is wrong with a stated number, or "".
func (s numberSources) checkSource(stated, source string) string {
	if reason, ok := strings.CutPrefix(source, "example:"); ok {
		if strings.TrimSpace(reason) == "" {
			return "is marked an example with no reason"
		}
		return ""
	}
	now, err := s.current(source)
	if err != nil {
		return "cannot be checked: " + err.Error()
	}
	n, err := strconv.ParseFloat(strings.ReplaceAll(stated, ",", ""), 64)
	if err != nil {
		return "is not a number the test can read"
	}
	if math.Abs(n-now) > 1e-9 {
		return fmt.Sprintf("is stale: %s is now %s", source, strconv.FormatFloat(math.Round(now*1e9)/1e9, 'f', -1, 64))
	}
	return ""
}

// coinProblems: where BTC and ETH differ, an entry quoting one coin's value
// must quote the other's too and name both coins.
func (s numberSources) coinProblems(owner, text string, sources []string) []string {
	used := map[string]bool{}
	for _, src := range sources {
		used[src] = true
	}
	var out []string
	for src := range used {
		kind, rest, _ := strings.Cut(src, ":")
		if kind != "btc" && kind != "eth" {
			continue
		}
		other := map[string]string{"btc": "eth", "eth": "btc"}[kind]
		here, err1 := s.current(src)
		there, err2 := s.current(other + ":" + rest)
		if err1 != nil || err2 != nil || here == there {
			continue
		}
		if !used[other+":"+rest] || !strings.Contains(text, "BTC") || !strings.Contains(text, "ETH") {
			out = append(out, fmt.Sprintf("%s: %s differs between BTC and ETH, so the sentence must name both coins with both values", owner, rest))
		}
	}
	return out
}

// helpEntryProblems checks one entry's text against its manifest lines.
func helpEntryProblems(owner, text string, lines [][]string, s numberSources) []string {
	var out, sources []string
	spans := numberSpans(text)
	covered := make([]int, len(spans))
	for _, line := range lines {
		if len(line) < 2 {
			out = append(out, fmt.Sprintf("%s: manifest line %q needs a quote and a source", owner, line))
			continue
		}
		quote, from := line[0], line[1:]
		found := false
		for at := 0; ; {
			i := strings.Index(text[at:], quote)
			if i < 0 || quote == "" {
				break
			}
			start, end := at+i, at+i+len(quote)
			at = start + 1
			var inside []int
			for k, sp := range spans {
				if sp[0] >= start && sp[1] <= end {
					inside = append(inside, k)
				}
			}
			found = true
			if len(inside) != len(from) {
				out = append(out, fmt.Sprintf("%s: quote %q has %d numbers and %d sources", owner, quote, len(inside), len(from)))
				break
			}
			for j, k := range inside {
				covered[k]++
				stated := text[spans[k][0]:spans[k][1]]
				if p := s.checkSource(stated, from[j]); p != "" {
					out = append(out, fmt.Sprintf("%s: number %s (in %q) %s", owner, stated, quote, p))
				}
				sources = append(sources, from[j])
			}
		}
		if !found {
			out = append(out, fmt.Sprintf("%s: manifest line %q is no longer in the text (remove or update it)", owner, quote))
		}
	}
	for k, sp := range spans {
		context := strings.ReplaceAll(text[max(0, sp[0]-40):min(len(text), sp[1]+25)], "\n", " ")
		switch {
		case covered[k] == 0:
			out = append(out, fmt.Sprintf("%s: number %s has no manifest line (…%s…)", owner, text[sp[0]:sp[1]], context))
		case covered[k] > 1:
			out = append(out, fmt.Sprintf("%s: number %s is in two manifest lines (…%s…)", owner, text[sp[0]:sp[1]], context))
		}
	}
	return append(out, s.coinProblems(owner, text, sources)...)
}

// helpNumberProblems lists every problem, each naming the file and the entry.
func helpNumberProblems(texts numberedTexts, manifest numberManifest, s numberSources) []string {
	var out []string
	for file, entries := range texts {
		for entry, text := range entries {
			out = append(out, helpEntryProblems(file+" ["+entry+"]", text, manifest[file][entry], s)...)
		}
	}
	for file, entries := range manifest {
		for entry := range entries {
			if _, ok := texts[file][entry]; !ok {
				out = append(out, file+" ["+entry+"]: the manifest names an entry that is not in the help")
			}
		}
	}
	sort.Strings(out)
	return out
}

func loadNumberManifest(t *testing.T) numberManifest {
	t.Helper()
	var m numberManifest
	if err := json.Unmarshal(readRepoFile(t, helpNumbersManifest), &m); err != nil {
		t.Fatalf("%s: %v", helpNumbersManifest, err)
	}
	return m
}

// Every number in the help is tied to a source or marked an example.
func TestHelpNumbers_EveryNumberMatchesItsSource(t *testing.T) {
	if problems := helpNumberProblems(loadNumberedTexts(t), loadNumberManifest(t), loadNumberSources(t)); len(problems) > 0 {
		t.Errorf("%d help numbers are wrong or untied (%s):\n%s", len(problems), helpNumbersManifest, strings.Join(problems, "\n"))
	}
}

// A frontend constant the help quotes must run the Go tests when it changes:
// CI picks a PR's suites from checkfail.py's GO_READS.
func TestHelpNumbers_AQuotedFrontendFileRunsThisTest(t *testing.T) {
	_, rest, _ := strings.Cut(string(readRepoFile(t, "scripts/agents/checkfail.py")), "GO_READS = (")
	list, _, ok := strings.Cut(rest, "\n)")
	if !ok {
		t.Fatal("GO_READS not found in checkfail.py")
	}
	var reads []string
	for _, m := range regexp.MustCompile(`"([^"]+)"`).FindAllStringSubmatch(list, -1) {
		reads = append(reads, m[1])
	}
	for _, entries := range loadNumberManifest(t) {
		for _, lines := range entries {
			for _, line := range lines {
				for _, source := range line[1:] {
					kind, ref, _ := strings.Cut(source, ":")
					file, _, _ := strings.Cut(ref, "#")
					if (kind != "code" && kind != "match") || !strings.HasPrefix(file, "frontend/") {
						continue
					}
					listed := slices.ContainsFunc(reads, func(r string) bool {
						return r == file || (strings.HasSuffix(r, "/") && strings.HasPrefix(file, r))
					})
					if !listed {
						t.Errorf("%s is quoted by the help but is not in GO_READS (scripts/agents/checkfail.py)", file)
					}
				}
			}
		}
	}
}

// The manifest keeps files and entries in alphabetical order (#465), one line
// of the file each, so two PRs rarely touch the same place.
func TestHelpNumbers_ManifestIsInAlphabeticalOrder(t *testing.T) {
	var files, entries []string
	for _, line := range strings.Split(string(readRepoFile(t, helpNumbersManifest)), "\n") {
		if m := regexp.MustCompile(`^  "(.+)": \{`).FindStringSubmatch(line); m != nil {
			if !sort.StringsAreSorted(entries) {
				t.Errorf("entries must be alphabetical before %q: %q", m[1], entries)
			}
			files, entries = append(files, m[1]), nil
		} else if m := regexp.MustCompile(`^    "(.+?)": \[`).FindStringSubmatch(line); m != nil {
			entries = append(entries, m[1])
		}
	}
	if !sort.StringsAreSorted(entries) {
		t.Errorf("entries must be alphabetical: %q", entries)
	}
	if len(files) == 0 || !sort.StringsAreSorted(files) {
		t.Errorf("files must be alphabetical: %q", files)
	}
}

// Scenario: a setting changes and the help does not.
func TestHelpNumbers_ASettingChangesAndTheHelpDoesNot(t *testing.T) {
	texts, manifest, sources := loadNumberedTexts(t), loadNumberManifest(t), loadNumberSources(t)
	btc, eth := *sources.btc, *sources.eth
	btc.DeltaExitThreshold, eth.DeltaExitThreshold = 0.35, 0.35
	sources.btc, sources.eth = &btc, &eth
	got := strings.Join(helpNumberProblems(texts, manifest, sources), "\n")
	for _, want := range []string{"frontend/content/glossary.json [delta exit.short]", "number 0.30", "config:DeltaExitThreshold is now 0.35"} {
		if !strings.Contains(got, want) {
			t.Errorf("want a problem containing %q, got:\n%s", want, got)
		}
	}
}

// Scenarios: a new number in a tip; an illustrative figure — and the ways a
// manifest line can be wrong.
func TestHelpNumbers_FailuresNameTheCulprit(t *testing.T) {
	btc := &config.Config{DeltaExitThreshold: 0.3, RolloutDTE: 15, MaxMMPct: 35}
	eth := &config.Config{DeltaExitThreshold: 0.3, RolloutDTE: 20, MaxMMPct: 35}
	sources := numberSources{btc: btc, eth: eth, read: func(string) (string, error) {
		return "const (\n\tStaleAfter = 5 * time.Minute\n\tcap time.Duration = 90 * time.Second\n)\nexport const TTL_MS = 30 * 60 * 1000;\n", nil
	}}
	exit := []string{"at 0.30", "config:DeltaExitThreshold"}
	cases := []struct {
		name, text string
		lines      [][]string
		want       string // "" = passes
	}{
		{"a new number in a tip", "Closes at 0.30 after 7 days.", [][]string{exit}, "meaning]: number 7 has no manifest line"},
		{"an illustrative figure", "With DVOL 50 a day is small.", [][]string{{"DVOL 50", "example:an illustration"}}, ""},
		{"an example with no reason", "With DVOL 50.", [][]string{{"DVOL 50", "example: "}}, "no reason"},
		{"a setting that matches", "Closes at 0.30.", [][]string{exit}, ""},
		{"the number left the text", "Closes early.", [][]string{exit}, `"at 0.30" is no longer in the text`},
		{"digits in a name are not figures", "SMA9 and Q2.", nil, ""},
		{"a fraction shown in percent", "At 30 % delta.", [][]string{{"At 30 %", "config:DeltaExitThreshold *100"}}, ""},
		{"thousands separator", "Up to 1,000 lines.", [][]string{{"1,000", "example:a size"}}, ""},
		{"coins differ, one source", "Rolls at 15 days.", [][]string{{"at 15", "config:RolloutDTE"}}, "15 for BTC and 20 for ETH"},
		{"coins differ, one coin named", "BTC rolls at 15 days.", [][]string{{"at 15", "btc:RolloutDTE"}}, "must name both coins"},
		{"coins differ, both named", "BTC rolls at 15 days, ETH at 20.", [][]string{{"at 15", "btc:RolloutDTE"}, {"at 20", "eth:RolloutDTE"}}, ""},
		{"go duration", "Over 5 minutes old.", [][]string{{"5 minutes", "code:x.go#StaleAfter /time.Minute"}}, ""},
		{"typed go duration", "Waits 90 s.", [][]string{{"90 s", "code:x.go#cap /time.Second"}}, ""},
		{"js constant", "Valid for 30 minutes.", [][]string{{"30 minutes", "code:x.js#TTL_MS /60000"}}, ""},
		{"stale constant", "Over 6 minutes old.", [][]string{{"6 minutes", "code:x.go#StaleAfter /time.Minute"}}, "is now 5"},
		{"a captured value, less one", "Up to 29.", [][]string{{"29", `match:x.js#TTL_MS\s=\s(\d+) -1`}}, ""},
		{"a pattern that no longer matches", "6 of them.", [][]string{{"6", `match:x.js#GONE=(\d+)`}}, "no longer matches"},
		{"missing constant", "6 of them.", [][]string{{"6", "code:x.go#Gone"}}, "no constant Gone"},
		{"missing setting", "6 of them.", [][]string{{"6", "config:Nope"}}, `no number at setting "Nope"`},
		{"unknown kind", "6 of them.", [][]string{{"6", "guess:six"}}, "unknown source kind"},
		{"too few sources", "6 or 7.", [][]string{{"6 or 7", "example:a pair"}}, "2 numbers and 1 sources"},
		{"covered twice", "6.", [][]string{{"6", "example:a"}, {"6.", "example:b"}}, "in two manifest lines"},
	}
	for _, c := range cases {
		texts := numberedTexts{"tips.json": {"k.meaning": c.text}}
		got := strings.Join(helpNumberProblems(texts, numberManifest{"tips.json": {"k.meaning": c.lines}}, sources), "\n")
		if c.want == "" && got != "" || c.want != "" && (!strings.Contains(got, c.want) || !strings.Contains(got, "tips.json [k.meaning]")) {
			t.Errorf("%s: want %q, got:\n%s", c.name, c.want, got)
		}
	}
	got := helpNumberProblems(numberedTexts{}, numberManifest{"tips.json": {"gone.meaning": {exit}}}, sources)
	if len(got) != 1 || !strings.Contains(got[0], "not in the help") {
		t.Errorf("a manifest entry with no text must be named, got %v", got)
	}
}
