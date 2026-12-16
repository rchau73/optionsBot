package tests

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// The E11 screen spec (#1028): the brief the prototype is built from places
// every source. The settings' tips are placed by tip-placement.md, which
// tip_placement_test.go keeps complete.
const educationScreensDoc = "docs/product/education/education-screens.md"

func jsonKeys(t *testing.T, path string) []string {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(readRepoFile(t, path), &m); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Scenario: every source is placed.
func TestEducationScreens_EverySourceIsPlaced(t *testing.T) {
	doc := string(readRepoFile(t, educationScreensDoc))

	var pages []string
	for _, m := range menuItemKey.FindAllStringSubmatch(string(readRepoFile(t, "frontend/lib/menu.js")), -1) {
		pages = append(pages, m[1])
	}
	// Each of these is the first cell of a table row with the other cells filled.
	rows := map[string][]string{
		"menu page":         pages,
		"video":             jsonKeys(t, "docs/product/education/videos.json"),
		"empty-state panel": jsonKeys(t, "frontend/content/empty-states.json"),
		"event":             {"help_resolved", "tip_opened", "video_completed", "video_played"},
	}
	for kind, ids := range rows {
		if len(ids) == 0 {
			t.Fatalf("no %s found to check", kind)
		}
		for _, id := range ids {
			row := regexp.MustCompile("(?m)^\\| `" + regexp.QuoteMeta(id) + "` \\|[^|\n]*[^| \n][^|\n]*\\|")
			if !row.MatchString(doc) {
				t.Errorf("%s: no table row for the %s %q", educationScreensDoc, kind, id)
			}
		}
	}

	named := append(jsonKeys(t, "frontend/content/confirm-notes.json"), "tip-placement.md", "glossary.json", "tips.json")
	for _, name := range named {
		if !strings.Contains(doc, name) {
			t.Errorf("%s does not name %q", educationScreensDoc, name)
		}
	}
}

// Scenario: buildable brief — the copy it quotes promises no return, and it
// links no video file.
func TestEducationScreens_NoPromiseAndNoVideoFile(t *testing.T) {
	doc := string(readRepoFile(t, educationScreensDoc))
	for _, quoted := range regexp.MustCompile(`"[^"\n]+"`).FindAllString(doc, -1) {
		if m := promiseWords.FindString(quoted); m != "" {
			t.Errorf("%s: copy %s promises or implies a return (%q)", educationScreensDoc, quoted, m)
		}
	}
	if m := regexp.MustCompile(`(?i)\.(mp4|webm|m3u8)\b|youtu\.?be|vimeo`).FindString(doc); m != "" {
		t.Errorf("%s points at a video (%q); none is recorded", educationScreensDoc, m)
	}
}
