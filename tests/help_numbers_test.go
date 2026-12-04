package tests

import (
	"encoding/json"
	"errors"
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
//	config:<Field.path>   the effective setting of config_btc.yaml and config_eth.yaml (equal in both);
//	                      "*" in a path is every element, which must all be equal
//	btc:<Field.path>      one coin's setting; when the two differ the entry must give both and name both coins
//	eth:<Field.path>
//	code:<file>#<Name>    a Go or JS constant (name = number, a product of numbers and time units,
//	                      or another constant: of the same file, or of its Go package)
//	match:<file>#<regexp> the number the regexp's group captures, for a value not
//	                      written "Name = number" (no spaces in it: use \s)
//	min:<file>#<regexp>   the smallest of every number the group captures; max: the largest
//	example:<reason>      an illustrative figure or a definition, with why
//
// code:, match:, min: and max: read a file without its comment lines: a comment
// is never a source. Quote the code that applies the value, not a copy of it for
// display; where several places apply or show it, name them all.
//
// A number that claims several values (two coins, every slot) names every
// source, joined by " | ": each must equal it.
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
	siblings func(path string) []string // the other files of a Go file's package
}

// sourceSeparator joins the sources one stated number must all equal.
const sourceSeparator = " | "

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
	}, siblings: func(path string) []string {
		names, err := filepath.Glob(filepath.Join("..", filepath.Dir(path), "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, name := range names {
			sibling := filepath.ToSlash(filepath.Join(filepath.Dir(path), filepath.Base(name)))
			if sibling != path && !strings.HasSuffix(sibling, "_test.go") {
				out = append(out, sibling)
			}
		}
		return out
	}}
}

// configNumber reads a dotted path ("IVMarginBands.0.max_im_pct") of a config;
// "*" takes every element of a list, and they must all be equal.
func configNumber(cfg *config.Config, path string) (float64, error) {
	raw, err := json.Marshal(cfg)
	if err != nil {
		return 0, err
	}
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return 0, err
	}
	nodes := []any{root}
	for _, part := range strings.Split(path, ".") {
		var next []any
		for _, node := range nodes {
			switch n := node.(type) {
			case map[string]any:
				next = append(next, n[part])
			case []any:
				if part == "*" {
					next = append(next, n...)
				} else if i, err := strconv.Atoi(part); err == nil && i >= 0 && i < len(n) {
					next = append(next, n[i])
				} else {
					return 0, fmt.Errorf("no setting %q", path)
				}
			default:
				next = append(next, nil)
			}
		}
		nodes = next
	}
	var values []float64
	for _, node := range nodes {
		v, ok := node.(float64)
		if !ok {
			return 0, fmt.Errorf("no number at setting %q", path)
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return 0, fmt.Errorf("no number at setting %q", path)
	}
	if slices.Min(values) != slices.Max(values) {
		return 0, fmt.Errorf("the settings at %q differ: %v", path, values)
	}
	return values[0], nil
}

// source reads a file without the lines that are only comment.
func (s numberSources) source(file string) (string, error) {
	src, err := s.read(file)
	if err != nil {
		return "", err
	}
	return withoutComments(file, src), nil
}

// withoutComments drops whole-line comments: "//" and "/* … */" blocks in Go and
// JavaScript, "#" in shell, YAML and Python. Other files are left as they are.
func withoutComments(file, src string) string {
	var line string
	switch filepath.Ext(file) {
	case ".go", ".js", ".jsx", ".mjs":
		line = "//"
	case ".sh", ".yaml", ".yml", ".py":
		line = "#"
	default:
		return src
	}
	var out []string
	inBlock := false
	for _, l := range strings.Split(src, "\n") {
		t := strings.TrimSpace(l)
		switch {
		case inBlock:
			inBlock = !strings.Contains(t, "*/")
		case line == "//" && strings.HasPrefix(t, "/*"):
			inBlock = !strings.Contains(t[2:], "*/")
		case !strings.HasPrefix(t, line):
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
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
			return 0, fmt.Errorf("cannot read %q as a number: %w", f, err)
		}
		v *= n
	}
	return v, nil
}

var errNoConstant = errors.New("no such constant with a number")

// codeNumber reads "file#Name": the first "Name = expression" of the file.
func (s numberSources) codeNumber(ref string) (float64, error) {
	file, name, ok := strings.Cut(ref, "#")
	if !ok {
		return 0, fmt.Errorf("code source %q is not file#Name", ref)
	}
	return s.constant(file, name, map[string]bool{})
}

