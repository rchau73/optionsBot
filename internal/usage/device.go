package usage

import "time"

// Device split (#967, event-plan.md §10): do people who start on a phone
// activate and come back as often as people on a desktop? A person's device
// is the `viewport` of their first session_started ever, fixed for them:
// later sessions on other devices do not change it. From events the plan
// already collects (no new event or property), counts and shares only, never
// a user id. An association, not proof; no alert reads it.

// The device groups, in the plan's order (§4: phone < 640 px, tablet < 1024 px).
const (
	DevicePhone   = "phone"
	DeviceTablet  = "tablet"
	DeviceDesktop = "desktop"
	// DeviceUnknown: a first session_started without a viewport. Listed only
	// when someone is in it, so the groups always add up to the total.
	DeviceUnknown = "unknown"
)

// Devices are the groups always listed, in order.
var Devices = []string{DevicePhone, DeviceTablet, DeviceDesktop}

// DeviceSplit is the report's week's activation (§8's rule, unchanged) per
// device, and each device's return in weeks +1 … +ActivationReturnWeeks
// pooled over the same cohorts as "Retention by activation" (§9).
type DeviceSplit struct {
	Week        string        `json:"week"`
	Groups      []DeviceGroup `json:"groups"`
	WindowHours int           `json:"window_hours"` // ActivationWindow
	MinUsers    int           `json:"min_users"`    // ActivationMinUsers: a group's share is given from this many people
	Cohorts     int           `json:"cohorts"`      // ActivationWeeks: cohorts the returns pool
	Note        string        `json:"note"`         // AssociationNote
}

// DeviceGroup is one device: the week's new people on it and how far they
// got, then the pooled return of every cohort's people on it.
type DeviceGroup struct {
	Device        string         `json:"device"`
	Users         int            `json:"users"`     // new people of the week
	Overview      int            `json:"overview"`  // … who opened the Overview within the window
	Activated     int            `json:"activated"` // … and then did an activating step
	Pct           *float64       `json:"pct,omitempty"`
	MedianMinutes *float64       `json:"median_minutes,omitempty"`
	Note          string         `json:"note,omitempty"` // TooFew under MinUsers new people: no share, no median
	Returns       []DeviceReturn `json:"returns"`        // weeks +1 … +ActivationReturnWeeks
}

// DeviceReturn is one later week of a device, pooled over the cohorts whose
// week and that later week both had events and the later week has ended.
type DeviceReturn struct {
	Offset  int      `json:"offset"`
	Cohorts int      `json:"cohorts"` // cohorts with people on this device pooled
	Base    int      `json:"base"`    // their people on this device
	Back    int      `json:"back"`    // … with any event in the later week
	Pct     *float64 `json:"pct,omitempty"`
	Note    string   `json:"note,omitempty"` // TooFew under MinUsers people in the base
}

// firstDevices maps each user to the viewport of their first session_started
// (DeviceUnknown when it has none). Events are sorted by time, so the first
// one seen is the one firstStarts keeps.
func firstDevices(past []Event) map[string]string {
	dev := map[string]string{}
	for _, e := range past {
		if e.Name != "session_started" {
			continue
		}
		if _, ok := dev[e.UserID]; ok {
			continue
		}
		d, _ := e.Props["viewport"].(string)
		if d == "" {
			d = DeviceUnknown
		}
		dev[e.UserID] = d
	}
	return dev
}

// buildDeviceSplit measures the week from `from` and the cohorts of it and
// the ActivationWeeks-1 weeks before (7-day steps, as buildActivation) from
// the events before `to`, which are sorted by time.
func buildDeviceSplit(past []Event, from, to time.Time) *DeviceSplit {
	const week = 7 * 24 * time.Hour
	first := firstStarts(past)
	device := firstDevices(past)
	people := activationProgress(past, first)
	ds := &DeviceSplit{Week: weekLabel(from), WindowHours: int(ActivationWindow / time.Hour), MinUsers: ActivationMinUsers,
		Cohorts: ActivationWeeks, Note: AssociationNote}
	order := append(append([]string{}, Devices...), DeviceUnknown)
	groups := map[string]*DeviceGroup{}
	for _, d := range order {
		g := &DeviceGroup{Device: d}
		for j := 1; j <= ActivationReturnWeeks; j++ {
			g.Returns = append(g.Returns, DeviceReturn{Offset: j})
		}
		groups[d] = g
	}

	// The report's week: §8's rule per device.
	minutes := map[string][]float64{}
	for u, t0 := range first {
		if t0.Before(from) || !t0.Before(from.Add(week)) {
			continue
		}
		d := device[u]
		g := groups[d]
		g.Users++
		p := people[u]
		if p == nil || !p.overview {
			continue
		}
		g.Overview++
		if p.activated {
			g.Activated++
			minutes[d] = append(minutes[d], p.minutes)
		}
	}

	// Returns: each cohort with events, each later week that has ended and
	// had events, its people per device (§9's pooling).
	for k := -(ActivationWeeks - 1); k <= 0; k++ {
		start := from.Add(time.Duration(k) * week)
		if !anyEventIn(past, start, start.Add(week)) {
			continue
		}
		members := map[string]map[string]bool{}
		for u, t0 := range first {
			if t0.Before(start) || !t0.Before(start.Add(week)) {
				continue
			}
			d := device[u]
			if members[d] == nil {
				members[d] = map[string]bool{}
			}
			members[d][u] = true
		}
		if len(members) == 0 {
			continue
		}
		for j := 1; j <= ActivationReturnWeeks; j++ {
			ws, we := start.Add(time.Duration(j)*week), start.Add(time.Duration(j+1)*week)
			if we.After(to) || !anyEventIn(past, ws, we) {
				continue
			}
			back := usersIn(past, ws, we)
			for d, set := range members {
				r := &groups[d].Returns[j-1]
				r.Cohorts++
				r.Base += len(set)
				r.Back += countIn(back, set)
			}
		}
	}

	for _, d := range order {
		g := groups[d]
		if d == DeviceUnknown && g.Users == 0 && !anyBase(g.Returns) {
			continue
		}
		if g.Users < ActivationMinUsers {
			g.Note = TooFew
		} else {
			g.Pct = pct(g.Activated, g.Users)
			if m := minutes[d]; len(m) > 0 {
				v := median(m)
				g.MedianMinutes = &v
			}
		}
		for i := range g.Returns {
			r := &g.Returns[i]
			r.Pct, r.Note = shareOrTooFew(r.Back, r.Base)
		}
		ds.Groups = append(ds.Groups, *g)
	}
	return ds
}

func anyBase(rs []DeviceReturn) bool {
	for _, r := range rs {
		if r.Base > 0 {
			return true
		}
	}
	return false
}
