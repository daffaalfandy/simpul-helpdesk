package ticket

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
)

func TestEffectiveSLA(t *testing.T) {
	snap := SLASnapshot{Version: SnapshotVersion, ProjectSLA: sla.DefaultProjectSLA()}
	snap.PauseOnUAT = false
	tests := []struct {
		name       string
		p          sla.Priority
		typ        Type
		first      sla.Duration
		resolution sla.Duration
		calendar   sla.CalendarKind
	}{
		{"incident uses resolve", sla.P0, TypeIncident, sla.Duration{Value: 15, Unit: sla.UnitMinutes}, sla.Duration{Value: 4, Unit: sla.UnitHours}, sla.CalendarAlways},
		{"request uses deliver", sla.P1, TypeRequest, sla.Duration{Value: 30, Unit: sla.UnitMinutes}, sla.Duration{Value: 1, Unit: sla.UnitWorkingDays}, sla.CalendarBusinessHours},
		{"incident on business hours", sla.P1, TypeIncident, sla.Duration{Value: 30, Unit: sla.UnitMinutes}, sla.Duration{Value: 8, Unit: sla.UnitHours}, sla.CalendarBusinessHours},
	}
	for _, tt := range tests {
		got, err := snap.Effective(tt.p, tt.typ)
		if err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		want := EffectiveSLA{
			Priority: tt.p, FirstResponse: tt.first, Resolution: tt.resolution, Calendar: tt.calendar,
			PauseOnWaitingClient: true, PauseOnUAT: false,
		}
		if got != want {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, want)
		}
	}
	if _, err := snap.Effective("P9", TypeIncident); !errors.Is(err, ErrNoTarget) {
		t.Errorf("unknown priority: err = %v", err)
	}
}