// constant reads one constant of a file; seen stops names that go in a circle.
func (s numberSources) constant(file, name string, seen map[string]bool) (float64, error) {
	if seen[name] {
		return 0, fmt.Errorf("%s: %s names itself", file, name)
	}
	seen[name] = true
	defer delete(seen, name)
	src, err := s.source(file)
	if err != nil {
		return 0, err
	}
	quoted := regexp.QuoteMeta(name)
	m := regexp.MustCompile(`\b` + quoted + `(?:[ \t]+[\w.]+)?[ \t]*(?::=|=|:)[ \t]*([0-9][^\n;,/}]*|time\.\w+)`).FindStringSubmatch(src)
	if m == nil { // "Name = OtherName"
		m = regexp.MustCompile(`(?m)\b` + quoted + `[ \t]*=[ \t]*([A-Za-z_]\w*)[ \t]*;?[ \t]*(?://.*)?$`).FindStringSubmatch(src)
	}
	if m == nil {
		return 0, fmt.Errorf("%w: %s has no constant %s", errNoConstant, file, name)
	}
	return codeProduct(m[1], func(other string) (float64, error) {
		v, err := s.constant(file, other, seen)
		if !errors.Is(err, errNoConstant) || s.siblings == nil || !strings.HasSuffix(file, ".go") {
			return v, err
		}
		for _, sibling := range s.siblings(file) {
			if v, e := s.constant(sibling, other, seen); !errors.Is(e, errNoConstant) {
				return v, e
			}
		}
		return 0, err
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
	src, err := s.source(file)
	if err != nil {
		return 0, err
	}
	m := re.FindStringSubmatch(src)
	if m == nil {
		return 0, fmt.Errorf("%s no longer matches %q", file, pattern)
	}
	return codeProduct(strings.ReplaceAll(m[1], ",", ""), nil)
}

// rangeNumber is the smallest ("min") or largest ("max") of every number the
// group of "file#regexp" captures.
func (s numberSources) rangeNumber(kind, ref string) (float64, error) {
	file, pattern, ok := strings.Cut(ref, "#")
	if !ok {
		return 0, fmt.Errorf("%s source %q is not file#regexp", kind, ref)
	}
	re, err := regexp.Compile(pattern)
	if err != nil || re.NumSubexp() != 1 {
		return 0, fmt.Errorf("%s source %q needs a regexp with one group", kind, ref)
	}
	src, err := s.source(file)
	if err != nil {
		return 0, err
	}
	var values []float64
	for _, m := range re.FindAllStringSubmatch(src, -1) {
		v, err := codeProduct(strings.ReplaceAll(m[1], ",", ""), nil)
		if err != nil {
			return 0, err
		}
		values = append(values, v)
	}
	if len(values) == 0 {
		return 0, fmt.Errorf("%s no longer matches %q", file, pattern)
	}
	if kind == "min" {
		return slices.Min(values), nil
	}
	return slices.Max(values), nil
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
	case "min", "max":
		v, err = s.rangeNumber(kind, steps[0])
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

// checkSource returns what is wrong with a stated number, or "": it must equal
// every source joined into this one.
func (s numberSources) checkSource(stated, joined string) string {
	for _, source := range strings.Split(joined, sourceSeparator) {
		if p := s.checkOne(stated, source); p != "" {
			return p
		}
	}
	return ""
}

func (s numberSources) checkOne(stated, source string) string {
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
				sources = append(sources, strings.Split(from[j], sourceSeparator)...)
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
				for _, source := range strings.Split(strings.Join(line[1:], sourceSeparator), sourceSeparator) {
					kind, ref, _ := strings.Cut(source, ":")
					file, _, _ := strings.Cut(ref, "#")
					if !slices.Contains([]string{"code", "match", "min", "max"}, kind) || !strings.HasPrefix(file, "frontend/") {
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

// A sentence that claims more than one value fails when any one of them moves:
// each case changes only a value a single-source line would have missed.
func TestHelpNumbers_EveryClaimedValueIsChecked(t *testing.T) {
	// edit changes the last occurrence of old in one file the sources read.
	edit := func(s *numberSources, file, old, new string) {
		read := s.read
		s.read = func(path string) (string, error) {
			src, err := read(path)
			if err == nil && path == file {
				i := strings.LastIndex(src, old)
				if i < 0 {
					t.Fatalf("%s has no %q to change", file, old)
				}
				src = src[:i] + new + src[i+len(old):]
			}
			return src, err
		}
	}
	const videos = "docs/product/education/videos.json"
	cases := []struct {
		name   string
		change func(*numberSources)
		want   []string
	}{
		{"the second slot's delta", func(s *numberSources) {
			s.btc.DTEDeltaMatrix[1].Deltas[0], s.eth.DTEDeltaMatrix[1].Deltas[0] = 0.2, 0.2
		}, []string{"[dte_delta_matrix.long]", "[dte_delta_matrix.deltas.short]"}},
		{"XRP's second slot", func(s *numberSources) { edit(s, "config_xrp.yaml", "- dte: 50", "- dte: 45") },
			[]string{"[SOL and XRP bots]: number 50"}},
		{"re-selling waits for more snapshots than the shed", func(s *numberSources) {
			s.btc.GEXRepairConfirmSnapshots, s.eth.GEXRepairConfirmSnapshots = 3, 3
		}, []string{"[gex anchor.long]: number 2"}},
		{"another video is now the longest", func(s *numberSources) { edit(s, videos, `"duration_sec": 60`, `"duration_sec": 90`) },
			[]string{"[How-to videos]: number 75"}},
		{"another video is now the shortest", func(s *numberSources) { edit(s, videos, `"duration_sec": 60`, `"duration_sec": 30`) },
			[]string{"[How-to videos]: number 45"}},
		{"only a user's idle limit", func(s *numberSources) { edit(s, "frontend/lib/auth/idle.js", "user: 14 * 24", "user: 7 * 24") },
			[]string{"[Sign-in and password]: number 14"}},
		{"the survey card asks for another window", func(s *numberSources) {
			edit(s, "frontend/lib/api/survey.js", `fetchBotPerformance(n, "7d"`, `fetchBotPerformance(n, "30d"`)
		}, []string{"[The monthly survey]: number 7"}},
		{"the badge asks for another window", func(s *numberSources) {
			edit(s, "frontend/lib/notificationsServer.js", "range=7d", "range=30d")
		}, []string{"[The monthly survey]: number 7"}},
		{"passives start higher", func(s *numberSources) { edit(s, "internal/usage/survey.go", "case n >= 7:", "case n >= 8:") },
			[]string{"[nps.long]: number 7", "[nps.long]: number 6", "[nps.short]: number 6"}},
		{"the release scripts soak longer than the page says", func(s *numberSources) {
			edit(s, "scripts/promote.sh", "PROMOTE_SOAK_DAYS:-3", "PROMOTE_SOAK_DAYS:-5")
		}, []string{"[soak.long]: number 3", "[soak.short]: number 3", "[lead time.long]: number 3"}},
		{"the assistant reads another window than its label", func(s *numberSources) {
			edit(s, "frontend/lib/assistant/server.js", `/api/performance?range=30d")`, `/api/performance?range=90d")`)
		}, []string{"[The assistant]: number 30"}},
		{"the Overview's switch offers another range", func(s *numberSources) {
			edit(s, "frontend/components/OverviewPnl.jsx", `["1m", "1m"]`, `["3m", "3m"]`)
		}, []string{"[Overview]: number 1"}},
		{"the activation minimum gets its own value", func(s *numberSources) {
			edit(s, "internal/usage/activation.go", "ActivationMinUsers = DropMinBase", "ActivationMinUsers = 20")
		}, []string{"[activation.long]: number 10", "[For admins]: number 10"}},
	}
	texts, manifest := loadNumberedTexts(t), loadNumberManifest(t)
	for _, c := range cases {
		sources := loadNumberSources(t)
		c.change(&sources)
		got := strings.Join(helpNumberProblems(texts, manifest, sources), "\n")
		for _, want := range c.want {
			if !strings.Contains(got, want) {
				t.Errorf("%s: want a problem containing %q, got:\n%s", c.name, want, got)
			}
		}
	}
}

// Scenarios: a new number in a tip; an illustrative figure — and the ways a
// manifest line can be wrong.
func TestHelpNumbers_FailuresNameTheCulprit(t *testing.T) {
	btc := &config.Config{DeltaExitThreshold: 0.3, RolloutDTE: 15, MaxMMPct: 35}
	eth := &config.Config{DeltaExitThreshold: 0.3, RolloutDTE: 20, MaxMMPct: 35}
	sources := numberSources{btc: btc, eth: eth, read: func(string) (string, error) {
		return "const (\n\tStaleAfter = 5 * time.Minute\n\tcap time.Duration = 90 * time.Second\n)\nexport const TTL_MS = 30 * 60 * 1000;\n" +
			"const (\n\tAlias = StaleAfter // the same\n\tLoopA = LoopB\n\tLoopB = LoopA\n)\n" +
			"// Old = 9, range=9d\n/**\n * Older = 8\n */\nOld = 5\n", nil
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
		{"another name for a constant", "5 minutes.", [][]string{{"5 minutes", "code:x.go#Alias /time.Minute"}}, ""},
		{"names that go in a circle", "5.", [][]string{{"5", "code:x.go#LoopA"}}, "names itself"},
		{"every source matches", "Both at 35.", [][]string{{"at 35", "btc:MaxMMPct | eth:MaxMMPct"}}, ""},
		{"only the second source differs", "BTC and ETH roll at 15.", [][]string{{"at 15", "btc:RolloutDTE | eth:RolloutDTE"}}, "eth:RolloutDTE is now 20"},
		{"the smallest of several", "From 5.", [][]string{{"5", `min:x.go#(?:StaleAfter\s=|Duration\s=)\s(\d+)`}}, ""},
		{"the largest of several", "Up to 5.", [][]string{{"5", `max:x.go#(?:StaleAfter\s=|Duration\s=)\s(\d+)`}}, "is now 90"},
		{"a comment is never a constant", "5.", [][]string{{"5", "code:x.go#Old"}}, ""},
		{"a block comment is never a constant", "8.", [][]string{{"8", "code:x.js#Older"}}, "no constant Older"},
		{"a comment is never a match", "9.", [][]string{{"9", `match:x.js#range=(\d+)d`}}, "no longer matches"},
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
