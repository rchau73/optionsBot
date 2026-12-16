package tests

import (
	"regexp"
	"strings"
	"testing"
)

// The E12 phone screen spec (#1049): the brief the prototype is built from
// decides every item the parity inventory lists as missing on a phone.
const (
	responsiveScreensDoc = "docs/product/responsive-screens.md"
	phoneParitySheet     = "docs/product/responsive-phone-parity.md"
)

// A row of the sheet's "Missing on a phone" table: the item's id and its risk.
var missingItemRow = regexp.MustCompile("(?m)^\\| [^|]*\\(`([a-z0-9-]+)`\\) \\| (yes|no) \\|")

// responsiveSection returns the spec's "## <n>." section.
func responsiveSection(t *testing.T, n string) string {
	t.Helper()
	return docSection(t, string(readRepoFile(t, responsiveScreensDoc)), n)
}

// missingOnPhone returns the parity sheet's missing items: [row, id, risk].
func missingOnPhone(t *testing.T) [][]string {
	t.Helper()
	_, after, found := strings.Cut(string(readRepoFile(t, phoneParitySheet)), "\n## Missing on a phone\n")
	if !found {
		t.Fatalf("%s has no \"Missing on a phone\" section", phoneParitySheet)
	}
	section, _, _ := strings.Cut(after, "\n## ")
	rows := missingItemRow.FindAllStringSubmatch(section, -1)
	// No row means the sheet's format changed: the checks would pass on nothing.
	if len(rows) == 0 {
		t.Fatalf("%s: no item row read under \"Missing on a phone\"", phoneParitySheet)
	}
	return rows
}

// Scenario: every missing item is decided.
func TestResponsiveScreens_EveryMissingItemIsDecided(t *testing.T) {
	decisions := responsiveSection(t, "4")
	for _, m := range missingOnPhone(t) {
		row := regexp.MustCompile("(?m)^\\| `" + m[1] + "` \\| (show|link|accept) \\| [^|\n]*[^| \n][^|\n]*\\|")
		if !row.MatchString(decisions) {
			t.Errorf("%s: no show, link or accept row with its reason for the missing item %q", responsiveScreensDoc, m[1])
		}
	}
}

// Scenario: risk first — both risk items and the blank unreachable state.
func TestResponsiveScreens_RiskFirst(t *testing.T) {
	slice := responsiveSection(t, "2")
	// Named here too: once built, they leave the sheet's missing list.
	want := []string{"break-even-distance", "gex-age", "monitor-error"}
	for _, m := range missingOnPhone(t) {
		if m[2] == "yes" {
			want = append(want, m[1])
		}
	}
	for _, id := range want {
		if !strings.Contains(slice, "`"+id+"`") {
			t.Errorf("%s: the first slice does not hold %q", responsiveScreensDoc, id)
		}
	}
}

// Scenario: ready to prototype — the brief lists screens, states, questions and metric.
func TestResponsiveScreens_ReadyToPrototype(t *testing.T) {
	brief := responsiveSection(t, "10")
	for _, part := range []string{"prototype:review", "**Screens to prototype**", "**States:**", "### Open questions for the person", "**Metric:**"} {
		if !strings.Contains(brief, part) {
			t.Errorf("%s: the prototype brief has no %q", responsiveScreensDoc, part)
		}
	}
}
