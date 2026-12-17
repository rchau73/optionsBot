package usage

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Markdown writes the report for a person: every section names its source
// file and the span that file covers. Counts and shares only.
func Markdown(w io.Writer, r Report) error {
	var b strings.Builder
	title := r.Week
	if title == "" {
		title = r.From.Format(time.DateOnly) + " → " + r.To.Add(-time.Second).Format(time.DateOnly)
	}
	fmt.Fprintf(&b, "# Monitor usage — %s\n\n", title)
	fmt.Fprintf(&b, "Window: %s to %s UTC (end excluded). Counts and shares only: no user or session id.\n\n",
		r.From.Format(time.RFC3339), r.To.Format(time.RFC3339))

	src := sourceLine(r.Source)
	b.WriteString("## Source\n\n")
	b.WriteString(src + "\n\n")
	fmt.Fprintf(&b, "Lines read: %d · accepted: %d · rejected: %d (never used in a figure)\n\n",
		r.Source.Lines, r.Source.Accepted, r.Source.RejectedTotal)
	if r.Source.RejectedTotal > 0 {
		b.WriteString("| Rejected because | Lines |\n|---|---:|\n")
		for _, k := range sortedKeys(r.Source.Rejected) {
			fmt.Fprintf(&b, "| %s | %d |\n", k, r.Source.Rejected[k])
		}
		b.WriteString("\n")
	}

	if ns := r.NorthStar; ns != nil {
		northStarMarkdown(&b, ns, src)
	}
	if e := r.ExitsLeft; e != nil {
		exitsMarkdown(&b, e)
	}
	if p := r.RepeatedPains; p != nil {
		painsMarkdown(&b, p)
	}

	if r.EventsInWeek == 0 {
		b.WriteString("## No events\n\n" + r.NoEvents + "\n\nNothing below is filled in.\n")
		_, err := io.WriteString(w, b.String())
		return err
	}
	fmt.Fprintf(&b, "Events in the window: %d\n\n", r.EventsInWeek)

	section := func(title, q string) {
		fmt.Fprintf(&b, "## %s (%s)\n\n%s\n\n", title, q, src)
	}

	if g := r.Engagement; g != nil {
		section("Engagement alerts", "Q1, Q2, Q5")
		engagementMarkdown(&b, g)
	}

	if a := r.Active; a != nil {
		section("Active users", "Q1, Q2")
		b.WriteString("| Period | Users | " + strings.Join(roles, " | ") + " | " + strings.Join(append(append([]string{}, environments...), "unknown"), " | ") + " |\n")
		b.WriteString("|---|---:|" + strings.Repeat("---:|", len(roles)+len(environments)+1) + "\n")
		row := func(label string, c Count) {
			fmt.Fprintf(&b, "| %s | %d |", label, c.Users)
			for _, k := range roles {
				fmt.Fprintf(&b, " %d |", c.ByRole[k])
			}
			for _, k := range append(append([]string{}, environments...), "unknown") {
				fmt.Fprintf(&b, " %d |", c.ByEnvironment[k])
			}
			b.WriteString("\n")
		}
		for _, d := range a.Days {
			row(d.Day, d.Count)
		}
		row("**week**", a.Week)
		row(fmt.Sprintf("**%d days from %s**", MonthDays, a.MonthFrom.Format(time.DateOnly)), a.Month)
		b.WriteString("\nActive = at least one accepted event. A person whose role changed counts once under each role.\n\n")
	}

	if len(r.Cohorts) > 0 {
		section("Weekly cohort retention", "Q2")
		cohortMarkdown(&b, r.Cohorts, r.CohortRules)
	}

	if l := r.Lapsed; l != nil {
		section("Lapsed", "Q2")
		fmt.Fprintf(&b, "People who visited in the last %d weeks and did not visit this week (a visit = a `session_started`).\n\n", LapsedLookbackWeeks)
		share := fmtPct(l.SharePct)
		if l.Note != "" {
			share = fmt.Sprintf("— (%s: %d people in the base, under %d)", l.Note, l.Base, DropMinBase)
		}
		b.WriteString("| Lapsed | Base | Share | " + strings.Join(roles, " | ") + " |")
		for _, k := range LapsedWeeksAway {
			fmt.Fprintf(&b, " %s wk away |", k)
		}
		b.WriteString("\n")
		b.WriteString("|---:|---:|---|" + strings.Repeat("---:|", len(roles)+len(LapsedWeeksAway)) + "\n")
		fmt.Fprintf(&b, "| %d | %d | %s |", l.Users, l.Base, share)
		for _, k := range roles {
			fmt.Fprintf(&b, " %d |", l.ByRole[k])
		}
		for _, k := range LapsedWeeksAway {
			fmt.Fprintf(&b, " %d |", l.WeeksAway[k])
		}
		b.WriteString("\n\nBase = people with a visit in those weeks. Weeks away = weeks since the last visit; role = the role of that visit.\n\n")
	}

	if a := r.Activation; a != nil {
		section("Activation in the first day", "Q2, Q4")
		activationMarkdown(&b, a)
	}

	if ar := r.ActivationRetention; ar != nil {
		section("Retention by activation", "Q9")
		activationRetentionMarkdown(&b, ar)
	}

	if ds := r.DeviceSplit; ds != nil {
		section("Device split", "Q2, Q4, Q9")
		deviceSplitMarkdown(&b, ds)
	}

	if p := r.Panels; p != nil {
		section("What is opened", "Q3")
		countTable(&b, "Panel opened", p.Opens)
		never := "none"
		if len(p.NeverOpened) > 0 {
			never = strings.Join(p.NeverOpened, ", ")
		}
		fmt.Fprintf(&b, "Panels never opened in the window: %s\n\n", never)
		countTable(&b, "Drill level", p.Drill)
		countTable(&b, "Filter changed", p.Filters)
		countTable(&b, "Screen viewed", p.Screens)
		countTable(&b, "Panel closed", p.Collapsed)
		countTable(&b, "Details section jump", p.Sections)
		countTable(&b, "Overview chart layer toggled", p.Layers)
		countTable(&b, "Overview P&L unit switched", p.Units)
	}

	if bell := r.Bell; bell != nil {
		section("Notification bell", "Q3, Q5")
		bellMarkdown(&b, bell)
	}

	if f := r.FirstAnswers; f != nil {
		section("First answers within the first session", "Q4")
		fmt.Fprintf(&b, "First sessions in the window: %d · with `first_answers_seen`: %d (%s)\n\n", f.FirstSessions, f.WithAnswers, fmtPct(f.Pct))
		med := "—"
		if f.MedianElapsedMs != nil {
			med = fmt.Sprintf("%d ms (%.1f min)", *f.MedianElapsedMs, float64(*f.MedianElapsedMs)/60000)
		}
		fmt.Fprintf(&b, "Median `elapsed_ms`: %s\n\n", med)
	}

	if h := r.Help; h != nil {
		section("Help", "Q5")
		countTable(&b, "Tip opened", h.Tips)
		countTable(&b, "Video played", h.VideosPlayed)
		countTable(&b, "Video completed", h.VideosCompleted)
		fmt.Fprintf(&b, "`help_resolved` answers: %d · helped: %d (%s)\n\n", h.Answers, h.Helped, fmtPct(h.HelpedPct))
	}

	if a := r.Assistant; a != nil {
		section("Assistant", "Q5")
		countTable(&b, "Panel opened (entry)", a.Opened)
		countTable(&b, "Question asked (entry)", a.Asked)
		countTable(&b, "Reply (kind)", a.Answers)
		fmt.Fprintf(&b, "Replies: %d · answered with a citation: %s · flagged as wrong: %d\n\n", a.Replies, fmtPct(a.AnsweredPct), a.Flagged)
	}

	if e := r.Education; e != nil {
		section("Education", "Q5")
		writeEducation(&b, e)
	}

	if mc := r.ManualClose; mc != nil {
		section("Manual close funnel", "Q6")
		fmt.Fprintf(&b, "| Step | Count |\n|---|---:|\n| opened | %d |\n| … allowed | %d |\n| … not allowed | %d |\n| cancelled | %d |\n| confirmed | %d |\n| … last leg | %d |\n\n",
			mc.Opened, mc.OpenedAllowed, mc.OpenedNotAllowed, mc.Cancelled, mc.Confirmed, mc.ConfirmedLastLeg)
		countTable(&b, "Result outcome", mc.Results)
	}
	if rb := r.Rebalance; rb != nil {
		section("Rebalance funnel", "Q6")
		countTable(&b, "Preview outcome", rb.Previewed)
		countTable(&b, "Confirm outcome", rb.Confirmed)
	}

	if t := r.Trust; t != nil {
		section("Trust", "Q7")
		countTable(&b, "Stale data shown (source)", t.Stale)
		countTable(&b, "Signed out (reason)", t.SignedOut)
		countTable(&b, "Download my data (outcome)", t.MyData)
		countTable(&b, "Sign-in summary seen (wrong passwords since the last sign-in; unset = first sign-in)", t.SecuritySummary)
	}

	section("Why they stay or leave", "Q8")
	surveyMarkdown(&b, r.Survey)

	_, err := io.WriteString(w, b.String())
	return err
}

