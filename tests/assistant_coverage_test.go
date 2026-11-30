package tests

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"

	"optionsbot/internal/helpkb"
)

// The assistant's coverage guard (#936): every surface a person can ask about
// — each page of the menu (frontend/lib/menu.js, the bar and the admin pages),
// each hedge term (hedgeTerms, the list TestTips_EveryHedgeTermHasATip reads)
// and each role of frontend/docs/users-and-roles.md — has at least one golden
// question whose expected_sources names its source passage, so a new surface
// cannot ship without a measured answer:
//   - a page: its monitor guide section (the ## heading named as the page, or
//     for an admin page the section holding its `<!-- guide: page:<href> -->`
//     marker, the question then naming the page's label);
//   - a hedge term: its glossary tip, glossary:<term>;
//   - a role: the guide's Roles section, the question or a must_say naming the role.
// An item may sit in coverageAllowList with a one-line reason; a listed item
// that gets a golden question must leave the list.

// coverageAllow is one allow-listed item: its key (page:<label>,
// term:<term>, role:<role>) and why it has no golden question.
type coverageAllow struct{ key, reason string }

// coverageAllowList is kept in alphabetical order of key. Empty: every item
// has its question.
var coverageAllowList = []coverageAllow{}

// coverageItem is one surface and the golden questions that cover it.
type coverageItem struct {
	key    string
	source string                    // the expected source a covering question cites
	names  func(goldenQuestion) bool // nil: citing source is enough
}

const guideSourcePrefix = "monitor-guide.md#"

var (
	guideHeadingRe = regexp.MustCompile(`^## (.+)$`)
	roleLineRe     = regexp.MustCompile(`^\s+- ([a-z]+): `)
)

// mentions reports whether the question (or, with mustSay, a must_say fact)
// names word, singular or plural, in any case.
func mentions(word string, mustSay bool) func(goldenQuestion) bool {
	re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(word) + `s?\b`)
	return func(q goldenQuestion) bool {
		if re.MatchString(q.Question) {
			return true
		}
		return mustSay && slices.ContainsFunc(q.MustSay, re.MatchString)
	}
}

// guidePageSections maps each `page:<href>` marker of the guide to the anchor
// of the ## section it sits in.
func guidePageSections(guide []byte) map[string]string {
	out := map[string]string{}
	section := ""
	for _, line := range strings.Split(string(guide), "\n") {
		if m := guideHeadingRe.FindStringSubmatch(line); m != nil {
			section = helpkb.HeadingAnchor(strings.TrimSpace(m[1]))
		}
		for _, m := range guideMarkerRe.FindAllStringSubmatch(line, -1) {
			for _, key := range strings.Split(m[1], ",") {
				if href, ok := strings.CutPrefix(strings.TrimSpace(key), "page:"); ok {
					out[href] = section
				}
			}
		}
	}
	return out
}

// docRoles lists the roles of the role table under "## Roles" in
// users-and-roles.md ("  - admin: ✓"), each once, in first-seen order.
func docRoles(doc []byte) []string {
	var out []string
	in := false
	for _, line := range strings.Split(string(doc), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.HasPrefix(line, "## Roles")
			continue
		}
		if m := roleLineRe.FindStringSubmatch(line); in && m != nil && !slices.Contains(out, m[1]) {
			out = append(out, m[1])
		}
	}
	return out
}

// coverageItems builds the surfaces from the menu, the guide, the hedge terms
// and the roles doc.
func coverageItems(t *testing.T, menuJS, guide, rolesDoc []byte, terms []string) []coverageItem {
	t.Helper()
	var items []coverageItem
	for _, m := range menuKeyLabelRe.FindAllSubmatch(menuJS, -1) {
		label := string(m[2])
		items = append(items, coverageItem{key: "page:" + label, source: guideSourcePrefix + helpkb.HeadingAnchor(label)})
	}
	sections := guidePageSections(guide)
	for _, m := range adminPageRe.FindAllSubmatch(menuJS, -1) {
		href, label := string(m[1]), string(m[2])
		section, ok := sections[href]
		if !ok {
			t.Errorf("admin page %s (%s) has no page: marker in %s", label, href, helpkb.GuideFile)
			continue
		}
		items = append(items, coverageItem{key: "page:" + label, source: guideSourcePrefix + section, names: mentions(label, false)})
	}
	for _, term := range terms {
		items = append(items, coverageItem{key: "term:" + term, source: "glossary:" + term})
	}
	for _, role := range docRoles(rolesDoc) {
		items = append(items, coverageItem{key: "role:" + role, source: guideSourcePrefix + "roles", names: mentions(role, true)})
	}
	return items
}

