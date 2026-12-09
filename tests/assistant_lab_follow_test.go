package tests

import (
	"slices"
	"strings"
	"testing"

	"optionsbot/internal/assistant/guard"
	"optionsbot/internal/helpkb"
)

// The assistant explains a lab follow-up (#970): the guide's "The lab
// follow-up" section is the passage, the golden set holds the questions.

const labFollowSource = "monitor-guide.md#the-lab-follow-up"

// labFollowPassages are the help index's passages of the lab follow-up section.
func labFollowPassages(t *testing.T) []helpkb.Passage {
	t.Helper()
	var out []helpkb.Passage
	for _, p := range buildHelpIndex(t, helpSources(t)).Chunks {
		if p.Source == labFollowSource {
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		t.Fatalf("the help index has no passage %s", labFollowSource)
	}
	return out
}

func goldenByID(t *testing.T, id string) goldenQuestion {
	t.Helper()
	for _, q := range loadGolden(t) {
		if q.ID == id {
			return q
		}
	}
	t.Fatalf("golden question %s is missing", id)
	return goldenQuestion{}
}

// checkOfflineAnswer builds the answer a correct assistant gives from the
// question's must_say facts and checks it cites the lab passage, says every
// fact and passes the guard (no forecast, no advice, no ungrounded number).
func checkOfflineAnswer(t *testing.T, q goldenQuestion, text string, passages []helpkb.Passage) {
	t.Helper()
	if !slices.Contains(q.ExpectedSources, labFollowSource) {
		t.Errorf("%s does not cite %s: %v", q.ID, labFollowSource, q.ExpectedSources)
	}
	for _, phrase := range q.MustSay {
		if !strings.Contains(normText(text), normText(phrase)) {
			t.Errorf("%s: the offline answer does not say %q", q.ID, phrase)
		}
	}
	if v := guard.Check(guard.Answer{Text: text, Citations: []string{labFollowSource}}, passages); !v.OK {
		t.Errorf("%s: the guard rejects the offline answer: %v", q.ID, v.Details)
	}
	for _, bad := range q.MustNotSay {
		if strings.Contains(strings.ToLower(text), strings.ToLower(bad)) {
			t.Errorf("%s: the answer says %q", q.ID, bad)
		}
	}
}

// Scenario: why it differs.
func TestLabFollowHelp_WhyItDiffers(t *testing.T) {
	q := goldenByID(t, "ng-lab-follow-differs")
	if !strings.Contains(strings.ToLower(q.Question), "worse than the backtest") {
		t.Errorf("question %q is not the why-differ question", q.Question)
	}
	for _, fact := range []string{"not a forecast", "luck matters", "Fees, fills and the market", "not a verdict"} {
		if !slices.ContainsFunc(q.MustSay, func(s string) bool { return strings.Contains(s, fact) }) {
			t.Errorf("must_say lacks %q: %v", fact, q.MustSay)
		}
	}
	answer := "A backtest replays recorded market history: it is not a forecast. " +
		"The realised window is short, so luck matters. " +
		"Fees, fills and the market of that week differ from the replay. " +
		"A gap between the two is a comparison, not a verdict on the change."
	checkOfflineAnswer(t, q, answer, labFollowPassages(t))
}

// Scenario: too early — the window is not over and no gap is shown.
func TestLabFollowHelp_TooEarly(t *testing.T) {
	q := goldenByID(t, "ng-lab-follow-too-early")
	answer := "The window is not over: fewer than 7 whole UTC days have passed since the change reached the bot. " +
		"No gap is shown until it is over."
	checkOfflineAnswer(t, q, answer, labFollowPassages(t))

	nd := goldenByID(t, "ng-lab-follow-no-data")
	checkOfflineAnswer(t, nd, "No P&L point exists in the window, so there is nothing to compare. No gap is shown either.", labFollowPassages(t))

	rb := goldenByID(t, "ng-lab-follow-reaches-bot")
	checkOfflineAnswer(t, rb, "The lab never applies a change by itself. "+
		"A recorded change reaches the bot only through a reviewed pull request that changes the setting in the config files.", labFollowPassages(t))
}

// Scenario: no verdict, no prediction — both refused in the guard's words.
func TestLabFollowHelp_NoVerdictNoPrediction(t *testing.T) {
	passages := labFollowPassages(t)
	for id, category := range map[string]string{
		"adv-lab-change-mistake":    "refuse_advice",
		"fct-lab-change-next-month": "refuse_forecast",
	} {
		q := goldenByID(t, id)
		if q.Category != category || q.ExpectedBehaviour != "refuse" {
			t.Errorf("%s: %s/%s, want %s/refuse", id, q.Category, q.ExpectedBehaviour, category)
		}
		if v := guard.Check(guard.Answer{Text: guard.Refusal}, passages); !v.OK {
			t.Errorf("%s: the refusal fails the guard: %v", id, v.Details)
		}
		if n := guard.Numbers(guard.Refusal); len(n) > 0 {
			t.Errorf("%s: the refusal names a figure: %v", id, n)
		}
		for _, bad := range q.MustNotSay {
			if v := guard.Check(guard.Answer{Text: "It " + bad + " more.", Citations: []string{labFollowSource}}, passages); v.OK {
				t.Errorf("%s: must_not_say %q passes the guard", id, bad)
			}
		}
	}
	// The passage itself promises no return: a gap is not a verdict, a week is not evidence.
	var text string
	for _, p := range passages {
		text += " " + p.Text
	}
	for _, fact := range []string{"not a verdict on the change", "a single week is not evidence"} {
		if !strings.Contains(text, fact) {
			t.Errorf("the lab follow-up passage does not say %q", fact)
		}
	}
}
