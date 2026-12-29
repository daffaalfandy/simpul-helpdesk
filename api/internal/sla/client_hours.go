package sla

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/apperr"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/audit"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/store"
)

const (
	ActionClientHoursUpdated = "client.hours_updated"
	// TargetClient is the audit target of a client; internal/clients writes the same one.
	TargetClient = "client"

	// hoursOfOrganization is the audit form of a client without hours of its own.
	hoursOfOrganization = "organization"
)

// OrgHours are an organization's working hours and those of its clients that have their own
// (owner, 29 Dec). All of them are in the organization's time zone.
type OrgHours struct {
	own      Hours
	byClient map[uuid.UUID]Hours
}

// For returns the hours a client works in, and whether they are its own.
func (o OrgHours) For(clientID uuid.UUID) (hours Hours, own bool) {
	if h, ok := o.byClient[clientID]; ok {
		return h, true
	}
	return o.own, false
}

// LoadOrgHours reads an organization's hours and every client's on the caller's connection.
func LoadOrgHours(ctx context.Context, q *db.Queries, orgID uuid.UUID) (OrgHours, error) {
	return loadOrgHours(ctx, q, orgID, nil)
}

func loadOrgHours(ctx context.Context, q *db.Queries, orgID uuid.UUID, clientID *uuid.UUID) (OrgHours, error) {
	own, err := readHours(ctx, q, orgID)
	if err != nil {
		return OrgHours{}, err
	}
	rows, err := q.ListClientBusinessHours(ctx, db.ListClientBusinessHoursParams{OrganizationID: orgID, ClientID: clientID})
	if err != nil {
		return OrgHours{}, err
	}
	out := OrgHours{own: own, byClient: map[uuid.UUID]Hours{}}
	for _, r := range rows {
		h := out.byClient[r.ClientID]
		h.Timezone = own.Timezone
		h.open(r.Weekday, r.OpenMinute, r.CloseMinute)
		out.byClient[r.ClientID] = h
	}
	return out, nil
}

// ClientHours returns the working hours of a client's tickets: its own, or the organization's.
func (s *Service) ClientHours(ctx context.Context, orgID, clientID uuid.UUID) (Hours, error) {
	return LoadClientHours(ctx, s.store.Q(), orgID, clientID)
}

// LoadClientHours is ClientHours on the caller's connection.
func LoadClientHours(ctx context.Context, q *db.Queries, orgID, clientID uuid.UUID) (Hours, error) {
	o, err := loadOrgHours(ctx, q, orgID, &clientID)
	if err != nil {
		return Hours{}, err
	}
	h, _ := o.For(clientID)
	return h, nil
}

// SetClientHours gives a client working hours of its own, or the organization's again with nil.
// Its open tickets' clocks are recomputed, like after an edit of the organization's hours.
// Saving the hours it already has changes nothing.
func (s *Service) SetClientHours(ctx context.Context, actor audit.Actor, orgID, clientID uuid.UUID, in *HoursInput) error {
	var days []time.Weekday
	if in != nil {
		var err error
		if days, err = in.Validate(); err != nil {
			return apperr.Invalid(apperr.CodeInvalidBusinessHours, "Check the business hours", err.Error())
		}
	}
	return s.store.Tx(ctx, func(tx store.Tx) error {
		if _, err := tx.Q.GetClientForUpdate(ctx, db.GetClientForUpdateParams{ID: clientID, OrganizationID: orgID}); err != nil {
			return notFound(err)
		}
		hours, err := loadOrgHours(ctx, tx.Q, orgID, &clientID)
		if err != nil {
			return err
		}
		old, own := hours.For(clientID)
		if unchanged(old, own, in, days) {
			return nil
		}
		if err := tx.Q.DeleteClientBusinessHours(ctx, db.DeleteClientBusinessHoursParams{ClientID: clientID, OrganizationID: orgID}); err != nil {
			return err
		}
		from, to := hoursOfOrganization, hoursOfOrganization
		if own {
			from = describeHours(old)
		}
		if in != nil {
			for _, d := range days {
				if err := tx.Q.InsertClientBusinessHours(ctx, db.InsertClientBusinessHoursParams{
					OrganizationID: orgID, ClientID: clientID, Weekday: int16(d),
					OpenMinute: toMinutes(in.Opens), CloseMinute: toMinutes(in.Closes),
				}); err != nil {
					return err
				}
			}
			to = describeHours(Hours{Weekdays: days, Opens: in.Opens, Closes: in.Closes})
		}
		if err := audit.Write(ctx, tx.Q, actor.Entry(ActionClientHoursUpdated, TargetClient, &clientID, map[string]any{
			dataFrom: from, dataTo: to,
		})); err != nil {
			return err
		}
		_, err = s.jobs.InsertTx(ctx, tx.PG, RecomputeArgs{OrganizationID: orgID, ClientID: clientID}, nil)
		return err
	})
}

// unchanged reports whether a client already has the hours asked for: own says whether old are
// its own, and a nil in asks for the organization's.
func unchanged(old Hours, own bool, in *HoursInput, days []time.Weekday) bool {
	if in == nil {
		return !own
	}
	return own && old.Opens == in.Opens && old.Closes == in.Closes && slices.Equal(old.Weekdays, days)
}