// The clock picked when the ticket was opened replaces the project's for every priority, and a day
// becomes that clock's day.
func TestChosenCalendar(t *testing.T) {
	d := func(v int, u sla.Unit) sla.Duration { return sla.Duration{Value: v, Unit: u} }
	target := func(p sla.Priority, first, resolve, deliver sla.Duration, k sla.CalendarKind) sla.ProjectTarget {
		return sla.ProjectTarget{Priority: p, FirstResponse: first, Resolve: resolve, Deliver: deliver, Calendar: k}
	}
	project := sla.ProjectSLA{Targets: []sla.ProjectTarget{
		target(sla.P0, d(15, sla.UnitMinutes), d(1, sla.UnitWorkingDays), d(2, sla.UnitDays), sla.CalendarAlways),
		target(sla.P2, d(1, sla.UnitDays), d(2, sla.UnitWorkingDays), d(8, sla.UnitHours), sla.CalendarBusinessHours),
	}}
	const none = sla.CalendarKind("")
	tests := []struct {
		name       string
		choose     sla.CalendarKind // when the ticket is opened as P2
		p          sla.Priority     // the priority read
		typ        Type
		first      sla.Duration
		resolution sla.Duration
		calendar   sla.CalendarKind
		chosen     bool
	}{
		{"no choice keeps the project's units", none, sla.P2, TypeIncident, d(1, sla.UnitDays), d(2, sla.UnitWorkingDays), sla.CalendarBusinessHours, false},
		{"the default is no choice", sla.CalendarBusinessHours, sla.P2, TypeIncident, d(1, sla.UnitDays), d(2, sla.UnitWorkingDays), sla.CalendarBusinessHours, false},
		{"the default follows the project to P0", sla.CalendarBusinessHours, sla.P0, TypeIncident, d(15, sla.UnitMinutes), d(1, sla.UnitWorkingDays), sla.CalendarAlways, false},
		{"24 hours: working days become days", sla.CalendarAlways, sla.P2, TypeIncident, d(1, sla.UnitDays), d(2, sla.UnitDays), sla.CalendarAlways, true},
		{"24 hours: hours stay hours", sla.CalendarAlways, sla.P2, TypeRequest, d(1, sla.UnitDays), d(8, sla.UnitHours), sla.CalendarAlways, true},
		{"the choice stays on another priority", sla.CalendarAlways, sla.P0, TypeIncident, d(15, sla.UnitMinutes), d(1, sla.UnitDays), sla.CalendarAlways, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			snap := SLASnapshot{Version: SnapshotVersion, ProjectSLA: project}
			if tt.choose != none {
				if err := snap.Choose(tt.choose, sla.P2); err != nil {
					t.Fatal(err)
				}
			}
			got, err := snap.Effective(tt.p, tt.typ)
			if err != nil {
				t.Fatal(err)
			}
			want := EffectiveSLA{Priority: tt.p, FirstResponse: tt.first, Resolution: tt.resolution, Calendar: tt.calendar, CalendarChosen: tt.chosen}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}

	// Working hours on a 24/7 priority: days become working days.
	snap := SLASnapshot{ProjectSLA: project}
	if err := snap.Choose(sla.CalendarBusinessHours, sla.P0); err != nil {
		t.Fatal(err)
	}
	if got, _ := snap.Effective(sla.P0, TypeRequest); got.Resolution != d(2, sla.UnitWorkingDays) || got.Calendar != sla.CalendarBusinessHours {
		t.Errorf("working hours on P0 = %+v", got)
	}
	if err := snap.Choose(sla.CalendarAlways, "P9"); !errors.Is(err, ErrNoTarget) {
		t.Errorf("unknown priority: err = %v", err)
	}
}

// TestSnapshotJSON guards the stored form: tickets.sla_snapshot holds this JSON (and migration
// 00005 writes it), so renaming a tag on SLASnapshot or the sla types breaks stored tickets.
func TestSnapshotJSON(t *testing.T) {
	snap := SLASnapshot{
		Version: SnapshotVersion, ProjectID: uuid.MustParse("019a0000-0000-7000-8000-000000000001"),
		ProjectName: "e-Office",
		ProjectSLA: sla.ProjectSLA{
			Targets: []sla.ProjectTarget{{
				Priority:      sla.P2,
				FirstResponse: sla.Duration{Value: 2, Unit: sla.UnitHours},
				Resolve:       sla.Duration{Value: 2, Unit: sla.UnitWorkingDays},
				Deliver:       sla.Duration{Value: 3, Unit: sla.UnitDays},
				Calendar:      sla.CalendarBusinessHours,
			}},
			ProjectSettings: sla.ProjectSettings{
				PauseOnWaitingClient: true, PauseOnUAT: false, AtRiskPercent: sla.AtRiskThreeQuarters,
				NotifySupervisorOnBreach: true, NotifyPicOnP0Breach: false,
			},
		},
	}
	const golden = `{"version":2,"projectId":"019a0000-0000-7000-8000-000000000001","projectName":"e-Office",` +
		`"targets":[{"priority":"P2","firstResponse":{"value":2,"unit":"h"},"resolve":{"value":2,"unit":"wd"},` +
		`"deliver":{"value":3,"unit":"d"},"calendar":"business_hours"}],"pauseOnWaitingClient":true,"pauseOnUat":false,` +
		`"atRiskPercent":75,"notifySupervisorOnBreach":true,"notifyPicOnP0Breach":false}`
	b, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != golden {
		t.Fatalf("JSON changed:\n got %s\nwant %s", b, golden)
	}
	var back SLASnapshot
	if err := json.Unmarshal([]byte(golden), &back); err != nil {
		t.Fatal(err)
	}
	if back.ProjectName != snap.ProjectName || back.Targets[0] != snap.Targets[0] || back.ProjectSettings != snap.ProjectSettings {
		t.Fatalf("round trip = %+v", back)
	}

	// A chosen clock is one more key; without one the JSON is as it always was.
	if err := snap.Choose(sla.CalendarAlways, sla.P2); err != nil {
		t.Fatal(err)
	}
	chosen := strings.Replace(golden, `"targets":`, `"chosenCalendar":"always","targets":`, 1)
	if b, err := json.Marshal(snap); err != nil || string(b) != chosen {
		t.Fatalf("JSON with a chosen clock:\n got %s\nwant %s (%v)", b, chosen, err)
	}
}