// coverageProblems names every item with no covering golden question and not
// allow-listed, and every allow-listed item that is covered or no item at all.
func coverageProblems(items []coverageItem, qs []goldenQuestion, allow []coverageAllow) []string {
	listed := map[string]bool{}
	for _, a := range allow {
		listed[a.key] = true
	}
	known := map[string]bool{}
	var out []string
	for _, it := range items {
		known[it.key] = true
		covered := slices.ContainsFunc(qs, func(q goldenQuestion) bool {
			return slices.Contains(q.ExpectedSources, it.source) && (it.names == nil || it.names(q))
		})
		switch {
		case covered && listed[it.key]:
			out = append(out, it.key+" has a golden question: remove it from coverageAllowList")
		case !covered && !listed[it.key]:
			out = append(out, it.key+" has no golden question citing "+it.source)
		}
	}
	for _, a := range allow {
		if !known[a.key] {
			out = append(out, a.key+" is allow-listed but is no menu page, hedge term or role")
		}
	}
	return out
}

// Scenario: every menu page, hedge term and role has a golden question.
func TestAssistantCoverage_EverySurfaceHasAGoldenQuestion(t *testing.T) {
	items := coverageItems(t, readRepoFile(t, "frontend/lib/menu.js"), helpSources(t).Guide, readRepoFile(t, "frontend/docs/users-and-roles.md"), hedgeTerms)
	var pages, roles int
	for _, it := range items {
		pages += boolCount(strings.HasPrefix(it.key, "page:"))
		roles += boolCount(strings.HasPrefix(it.key, "role:"))
	}
	if pages < 11 || roles != 3 {
		t.Fatalf("read %d pages and %d roles, expected at least 11 pages and the 3 roles", pages, roles)
	}
	if got := coverageProblems(items, loadGolden(t), coverageAllowList); len(got) > 0 {
		t.Errorf("assistant coverage (golden.jsonl):\n%s", strings.Join(got, "\n"))
	}
	keys := make([]string, len(coverageAllowList))
	for i, a := range coverageAllowList {
		keys[i] = a.key
		if strings.TrimSpace(a.reason) == "" {
			t.Errorf("coverageAllowList %s has no reason", a.key)
		}
	}
	if !sort.StringsAreSorted(keys) {
		t.Errorf("coverageAllowList must stay in alphabetical order: %v", keys)
	}
}

func boolCount(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Scenarios: a page, a term or a role with no question fails naming it; an
// allow-listed one passes, and fails once it has a question.
func TestAssistantCoverage_FailuresNameTheItem(t *testing.T) {
	menuJS := []byte(`{ key: "overview", label: "Overview", path: "/" },
{ href: "/admin/users", key: "users", label: "Users" },`)
	guide := []byte("## Overview\n\n## For admins\n\n<!-- guide: page:/admin/users -->\n\n## Roles\n")
	rolesDoc := []byte("# Users and roles\n\n## Roles\n\n- See\n  - admin: ✓\n  - user: ✓\n\n## Users page\n\n  - other: x\n")
	items := coverageItems(t, menuJS, guide, rolesDoc, []string{"perpetual"})
	q := func(question string, sources ...string) goldenQuestion {
		return goldenQuestion{ID: question, Question: question, ExpectedSources: sources}
	}
	full := []goldenQuestion{
		q("How do I read the Overview?", "monitor-guide.md#overview"),
		q("What does the Users page show?", "monitor-guide.md#for-admins"),
		q("What is a perpetual?", "glossary:perpetual"),
		q("What may admins do?", "monitor-guide.md#roles"),
		{ID: "u", Question: "Who can see every page?", ExpectedSources: []string{"monitor-guide.md#roles"}, MustSay: []string{"A user may see every page"}},
	}
	if got := coverageProblems(items, full, nil); len(got) > 0 {
		t.Fatalf("a fully covered fixture reports problems: %v", got)
	}
	without := func(drop int) []goldenQuestion {
		return slices.Delete(slices.Clone(full), drop, drop+1)
	}
	for drop, want := range []string{"page:Overview has no golden question", "page:Users has no golden question", "term:perpetual has no golden question", "role:admin has no golden question", "role:user has no golden question"} {
		if got := coverageProblems(items, without(drop), nil); len(got) != 1 || !strings.HasPrefix(got[0], want) {
			t.Errorf("dropping %q: want one problem %q, got %v", full[drop].ID, want, got)
		}
	}
	// A question citing the guide's admin section without naming the page does not cover it.
	other := slices.Clone(full)
	other[1] = q("What is on the admin pages?", "monitor-guide.md#for-admins")
	if got := coverageProblems(items, other, nil); len(got) != 1 || !strings.HasPrefix(got[0], "page:Users has no golden question") {
		t.Errorf("an admin question not naming Users covered it: %v", got)
	}

	// Allow-listed: passes while it has no question, fails once it has one, and an unknown key fails.
	allow := []coverageAllow{{"term:perpetual", "not described yet"}}
	if got := coverageProblems(items, without(2), allow); len(got) > 0 {
		t.Errorf("an allow-listed term with no question fails: %v", got)
	}
	if got := coverageProblems(items, full, allow); len(got) != 1 || !strings.Contains(got[0], "term:perpetual has a golden question: remove it") {
		t.Errorf("an allow-listed term with a question passes: %v", got)
	}
	if got := coverageProblems(items, full, []coverageAllow{{"page:Gone", "removed"}}); len(got) != 1 || !strings.Contains(got[0], "page:Gone is allow-listed but is no") {
		t.Errorf("an allow-listed item that does not exist passes: %v", got)
	}
}
