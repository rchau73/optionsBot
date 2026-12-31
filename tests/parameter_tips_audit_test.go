package tests

import (
	"regexp"
	"strings"
	"testing"

	"optionsbot/internal/config"
)

// The parameter-tips audit (#1115): docs/product/education/parameter-tips.md
// lists every tunable of config.Tunables() with whether its tip, the lab
// settings and the tip placement have it.

var auditRow = regexp.MustCompile("(?m)^\\| `([^`]+)` \\| (\\w+) \\| (\\w+) \\| (\\w+) \\|$")

// auditProblems compares the audit rows with the catalogue and the sources.
func auditProblems(doc string, tunables []config.Tunable, tipKeys map[string]bool, lab, placement string) []string {
	rows := map[string][]string{}
	for _, m := range auditRow.FindAllStringSubmatch(doc, -1) {
		rows[m[1]] = m[2:]
	}
	var out []string
	known := map[string]bool{}
	for _, tu := range tunables {
		known[tu.Key] = true
		r, ok := rows[tu.Key]
		if !ok {
			out = append(out, "setting "+tu.Key+" is not in the audit table of parameter-tips.md")
			continue
		}
		have := []bool{tipKeys[tu.Key], strings.Contains(lab, `"key": "`+tu.Key+`"`), strings.Contains(placement, "| setting | "+tu.Key+" |")}
		for i, h := range have {
			want := "no"
			if h {
				want = "yes"
			}
			if r[i] != want {
				out = append(out, tu.Key+": the audit says \""+r[i]+"\" for column "+string(rune('1'+i))+", the source says \""+want+"\"")
			}
		}
	}
	for key := range rows {
		if !known[key] {
			out = append(out, "the audit lists "+key+", which is not in config.Tunables()")
		}
	}
	return out
}

// Scenario: every tunable has a tip, and the audit says so.
func TestParameterTips_AuditCoversEveryTunable(t *testing.T) {
	tipKeys := map[string]bool{}
	for k := range loadTips(t) {
		tipKeys[k] = true
	}
	got := auditProblems(string(readRepoFile(t, "docs/product/education/parameter-tips.md")), config.Tunables(), tipKeys,
		string(readRepoFile(t, "frontend/content/lab-settings.json")), string(readRepoFile(t, "docs/product/education/tip-placement.md")))
	if len(got) > 0 {
		t.Errorf("parameter-tips.md is stale:\n%s", strings.Join(got, "\n"))
	}
	for _, tu := range config.Tunables() {
		if !tipKeys[tu.Key] {
			t.Errorf("tunable %s has no tip", tu.Key)
		}
	}
}

// Scenario: a missing, stale or wrong row is named.
func TestParameterTips_AuditFailuresNameTheKey(t *testing.T) {
	tunables := []config.Tunable{{Key: "a_key"}, {Key: "b_key"}}
	doc := "| `a_key` | yes | no | no |\n| `gone` | yes | yes | yes |\n"
	got := strings.Join(auditProblems(doc, tunables, map[string]bool{"a_key": true}, "", ""), "\n")
	for _, want := range []string{"setting b_key is not in the audit", "lists gone"} {
		if !strings.Contains(got, want) {
			t.Errorf("want %q in:\n%s", want, got)
		}
	}
	wrong := strings.Join(auditProblems("| `a_key` | no | no | no |\n", tunables[:1], map[string]bool{"a_key": true}, "", ""), "\n")
	if !strings.Contains(wrong, "a_key: the audit says") {
		t.Errorf("a wrong cell must be named, got %q", wrong)
	}
}
