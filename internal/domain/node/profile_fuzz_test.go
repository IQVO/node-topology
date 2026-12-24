package node

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// FuzzNewOperationalProfileJSON: any declaration, however malformed, either is refused or yields a profile whose
// invariants hold (strictly ascending ISO holidays, every cutoff inside the hours of each day it applies to, valid
// HH:mm everywhere) and that re-validates to itself. Never panics.
func FuzzNewOperationalProfileJSON(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`,
		`{"Revision":1,"Timezone":"America/Sao_Paulo","OperatingHours":{"monday":{"Start":"06:00","End":"22:00"}},"Holidays":["2026-12-25"],"HandlingTimeMinutes":60,"Cutoffs":[{"LocalTime":"11:00"}],"ThroughputCap":{"Value":1,"TimeUnit":"HOUR","Unit":"ORDER"},"DeclaredBy":"VENDOR"}`,
		`{"Revision":1,"Timezone":"UTC","OperatingHours":{"monday":{"Start":"06:00","End":"22:00"}},"Holidays":["2026-02-30","2026-01-01","2026-01-01"],"ThroughputCap":{"Value":1,"TimeUnit":"DAY","Unit":"ORDER"},"DeclaredBy":"NETWORK_OPS"}`,
		`{"Revision":2147483648,"Cutoffs":[{"LocalTime":"24:00","Days":["monday","monday"]}]}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var d ProfileDeclaration
		if json.Unmarshal(raw, &d) != nil {
			t.Skip()
		}
		p, err := NewOperationalProfile(d, time.Unix(0, 0))
		if err != nil {
			return
		}
		propProfileInvariants(t, p)
		if again, err := NewOperationalProfile(p.ProfileDeclaration, p.DeclaredAt); err != nil || !reflect.DeepEqual(again, p) {
			t.Fatalf("re-validating an accepted profile changed it or failed: %v", err)
		}
	})
}

// FuzzRestoreSnapshotJSON: a persisted row, however corrupt, never panics Restore; a row it accepts snapshots back to
// itself and restores again (a corrupt row can never become a live aggregate, a live one can always be saved).
func FuzzRestoreSnapshotJSON(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`,
		`{"ID":"n1","Type":"DELIVERY_STATION","Operator":"NETWORK","RegionID":"r1","Timezone":"America/Sao_Paulo","Location":{"PostalCode":"01550","CountryCode":"BR"},"Status":"PROPOSED","Version":1}`,
		`{"ID":"n1","Type":"DELIVERY_STATION","Operator":"NETWORK","RegionID":"r1","Timezone":"UTC","Location":{"PostalCode":"1","CountryCode":"BR","Lat":1,"Lon":2},"Status":"ACTIVE","ActivatedAt":"2026-10-22T12:00:00Z","Version":2}`,
		`{"ID":"n1","Type":"FULFILLMENT_CENTER","Operator":"VENDOR","Vendor":{"VendorID":"v","VendorNodeCode":"c"},"RegionID":"r1","Timezone":"UTC","Location":{"PostalCode":"1","CountryCode":"BR"},"Status":"ACTIVE","ActivatedAt":"2026-10-22T12:00:00Z","Version":1}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var s Snapshot
		if json.Unmarshal(raw, &s) != nil {
			t.Skip()
		}
		n, err := Restore(s)
		if err != nil {
			return
		}
		snap := n.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("an accepted row does not restore from its own snapshot: %v", err)
		}
	})
}

// FuzzTimeOfDayAndTimezoneShapes: the HH:mm and timezone validators never panic on any string and agree with their
// documented shapes; Minutes of a valid HH:mm is inside the day.
func FuzzTimeOfDayAndTimezoneShapes(f *testing.F) {
	for _, s := range []string{"", "00:00", "23:59", "24:00", "2:00", "12:60", "America/Sao_Paulo", "/x", "a//b", "a/", "Etc/GMT+3", "é"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := TimeOfDay(s).Valid(), timeShape.MatchString(s); got != want {
			t.Fatalf("TimeOfDay(%q).Valid() = %v, shape says %v", s, got, want)
		}
		if TimeOfDay(s).Valid() {
			if m := TimeOfDay(s).Minutes(); m < 0 || m >= 24*60 || propClock(m) != TimeOfDay(s) {
				t.Fatalf("Minutes(%q) = %d does not round-trip", s, m)
			}
		}
		if got, want := validTimezone(s), len(s) <= MaxTimezone && timezoneShape.MatchString(s); got != want {
			t.Fatalf("validTimezone(%q) = %v, shape says %v", s, got, want)
		}
	})
}

// propProfileInvariants states the documented rules of an accepted profile on their own, not by calling the validators
// that enforce them: ISO holidays strictly ascending, HH:mm everywhere, every cutoff inside the hours of each day it
// applies to, no two cutoffs at one time on a shared day.
func propProfileInvariants(t *testing.T, p OperationalProfile) {
	t.Helper()
	if !propHolidaysOrdered(p.Holidays) {
		t.Fatalf("accepted holidays %v", p.Holidays)
	}
	for day, h := range p.OperatingHours {
		if !day.Valid() || !h.Start.Valid() || !h.End.Valid() || h.Start.Minutes() >= h.End.Minutes() {
			t.Fatalf("accepted operating hours %v on %q", h, day)
		}
	}
	for i, c := range p.Cutoffs {
		if !propCutoffInsideHours(c, p.OperatingHours) {
			t.Fatalf("accepted cutoff %+v outside the operating hours %v", c, p.OperatingHours)
		}
		for _, o := range p.Cutoffs[:i] {
			if o.LocalTime == c.LocalTime && propShareDay(o, c, p.OperatingHours) {
				t.Fatalf("accepted two cutoffs at %s on a shared day", c.LocalTime)
			}
		}
	}
}

// propHolidaysOrdered: every holiday is a real ISO date written canonically, strictly ascending.
func propHolidaysOrdered(holidays []string) bool {
	for i, h := range holidays {
		if d, err := time.Parse("2006-01-02", h); err != nil || d.Format("2006-01-02") != h || i > 0 && h <= holidays[i-1] {
			return false
		}
	}
	return true
}

// propCutoffInsideHours: the cutoff is a valid HH:mm and falls inside the opening hours of every day it applies to
// (every operating day when it names none, and there is at least one).
func propCutoffInsideHours(c CutoffSlot, h OperatingHours) bool {
	days := c.Days
	if len(days) == 0 {
		days = h.operatingDays()
	}
	if !c.LocalTime.Valid() || len(days) == 0 {
		return false
	}
	for _, d := range days {
		hours, open := h[d]
		if !open || c.LocalTime.Minutes() < hours.Start.Minutes() || c.LocalTime.Minutes() > hours.End.Minutes() {
			return false
		}
	}
	return true
}

func propShareDay(a, b CutoffSlot, h OperatingHours) bool {
	for _, d := range a.effectiveDays(h) {
		for _, e := range b.effectiveDays(h) {
			if d == e {
				return true
			}
		}
	}
	return false
}