// cohortMarkdown is the cohort table (#607): the cohorts with users, the
// later weeks up to the last one any of them has ended (— = not ended for
// that cohort, never 0) and each cohort's status on rules.
func cohortMarkdown(b *strings.Builder, cohorts []Cohort, rules *FlatRules) {
	if rules == nil {
		def := DefaultFlatRules()
		rules = &def
	}
	b.WriteString("Users whose first `session_started` fell in the week, and the share with any event in each later week (— = that week has not ended).\n\n")
	var empty []string
	weeks := 0
	for _, c := range cohorts {
		if c.Users == 0 {
			empty = append(empty, c.Week)
			continue
		}
		weeks = max(weeks, len(c.Retained))
	}
	if len(empty) == len(cohorts) {
		b.WriteString("No one had a first session in these weeks.\n\n")
		return
	}
	b.WriteString("| Cohort | Users |")
	for j := 1; j <= weeks; j++ {
		fmt.Fprintf(b, " +%d |", j)
	}
	b.WriteString(" Curve |\n|---|---:|" + strings.Repeat("---:|", weeks) + "---|\n")
	for _, c := range cohorts {
		if c.Users == 0 {
			continue
		}
		fmt.Fprintf(b, "| %s | %d |", c.Week, c.Users)
		for j := 1; j <= weeks; j++ {
			cell := "—"
			for _, ret := range c.Retained {
				if ret.Offset == j {
					cell = fmt.Sprintf("%d (%s)", ret.Users, fmtPct(ret.Pct))
				}
			}
			b.WriteString(" " + cell + " |")
		}
		b.WriteString(" " + c.Status + " |\n")
	}
	fmt.Fprintf(b, "\nCurve: flattening = each of the last %d ended weeks within %.0f points of the week before; falling = one fell by more; "+
		"rising = none fell by more, one rose by more; %s = under %d users or under %d ended weeks.\n\n",
		rules.Weeks, rules.StepPts, StatusTooFew, rules.MinUsers, rules.Weeks+1)
	if len(empty) > 0 {
		fmt.Fprintf(b, "Weeks with no first session, left out: %s\n\n", strings.Join(empty, ", "))
	}
}

