package tests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"optionsbot/internal/usage"
)

// Device split (#967, event-plan.md §10): the week's activation and the
// weeks +1 … +4 return per device of the first session_started ever.
// Reported as 2026-W43.

// deviceStart is person n's session_started at ts on viewport (none when "").
func deviceStart(t *testing.T, n int, ts time.Time, viewport string) string {
	props := map[string]any{"entry_screen": "monitor"}
	if viewport != "" {
		props["viewport"] = viewport
	}
	return usageLine(t, "session_started", ts, n, props)
}

// deviceActivate is person n opening the Overview, then the worst-case page.
func deviceActivate(t *testing.T, n int, t0 time.Time) []string {
	return []string{
		usageLine(t, "screen_viewed", t0.Add(time.Minute), n, map[string]any{"screen": "overview"}),
		usageLine(t, "screen_viewed", t0.Add(3*time.Minute), n, map[string]any{"screen": "worst_case"}),
	}
}

func deviceReport(t *testing.T, lines []string) (usage.Report, []string) {
	t.Helper()
	w := usageWeek(t, "2026-W43")
	r, paths, err := usage.Run(writeUsageEvents(t, lines), w.From, w.To, w.Label, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if r.DeviceSplit == nil || r.DeviceSplit.Week != "2026-W43" {
		t.Fatalf("device split = %+v, want the 2026-W43 week", r.DeviceSplit)
	}
	return r, paths
}

func deviceGroup(t *testing.T, r usage.Report, device string) usage.DeviceGroup {
	t.Helper()
	for _, g := range r.DeviceSplit.Groups {
		if g.Device == device {
			return g
		}
	}
	t.Fatalf("no %s group in %+v", device, r.DeviceSplit.Groups)
	return usage.DeviceGroup{}
}

func deviceMarkdown(t *testing.T, r usage.Report) string {
	t.Helper()
	var md strings.Builder
	if err := usage.Markdown(&md, r); err != nil {
		t.Fatal(err)
	}
	s := md.String()
	i := strings.Index(s, "## Device split")
	if i < 0 {
		t.Fatalf("no Device split section:\n%s", s)
	}
	s = s[i:]
	if j := strings.Index(s[3:], "\n## "); j >= 0 {
		s = s[:j+3]
	}
	return s
}

func TestUsageDevice_ScenarioPhoneStartCountedAsPhone(t *testing.T) {
	w38 := usageWeek(t, "2026-W38").From
	w43 := usageWeek(t, "2026-W43").From
	day := 24 * time.Hour
	// Person 1 starts on a phone in W38, then opens the desktop in W39 … W42.
	lines := []string{deviceStart(t, 1, w38.Add(time.Hour), "phone")}
	for j := 1; j <= 4; j++ {
		lines = append(lines, deviceStart(t, 1, w38.Add(time.Duration(j)*7*day+2*time.Hour), "desktop"))
	}
	// Person 2 starts on a phone in W43, activates, then a desktop session the same week.
	t0 := w43.Add(5 * time.Hour)
	lines = append(lines, deviceStart(t, 2, t0, "phone"))
	lines = append(lines, deviceActivate(t, 2, t0)...)
	lines = append(lines, deviceStart(t, 2, t0.Add(48*time.Hour), "desktop"))

	r, _ := deviceReport(t, lines)
	phone, desktop := deviceGroup(t, r, "phone"), deviceGroup(t, r, "desktop")
	if phone.Users != 1 || phone.Overview != 1 || phone.Activated != 1 || desktop.Users != 0 {
		t.Errorf("W43 phone = %+v, desktop = %+v: want person 2 as phone, activated", phone, desktop)
	}
	for j, ret := range phone.Returns {
		if ret.Offset != j+1 || ret.Cohorts != 1 || ret.Base != 1 || ret.Back != 1 {
			t.Errorf("phone +%d = %+v, want W38's person back (1 of 1)", j+1, ret)
		}
		if ret.Pct != nil || ret.Note != usage.TooFew {
			t.Errorf("phone +%d of 1 person = %+v, want too few, no share", j+1, ret)
		}
	}
	for _, ret := range desktop.Returns {
		if ret.Base != 0 || ret.Back != 0 {
			t.Errorf("desktop +%d = %+v: the later desktop sessions must not move person 1", ret.Offset, ret)
		}
	}
	md := deviceMarkdown(t, r)
	for _, s := range []string{"## Device split (Q2, Q4, Q9)", "association, not proof",
		"| Device | New people | Opened the Overview | Activated | Share | Median minutes | Back +1 | Back +2 | Back +3 | Back +4 |",
		"| phone | 1 | 1 | 1 | — (too few to judge: under 10 new people) | — | 1 of 1 (too few to judge) |",
		"| desktop | 0 | 0 | 0 | — (too few to judge: under 10 new people) | — | — | — | — | — |"} {
		if !strings.Contains(md, s) {
			t.Errorf("markdown lacks %q:\n%s", s, md)
		}
	}
	if strings.Contains(md, "| unknown |") {
		t.Errorf("an empty unknown group is listed:\n%s", md)
	}
}

func TestUsageDevice_ScenarioSmallGroupGivesNoShare(t *testing.T) {
	w43 := usageWeek(t, "2026-W43").From
	var lines []string
	// 6 new people on tablet, 3 of them activated; 10 on desktop, 5 activated.
	for i := 0; i < 16; i++ {
		n, t0 := 10+i, w43.Add(time.Duration(i+1)*time.Hour)
		dev := "desktop"
		if i < 6 {
			dev = "tablet"
		}
		lines = append(lines, deviceStart(t, n, t0, dev))
		if i < 3 || (i >= 6 && i < 11) {
			lines = append(lines, deviceActivate(t, n, t0)...)
		}
	}
	r, _ := deviceReport(t, lines)
	tab := deviceGroup(t, r, "tablet")
	if tab.Users != 6 || tab.Activated != 3 || tab.Note != usage.TooFew || tab.Pct != nil || tab.MedianMinutes != nil {
		t.Errorf("tablet = %+v, want 3 of 6, too few, no share, no median", tab)
	}
	desk := deviceGroup(t, r, "desktop")
	if desk.Users != 10 || desk.Note != "" || desk.Pct == nil || *desk.Pct != 50 || desk.MedianMinutes == nil || *desk.MedianMinutes != 3 {
		t.Errorf("desktop = %+v, want 5 of 10 (50 %%), median 3 min", desk)
	}
	md := deviceMarkdown(t, r)
	for _, s := range []string{"| tablet | 6 | 3 | 3 | — (too few to judge: under 10 new people) | — |",
		"| desktop | 10 | 5 | 5 | 50 % | 3.0 |"} {
		if !strings.Contains(md, s) {
			t.Errorf("markdown lacks %q:\n%s", s, md)
		}
	}
}

func TestUsageDevice_ScenarioTotalsAgree(t *testing.T) {
	w43 := usageWeek(t, "2026-W43").From
	var lines []string
	devs := []string{"phone", "phone", "tablet", "desktop", "desktop", "desktop", ""}
	for i, d := range devs {
		lines = append(lines, deviceStart(t, 40+i, w43.Add(time.Duration(i+1)*time.Hour), d))
	}
	r, _ := deviceReport(t, lines)
	total := 0
	for _, g := range r.DeviceSplit.Groups {
		total += g.Users
	}
	week := r.Activation.Weeks[len(r.Activation.Weeks)-1]
	if total != week.Users || total != len(devs) {
		t.Errorf("groups add up to %d, activation's week has %d, want %d", total, week.Users, len(devs))
	}
	if g := deviceGroup(t, r, "unknown"); g.Users != 1 {
		t.Errorf("unknown = %+v, want the person without a viewport", g)
	}
}

func TestUsageDevice_WeekWithoutEventsLeftOut(t *testing.T) {
	// A W38 phone cohort of 10, back in +2 … +4; W39 (+1) has no event at all.
	w38 := usageWeek(t, "2026-W38").From
	week := 7 * 24 * time.Hour
	var lines []string
	for i := 0; i < 10; i++ {
		lines = append(lines, deviceStart(t, 60+i, w38.Add(time.Duration(i+1)*time.Hour), "phone"))
		for j := 2; j <= 4; j++ {
			if i < 4 {
				lines = append(lines, usageLine(t, "panel_expanded", w38.Add(time.Duration(j)*week+30*time.Hour), 60+i, map[string]any{"panel": "held"}))
			}
		}
	}
	lines = append(lines, deviceStart(t, 99, usageWeek(t, "2026-W43").From.Add(time.Hour), "desktop"))
	r, _ := deviceReport(t, lines)
	phone := deviceGroup(t, r, "phone")
	if p := phone.Returns[0]; p.Cohorts != 0 || p.Base != 0 {
		t.Errorf("phone +1 = %+v, want no base: W39 had no events", p)
	}
	if p := phone.Returns[1]; p.Base != 10 || p.Back != 4 || p.Pct == nil || *p.Pct != 40 {
		t.Errorf("phone +2 = %+v, want 4 of 10 (40 %%)", p)
	}
	if !strings.Contains(deviceMarkdown(t, r), "| phone | 0 | 0 | 0 | — (too few to judge: under 10 new people) | — | — | 4 of 10 (40 %) |") {
		t.Errorf("markdown lacks the phone row:\n%s", deviceMarkdown(t, r))
	}
}

func TestUsageDevice_ScenarioNoPersonalData(t *testing.T) {
	w43 := usageWeek(t, "2026-W43").From
	var lines []string
	for i := 0; i < 12; i++ {
		t0 := w43.Add(time.Duration(i+1) * time.Hour)
		lines = append(lines, deviceStart(t, 80+i, t0, "phone"))
		lines = append(lines, deviceActivate(t, 80+i, t0)...)
	}
	r, paths := deviceReport(t, lines)
	js, err := json.Marshal(r.DeviceSplit)
	if err != nil {
		t.Fatal(err)
	}
	own := []string{string(js), deviceMarkdown(t, r)}
	outputs := append([]string{}, own...)
	for _, p := range paths {
		outputs = append(outputs, readFile(t, p))
	}
	for _, out := range outputs {
		for n := 80; n < 92; n++ {
			if uid, sid := usageUser(n); strings.Contains(out, uid) || strings.Contains(out, sid) {
				t.Errorf("output holds person %d's id", n)
			}
		}
	}
	for _, out := range own {
		for _, bad := range []string{"user_id", "session_id", "amount", "usd"} {
			if strings.Contains(strings.ToLower(out), bad) {
				t.Errorf("the device split holds %q:\n%s", bad, out)
			}
		}
	}
}
