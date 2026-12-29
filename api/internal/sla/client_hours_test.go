package sla_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

var workweek = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}

// A client's own hours change only its tickets' clocks, keep the organization's holidays, and can
// be given back.
func TestClientHours(t *testing.T) {
	ctx := context.Background()
	jobs := &queued{}
	st := testdb.New(t)
	svc, org := sla.NewService(st, jobs), testdb.Organization(t, st)
	client := func(name string) uuid.UUID {
		t.Helper()
		id, err := st.Q().UpsertClient(ctx, db.UpsertClientParams{OrganizationID: org, Name: name})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	early, usual := client("Early office"), client("Usual office")
	holiday, _ := calendar.ParseDate("2026-11-18") // Wednesday
	if _, err := svc.CreateHoliday(ctx, actor, org, holiday, "Test holiday"); err != nil {
		t.Fatal(err)
	}
	jobs.args = nil

	jkt, _ := time.LoadLocation("Asia/Jakarta")
	at := func(day, hour int) time.Time { return time.Date(2026, time.November, day, hour, 0, 0, 0, jkt) }
	// Four working hours from Tuesday 13:00.
	due := func(id uuid.UUID) time.Time {
		t.Helper()
		s, err := svc.Schedules(ctx, org)
		if err != nil {
			t.Fatal(err)
		}
		return s.For(id).For(sla.CalendarBusinessHours).Add(at(17, 13), 4*time.Hour)
	}
	hours := sla.HoursInput{Weekdays: workweek, Opens: 7 * time.Hour, Closes: 15 * time.Hour}
	if err := svc.SetClientHours(ctx, actor, org, early, &hours); err != nil {
		t.Fatal(err)
	}
	if got, want := due(early), at(19, 9); !got.Equal(want) {
		t.Errorf("07:00–15:00 client: due %s, want %s (Wednesday is a holiday)", got, want)
	}
	if got, want := due(usual), at(17, 17); !got.Equal(want) {
		t.Errorf("client on the organization's hours: due %s, want %s", got, want)
	}
	h, err := svc.ClientHours(ctx, org, early)
	if err != nil || h.WorkingDay() != 8*time.Hour || h.Timezone != "Asia/Jakarta" {
		t.Errorf("client hours = %+v, %v", h, err)
	}
	all, err := svc.Schedules(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	if got := all.ShortestWorkingDay(); got != 8*time.Hour {
		t.Errorf("shortest working day = %s, want the client's 8h", got)
	}
	if len(jobs.args) != 1 || jobs.args[0] != (sla.RecomputeArgs{OrganizationID: org, ClientID: early}) {
		t.Errorf("queued = %+v, want one recompute of this client's tickets", jobs.args)
	}

	// The same hours again change nothing.
	if err := svc.SetClientHours(ctx, actor, org, early, &hours); err != nil || len(jobs.args) != 1 {
		t.Errorf("saving the same hours: err %v, queued %+v", err, jobs.args)
	}
	if err := svc.SetClientHours(ctx, actor, org, usual, nil); err != nil || len(jobs.args) != 1 {
		t.Errorf("clearing hours that aren't set: err %v, queued %+v", err, jobs.args)
	}
	// Back to the organization's.
	if err := svc.SetClientHours(ctx, actor, org, early, nil); err != nil {
		t.Fatal(err)
	}
	if got, want := due(early), at(17, 17); !got.Equal(want) || len(jobs.args) != 2 {
		t.Errorf("after giving the hours back: due %s, want %s; queued %+v", got, want, jobs.args)
	}

	bad := sla.HoursInput{Weekdays: workweek, Opens: 15 * time.Hour, Closes: 7 * time.Hour}
	if err := svc.SetClientHours(ctx, actor, org, early, &bad); !apperr.IsCode(err, apperr.CodeInvalidBusinessHours) {
		t.Errorf("closing before opening: err = %v", err)
	}
	if err := svc.SetClientHours(ctx, actor, org, uuid.New(), &hours); !apperr.IsCode(err, apperr.CodeNotFound) {
		t.Errorf("unknown client: err = %v", err)
	}
}