// activationMarkdown is the activation table (#620): the weeks with events,
// oldest first; a week without any event is listed apart, never a zero.
func activationMarkdown(b *strings.Builder, a *Activation) {
	fmt.Fprintf(b, "New people (first `session_started` in the week) who, within %d h of it, opened the Overview and then a worst-case view, "+
		"a trade's reason or a tip or the assistant; minutes from that first start to the step.\n\n", a.WindowHours)
	b.WriteString("| Week | New people | Opened the Overview | Activated | Share | Median minutes | " + strings.Join(ActivationSteps, " | ") + " |\n")
	b.WriteString("|---|---:|---:|---:|---|---:|" + strings.Repeat("---:|", len(ActivationSteps)) + "\n")
	var empty []string
	for _, w := range a.Weeks {
		if w.NoEvents {
			empty = append(empty, w.Week)
			continue
		}
		share, med := fmtPct(w.Pct), "—"
		if w.Note != "" {
			share = fmt.Sprintf("— (%s: under %d new people)", w.Note, a.MinUsers)
		}
		if w.MedianMinutes != nil {
			med = fmt.Sprintf("%.1f", *w.MedianMinutes)
		}
		fmt.Fprintf(b, "| %s | %d | %d | %d | %s | %s |", w.Week, w.Users, w.Overview, w.Activated, share, med)
		for _, k := range ActivationSteps {
			fmt.Fprintf(b, " %d |", w.ByStep[k])
		}
		b.WriteString("\n")
	}
	b.WriteString("\nStep = the first activating step of each person. No alert is raised on this measure.\n\n")
	if len(empty) > 0 {
		fmt.Fprintf(b, "Weeks with no events, left out (not zero): %s\n\n", strings.Join(empty, ", "))
	}
}

