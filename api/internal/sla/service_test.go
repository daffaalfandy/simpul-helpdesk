package sla_test

import (
	"context"
	"os"
	"testing"
	"time"
	_ "time/tzdata"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/calendar"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Main(m)) }

var actor = audit.SystemActor(audit.ActorNameCLI)

// queued records the jobs an edit queues.
type queued struct {
	kinds []string
	args  []river.JobArgs
}

func (q *queued) InsertTx(_ context.Context, _ pgx.Tx, args river.JobArgs, _ *river.InsertOpts) (*rivertype.JobInsertResult, error) {
	q.kinds = append(q.kinds, args.Kind())
	q.args = append(q.args, args)
	return &rivertype.JobInsertResult{}, nil
}

// newService returns the service and the template's organization.
func newService(t *testing.T) (*sla.Service, uuid.UUID) {
	st := testdb.New(t)
	return sla.NewService(st, &queued{}), testdb.Organization(t, st)
}

// Every calendar edit queues a recompute of open tickets' clocks.
func TestCalendarEditsQueueRecompute(t *testing.T) {
	ctx := context.Background()
	jobs := &queued{}
	st := testdb.New(t)
	svc, org := sla.NewService(st, jobs), testdb.Organization(t, st)
	day, _ := calendar.ParseDate("2026-12-01")
	h, err := svc.CreateHoliday(ctx, actor, org, day, "Office closed")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteHoliday(ctx, actor, org, h.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateBusinessHours(ctx, actor, org, sla.HoursInput{
		Weekdays: []time.Weekday{time.Monday}, Opens: 8 * time.Hour, Closes: 16 * time.Hour,
	}); err != nil {
		t.Fatal(err)
	}
	if len(jobs.kinds) != 3 || jobs.kinds[0] != sla.JobKindRecompute {
		t.Fatalf("queued = %v, want three recomputes", jobs.kinds)
	}
}

func TestSchedulesUseStoredHoursAndHolidays(t *testing.T) {
	ctx := context.Background()
	svc, org := newService(t)
	wed, _ := calendar.ParseDate("2026-11-18")
	if _, err := svc.CreateHoliday(ctx, actor, org, wed, "Test holiday"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateBusinessHours(ctx, actor, org, sla.HoursInput{
		Weekdays: []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday},
		Opens:    7*time.Hour + 30*time.Minute, Closes: 16 * time.Hour,
	}); err != nil {
		t.Fatal(err)
	}
	all, err := svc.Schedules(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	s := all.For(uuid.New()) // a client without hours of its own
	jkt, _ := time.LoadLocation("Asia/Jakarta")
	start := time.Date(2026, 11, 17, 15, 0, 0, 0, jkt) // Tue
	got := s.For(sla.CalendarBusinessHours).Add(start, 2*time.Hour)
	if want := time.Date(2026, 11, 19, 8, 30, 0, 0, jkt); !got.Equal(want) {
		t.Fatalf("due = %s, want %s (Wednesday is a holiday, hours 07:30–16:00)", got, want)
	}
	if got := s.For(sla.CalendarAlways).Add(start, 2*time.Hour); !got.Equal(start.Add(2 * time.Hour)) {
		t.Fatalf("24/7 due = %s", got)
	}
}

func TestPresetLoadIsIdempotentAndKeepsEdits(t *testing.T) {
	ctx := context.Background()
	svc, org := newService(t)
	idulFitri, _ := calendar.ParseDate("2027-03-10")
	if _, err := svc.CreateHoliday(ctx, actor, org, idulFitri, "Lebaran (kantor)"); err != nil {
		t.Fatal(err)
	}
	first, err := svc.LoadHolidayPreset(ctx, actor, org, 2027)
	if err != nil || first.Added == 0 || first.Skipped != 1 {
		t.Fatalf("first load = %+v, err %v", first, err)
	}
	second, err := svc.LoadHolidayPreset(ctx, actor, org, 2027)
	if err != nil || second.Added != 0 || second.Skipped != first.Added+first.Skipped {
		t.Fatalf("second load = %+v, err %v", second, err)
	}
	year := 2027
	holidays, err := svc.ListHolidays(ctx, org, &year)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range holidays {
		if h.Date == idulFitri && h.Name != "Lebaran (kantor)" {
			t.Fatalf("admin's name was overwritten: %q", h.Name)
		}
	}
	presets, err := svc.HolidayPresets(ctx, org)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range presets {
		if p.Year == year && p.MissingCount != 0 {
			t.Fatalf("2027 missing = %d after load", p.MissingCount)
		}
	}
}

func TestImportHolidays(t *testing.T) {
	ctx := context.Background()
	jobs := &queued{}
	st := testdb.New(t)
	svc, org := sla.NewService(st, jobs), testdb.Organization(t, st)
	kept, _ := calendar.ParseDate("2026-08-17")
	renamed, _ := calendar.ParseDate("2026-12-25")
	for d, name := range map[calendar.Date]string{kept: "Kemerdekaan", renamed: "Natal"} {
		if _, err := svc.CreateHoliday(ctx, actor, org, d, name); err != nil {
			t.Fatal(err)
		}
	}
	jobs.kinds = nil
	file := "tanggal;nama\n17/08/2026;Kemerdekaan\n2026-12-25;Hari Raya Natal\n2026-12-26;Cuti bersama\n"

	preview, err := svc.ImportHolidays(ctx, actor, org, file, true)
	if err != nil {
		t.Fatal(err)
	}
	if preview.Added != 1 || preview.Renamed != 1 || preview.Unchanged != 1 || preview.Invalid != 0 {
		t.Fatalf("preview = %+v", preview)
	}
	if r := preview.Rows[1]; r.Status != sla.ImportRename || r.PreviousName != "Natal" || r.Line != 3 {
		t.Fatalf("rename row = %+v", r)
	}
	if len(jobs.kinds) != 0 {
		t.Fatalf("a dry run queued %v", jobs.kinds)
	}

	bad := file + "31/02/2026;Not a day\n"
	if _, err := svc.ImportHolidays(ctx, actor, org, bad, false); err == nil {
		t.Fatal("a file with an invalid row was imported")
	}
	if _, err := svc.ImportHolidays(ctx, actor, org, "date,name\n", true); err == nil {
		t.Fatal("an empty file was accepted")
	}

	applied, err := svc.ImportHolidays(ctx, actor, org, file, false)
	if err != nil || applied.Added != 1 || applied.Renamed != 1 {
		t.Fatalf("import = %+v, err %v", applied, err)
	}
	if len(jobs.kinds) != 1 || jobs.kinds[0] != sla.JobKindRecompute {
		t.Fatalf("queued = %v, want one recompute", jobs.kinds)
	}
	year := 2026
	holidays, err := svc.ListHolidays(ctx, org, &year)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, h := range holidays {
		got[h.Date.String()] = h.Name
	}
	want := map[string]string{"2026-08-17": "Kemerdekaan", "2026-12-25": "Hari Raya Natal", "2026-12-26": "Cuti bersama"}
	for d, name := range want {
		if got[d] != name {
			t.Errorf("%s = %q, want %q", d, got[d], name)
		}
	}

	again, err := svc.ImportHolidays(ctx, actor, org, file, false)
	if err != nil || again.Unchanged != 3 || len(jobs.kinds) != 1 {
		t.Fatalf("second import = %+v, queued %v, err %v", again, jobs.kinds, err)
	}
}
