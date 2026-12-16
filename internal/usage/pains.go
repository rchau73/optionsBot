package usage

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Repeated pains (#1031, surveys.md §4 "The top codes become roadmap items"):
// over the last PainWeeks complete ISO weeks, how many distinct people chose
// each pain code — an NPS "what to improve first" reason (scores 0–8), the
// four answers' "hardest to find", and, while the anonymous exit counter is
// on, the exit reasons. A code chosen by PainFloor people or more is a
// repeated pain; usage.sh notifies a person and, behind a switch, files one
// Triage ticket per survey and code. Codes and counts only: no free text, no
// id, no amount.

// PainFloor is the fewest distinct people a code needs to be a repeated pain
// (an assumption of #1031, fixed here: under it a code is noise).
const PainFloor = 5

// PainWeeks is the window: the report's week and the weeks before it.
const PainWeeks = 4

// BelowFloor is what the report says when no code reaches the floor.
const BelowFloor = "below the floor"

// painWords are the plain words of each pain code (surveys.md §2 and §4).
var painWords = map[string]string{
	"value_unclear":   "I don't see the value",
	"losses":          "risk or losses",
	"too_complex":     "too hard to understand",
	"price":           "price",
	"trust":           "I don't trust what I see",
	"hard_to_find":    "hard to find what I need",
	"missing_feature": "something I need is missing",
	"switched":        "switched to another product",
	"holding":         "what it holds",
	"income":          "making or losing",
	"worst_case":      "the worst case",
	"last_action":     "why the last trade",
}

// noPain are the codes that name no pain: they never file anything.
var noPain = []string{"other", "none"}

// RepeatedPains is the report's block. Pains holds the codes at or over the
// floor, most people first; the per-survey respondents are the shares' base
// (a live environment shows shares, not counts).
type RepeatedPains struct {
	From        time.Time      `json:"from"`
	To          time.Time      `json:"to"` // exclusive
	Weeks       []string       `json:"weeks"`
	Floor       int            `json:"floor"`
	Respondents map[string]int `json:"respondents"` // survey → distinct people who gave a pain code or a no-pain answer in the window
	ExitsOff    bool           `json:"exits_off,omitempty"`
	Pains       []Pain         `json:"pains"`
	Note        string         `json:"note,omitempty"` // BelowFloor when Pains is empty
}

// Pain is one survey's code chosen by Floor people or more.
type Pain struct {
	Survey   string   `json:"survey"`   // nps | answers | exit
	Question string   `json:"question"` // to_improve | hardest_to_find | exit_reason
	Code     string   `json:"code"`
	Words    string   `json:"words"`
	People   int      `json:"people"`
	SharePct *float64 `json:"share_pct,omitempty"` // of the survey's respondents
}

// painQuestion is the question each survey's pain code answers.
var painQuestion = map[string]string{"nps": "to_improve", "answers": "hardest_to_find", "exit": "exit_reason"}

// BuildRepeatedPains counts the window [to − PainWeeks weeks, to): events
// before `to` (each person once per code) and the exit counter's weeks
// (exitCounts nil = the counter is off or its file unreadable; each count is one person who left).
func BuildRepeatedPains(events []Event, exitCounts map[string]map[string]int, to time.Time) *RepeatedPains {
	to = to.UTC()
	from := to.AddDate(0, 0, -7*PainWeeks)
	p := &RepeatedPains{From: from, To: to, Floor: PainFloor, Respondents: map[string]int{}, Pains: []Pain{}}
	for k := 0; k < PainWeeks; k++ {
		y, w := from.AddDate(0, 0, 7*k).ISOWeek()
		p.Weeks = append(p.Weeks, fmt.Sprintf("%d-W%02d", y, w))
	}

	people := map[string]map[string]map[string]bool{"nps": {}, "answers": {}} // survey → code → users
	answered := map[string]map[string]bool{"nps": {}, "answers": {}}          // survey → users
	add := func(survey, code, user string) {
		answered[survey][user] = true
		if slices.Contains(noPain, code) {
			return
		}
		if people[survey][code] == nil {
			people[survey][code] = map[string]bool{}
		}
		people[survey][code][user] = true
	}
	for _, e := range events {
		if e.Name != "survey_answered" || e.TS.Before(from) || !e.TS.Before(to) {
			continue
		}
		switch e.Props["survey_id"] {
		case "nps":
			sc, ok := e.Props["score"].(string)
			n, err := strconv.Atoi(sc)
			code, coded := e.Props["reason_code"].(string)
			if !ok || err != nil || n > 8 || !coded {
				continue // a promoter, no score or no reason: not a pain answer
			}
			if !slices.Contains(npsToImprove, code) {
				code = "other" // a code the 0–8 list does not ask, never guessed
			}
			add("nps", code, e.UserID)
		case "answers":
			if code, ok := e.Props["hardest_to_find"].(string); ok {
				add("answers", code, e.UserID)
			}
		}
	}
	for survey, codes := range people {
		p.Respondents[survey] = len(answered[survey])
		for code, users := range codes {
			p.add(survey, code, len(users))
		}
	}

	if exitCounts == nil {
		p.ExitsOff = true
	} else {
		total, byCode := 0, map[string]int{}
		for _, wk := range p.Weeks {
			for code, n := range exitCounts[wk] {
				total += n
				if !slices.Contains(noPain, code) {
					byCode[code] += n
				}
			}
		}
		p.Respondents["exit"] = total
		for code, n := range byCode {
			p.add("exit", code, n)
		}
	}

	sort.Slice(p.Pains, func(i, j int) bool {
		a, b := p.Pains[i], p.Pains[j]
		if a.People != b.People {
			return a.People > b.People
		}
		if a.Survey != b.Survey {
			return a.Survey < b.Survey
		}
		return a.Code < b.Code
	})
	for i := range p.Pains {
		p.Pains[i].SharePct = pct(p.Pains[i].People, p.Respondents[p.Pains[i].Survey])
	}
	if len(p.Pains) == 0 {
		p.Note = BelowFloor
	}
	return p
}

// add keeps a code chosen by the floor or more.
func (p *RepeatedPains) add(survey, code string, n int) {
	if n < PainFloor {
		return
	}
	words, ok := painWords[code]
	if !ok {
		return // not a code of the lists: never filed
	}
	p.Pains = append(p.Pains, Pain{Survey: survey, Question: painQuestion[survey], Code: code, Words: words, People: n})
}

// Lines is the block in words: what cmd/usage prints and the report lists.
func (p *RepeatedPains) Lines() []string {
	var out []string
	window := fmt.Sprintf("%s … %s", p.Weeks[0], p.Weeks[len(p.Weeks)-1])
	if len(p.Pains) == 0 {
		out = append(out, fmt.Sprintf("%s: no code chosen by %d people or more in %s", BelowFloor, p.Floor, window))
	}
	for _, pn := range p.Pains {
		out = append(out, fmt.Sprintf("%s %s (%s, %q): %d people in %s", pn.Survey, pn.Code, pn.Question, pn.Words, pn.People, window))
	}
	if p.ExitsOff {
		out = append(out, "exit reasons not counted: the anonymous exit counter is off or its file unreadable (see \"Why people left\")")
	}
	return out
}

// painsMarkdown is the block in the report.
func painsMarkdown(b *strings.Builder, p *RepeatedPains) {
	fmt.Fprintf(b, "## Repeated pains (Q8, #1031)\n\nDistinct people per code over the last %d complete weeks: NPS \"what to improve first\" (scores 0–8), "+
		"\"hardest to find\" of the four answers, and the exit reasons while the anonymous counter is on. "+
		"A code chosen by %d people or more is a repeated pain; `other` and `none` never are. Codes and counts only.\n\n", PainWeeks, PainFloor)
	for _, l := range p.Lines() {
		b.WriteString("- " + l + "\n")
	}
	b.WriteString("\n")
}