// activationRetentionMarkdown is the retention-by-activation table (#818):
// each cohort's two groups and who of each came back in weeks +1 … +4, then
// the cohorts pooled. A week not ended reads "not yet", never 0.
func activationRetentionMarkdown(b *strings.Builder, ar *ActivationRetention) {
	fmt.Fprintf(b, "New people (first `session_started` in the week) split into activated within %d h (\"Activation in the first day\") and not activated, "+
		"and how many of each had any event in each later week — **%s**: activation and staying may share a cause.\n\n", ar.WindowHours, ar.Note)
	b.WriteString("| Cohort | Group | People |")
	for j := 1; j <= ActivationReturnWeeks; j++ {
		fmt.Fprintf(b, " +%d |", j)
	}
	b.WriteString("\n|---|---|---:|" + strings.Repeat("---:|", ActivationReturnWeeks) + "\n")
	var empty, nobody []string
	for _, c := range ar.Weeks {
		switch {
		case c.NoEvents:
			empty = append(empty, c.Week)
			continue
		case c.Activated.Users+c.NotActivated.Users == 0:
			nobody = append(nobody, c.Week)
			continue
		}
		for _, g := range []struct {
			name string
			ReturnGroup
		}{{"activated", c.Activated}, {"not activated", c.NotActivated}} {
			people := fmt.Sprint(g.Users)
			if g.Note != "" {
				people += fmt.Sprintf(" (%s: under %d)", g.Note, ar.MinUsers)
			}
			fmt.Fprintf(b, "| %s | %s | %s |", c.Week, g.name, people)
			for _, r := range g.Returns {
				b.WriteString(" " + returnCell(r) + " |")
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\nPooled over the cohorts above whose later week has ended and had events:\n\n")
	b.WriteString("| Week after | Cohorts | Activated back | Not activated back |\n|---|---:|---|---|\n")
	side := func(n, of int, v *float64, note string) string {
		if note != "" {
			return fmt.Sprintf("%d of %d (%s)", n, of, note)
		}
		return fmt.Sprintf("%d of %d (%s)", n, of, fmtPct(v))
	}
	for _, p := range ar.Pooled {
		fmt.Fprintf(b, "| +%d | %d | %s | %s |\n", p.Offset, p.Cohorts,
			side(p.ActivatedBack, p.Activated, p.ActivatedPct, p.ActivatedNote),
			side(p.NotActivatedBack, p.NotActivated, p.NotActivatedPct, p.NotActivatedNote))
	}
	fmt.Fprintf(b, "\n%s = that week has not ended; no events = no event at all that week (left out, not zero). "+
		"A group under %d people is %s: counts, no share. No alert is raised on this measure.\n\n", NotYet, ar.MinUsers, TooFew)
	if len(empty) > 0 {
		fmt.Fprintf(b, "Weeks with no events, left out (not zero): %s\n\n", strings.Join(empty, ", "))
	}
	if len(nobody) > 0 {
		fmt.Fprintf(b, "Weeks with no new person: %s\n\n", strings.Join(nobody, ", "))
	}
}

// deviceSplitMarkdown is the device split (#967): per device of the first
// session, the week's activation and the pooled return in weeks +1 … +4.
func deviceSplitMarkdown(b *strings.Builder, ds *DeviceSplit) {
	fmt.Fprintf(b, "Each person's device is the `viewport` of their first `session_started` ever (phone < 640 px, tablet < 1024 px, desktop), "+
		"fixed for them. New people of %s, activated within %d h (\"Activation in the first day\"); "+
		"back = any event in week +1 … +%d, pooled over the %d cohorts of \"Retention by activation\" — **%s**: the device and staying may share a cause.\n\n",
		ds.Week, ds.WindowHours, ActivationReturnWeeks, ds.Cohorts, ds.Note)
	b.WriteString("| Device | New people | Opened the Overview | Activated | Share | Median minutes |")
	for j := 1; j <= ActivationReturnWeeks; j++ {
		fmt.Fprintf(b, " Back +%d |", j)
	}
	b.WriteString("\n|---|---:|---:|---:|---|---:|" + strings.Repeat("---|", ActivationReturnWeeks) + "\n")
	for _, g := range ds.Groups {
		share, med := fmtPct(g.Pct), "—"
		if g.Note != "" {
			share = fmt.Sprintf("— (%s: under %d new people)", g.Note, ds.MinUsers)
		}
		if g.MedianMinutes != nil {
			med = fmt.Sprintf("%.1f", *g.MedianMinutes)
		}
		fmt.Fprintf(b, "| %s | %d | %d | %d | %s | %s |", g.Device, g.Users, g.Overview, g.Activated, share, med)
		for _, r := range g.Returns {
			cell := "—"
			switch {
			case r.Base > 0 && r.Note != "":
				cell = fmt.Sprintf("%d of %d (%s)", r.Back, r.Base, r.Note)
			case r.Base > 0:
				cell = fmt.Sprintf("%d of %d (%s)", r.Back, r.Base, fmtPct(r.Pct))
			}
			b.WriteString(" " + cell + " |")
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "\nA group under %d people is %s: counts, no share and no median. — = no one of that device in a cohort whose later week has ended; "+
		"a week with no event at all is left out, never counted as zero. No alert is raised on this measure.\n\n", ds.MinUsers, TooFew)
}

// returnCell is one later week of a group: "n (share)", "n" without a
// share, or why there is no count.
func returnCell(r WeekReturn) string {
	switch {
	case r.NotYet:
		return NotYet
	case r.NoEvents:
		return "no events"
	case r.Pct == nil:
		return fmt.Sprint(r.Users)
	}
	return fmt.Sprintf("%d (%s)", r.Users, fmtPct(r.Pct))
}

// northStarMarkdown is PRD §7's north star (#801): counts and a share only.
func northStarMarkdown(b *strings.Builder, ns *NorthStar, src string) {
	fmt.Fprintf(b, "## North star: monthly active accounts with a strategy running (Q1)\n\n%s\n\n", src)
	files := "none found"
	if len(ns.Files) > 0 {
		files = "`" + strings.Join(ns.Files, "`, `") + "`"
	}
	fmt.Fprintf(b, "Window: the %d days from %s to %s UTC (end excluded). Running: %s; files read: %s.\n\n",
		MonthDays, ns.From.Format(time.DateOnly), ns.To.Format(time.DateOnly), ns.Running, files)
	share := fmtPct(ns.ActiveSharePct)
	if ns.Note != "" {
		share = fmt.Sprintf("— (%s: %d people with a visit, under %d)", ns.Note, ns.People, NorthStarMinPeople)
	}
	b.WriteString("| Monthly active accounts | Visits without a running strategy | Running without visits | Environments | People with a visit | Share active |\n")
	b.WriteString("|---:|---:|---:|---:|---:|---|\n")
	fmt.Fprintf(b, "| %d | %d | %d | %d | %d | %s |\n\n", ns.Active, ns.VisitsNotRunning, ns.RunningNoVisits, ns.Environments, ns.People, share)
	list := func(v []string) string {
		if len(v) == 0 {
			return "none"
		}
		return strings.Join(v, ", ")
	}
	fmt.Fprintf(b, "Active: %s · visits without a running strategy: %s · running without visits: %s\n\n",
		list(ns.ActiveEnvs), list(ns.VisitsNotRunningEnvs), list(ns.RunningNoVisitsEnvs))
	b.WriteString("An environment (one Deribit account) is active when it has at least one strategy-running day and at least one `session_started` in the window. " +
		"Share = active ÷ environments with a visit or a running day.\n\n")
}

// surveyMarkdown is the survey tally (#342): coded answers only.
func surveyMarkdown(b *strings.Builder, s *Survey) {
	if s == nil {
		fmt.Fprintf(b, "Survey: %s.\n\n", NoSurveyAnswers)
		return
	}
	b.WriteString("| Survey | Shown | Answered | Dismissed | Response rate |\n|---|---:|---:|---:|---:|\n")
	for _, f := range s.Surveys {
		fmt.Fprintf(b, "| %s | %d | %d | %d | %s |\n", f.ID, f.Shown, f.Answered, f.Dismissed, fmtPct(f.ResponsePct))
	}
	b.WriteString("\n")
	n := s.NPS
	score := "too few answers"
	if n.Score != nil {
		score = fmt.Sprintf("%.0f", *n.Score)
	}
	fmt.Fprintf(b, "NPS answers: %d · promoters (9–10): %d · passives (7–8): %d · detractors (0–6): %d · NPS: %s (given from %d answers)\n\n",
		n.Answers, n.Promoters, n.Passives, n.Detractors, score, NPSMinAnswers)
	countTable(b, "NPS why (reason_code)", s.Why)
	countTable(b, "What we do best (9–10)", s.WhyBest)
	countTable(b, "What to improve first (0–8)", s.WhyImprove)
	countTable(b, "Came for", s.CameFor)
	countTable(b, "Hardest to find", s.HardestToFind)
	if len(s.TopExit) == 0 {
		b.WriteString("Exit reasons: none\n\n")
	} else {
		b.WriteString("Top exit reasons:\n\n")
		for i, c := range s.TopExit {
			fmt.Fprintf(b, "%d. %s — %d\n", i+1, c.Code, c.Count)
		}
		fmt.Fprintf(b, "\n%s\n\n", OwnerLine)
		countTable(b, "Exit reason (reason_code)", s.ExitReasons)
	}
	if s.Miscoded > 0 {
		fmt.Fprintf(b, "Answers with a code their survey does not ask, counted under other: %d\n\n", s.Miscoded)
	}
}

func sourceLine(s Source) string {
	file := s.File
	if file == "" {
		file = "(events)"
	}
	switch {
	case s.Missing:
		return fmt.Sprintf("Source: `%s` — the file does not exist.", file)
	case s.First == nil:
		return fmt.Sprintf("Source: `%s` — no accepted event in the file.", file)
	}
	return fmt.Sprintf("Source: `%s`, accepted events from %s to %s UTC.", file,
		s.First.Format(time.RFC3339), s.Last.Format(time.RFC3339))
}

func countTable(b *strings.Builder, head string, m map[string]int) {
	if len(m) == 0 {
		fmt.Fprintf(b, "%s: none\n\n", head)
		return
	}
	fmt.Fprintf(b, "| %s | Count |\n|---|---:|\n", head)
	for _, k := range sortedKeys(m) {
		fmt.Fprintf(b, "| %s | %d |\n", k, m[k])
	}
	b.WriteString("\n")
}

func writeEducation(b *strings.Builder, e *Education) {
	if e.NoData {
		b.WriteString("No data yet: " + e.Why + "\n\n")
		return
	}
	per := func(v *float64) string {
		if v == nil {
			return "—"
		}
		return fmt.Sprintf("%.2f", *v)
	}
	fmt.Fprintf(b, "Active people: %d · tips opened per person: %s · videos played per person: %s · video completion: %s\n\n",
		e.ActivePeople, per(e.TipsPerPerson), per(e.VideosPerPerson), fmtPct(e.VideoCompletionPct))
	fmt.Fprintf(b, "Resolved by a tip or video: %d of %d answers · by the assistant: %d of %d · share of resolved help from tips and videos: %s\n\n",
		e.TipVideoResolved, e.TipVideoAnswers, e.AssistantResolved, e.AssistantAnswers, fmtPct(e.ResolvedByTipVideoPct))
	tipTable := func(head string, tips []TipCount) {
		m := map[string]int{}
		for _, t := range tips {
			m[t.Tip] = t.Count
		}
		countTable(b, head, m)
	}
	tipTable("Tip opened, no question after", e.NoFollowUp)
	tipTable("Tip opened, then an assistant question (rewrite candidates)", e.FollowedByQuestion)
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func fmtPct(p *float64) string {
	if p == nil {
		return "—"
	}
	return fmt.Sprintf("%.0f %%", *p)
}
