package tickets

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/db"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/dod"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/gitevent"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/sla"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

// ActivityAction is a kind of activity-log entry, as the agent app shows it.
type ActivityAction string

// Activity actions. Message entries split by visibility so the log can say "reply" or "note".
const (
	ActivityCreated         ActivityAction = "created"
	ActivityStatusChanged   ActivityAction = "status_changed"
	ActivityAssigneeChanged ActivityAction = "assignee_changed"
	ActivityPriorityChanged ActivityAction = "priority_changed"
	ActivityReplyAdded      ActivityAction = "reply_added"
	ActivityNoteAdded       ActivityAction = "note_added"
	ActivityFirstResponded  ActivityAction = "first_responded"
	ActivitySLAAtRisk       ActivityAction = "sla_at_risk"       // To names the clock
	ActivitySLABreached     ActivityAction = "sla_breached"      // To names the clock
	ActivityDoDChanged      ActivityAction = "dod_changed"       // From and To name the source (project or ticket)
	ActivityCodeLinked      ActivityAction = "code_linked"       // Code says which event and what it did
	ActivityFollowerAdded   ActivityAction = "follower_added"    // To names the colleague
	ActivityFollowerRemoved ActivityAction = "follower_removed"  // From names the colleague
	ActivityDoDItemsDone    ActivityAction = "dod_items_done"    // Items
	ActivityDoDItemsCleared ActivityAction = "dod_items_cleared" // Items
	ActivitySLAHeld         ActivityAction = "sla_held"
	ActivitySLAResumed      ActivityAction = "sla_resumed"
	ActivitySLAHoldEnded    ActivityAction = "sla_hold_ended" // the ticket was resolved or closed on hold
)

// ActivityActions lists every action.
var ActivityActions = []ActivityAction{
	ActivityCreated, ActivityStatusChanged, ActivityAssigneeChanged, ActivityPriorityChanged, ActivityReplyAdded,
	ActivityNoteAdded, ActivityFirstResponded, ActivitySLAAtRisk, ActivitySLABreached, ActivityDoDChanged, ActivityCodeLinked,
	ActivityFollowerAdded, ActivityFollowerRemoved, ActivityDoDItemsDone, ActivityDoDItemsCleared, ActivitySLAHeld,
	ActivitySLAResumed, ActivitySLAHoldEnded,
}

// clientActions are what client staff read in their ticket's log (owner, 29 Dec). It is an allow
// list: internal notes, code, the Definition of Done and SLA alerts stay with the team, and so
// does any new action until it is added here.
var clientActions = []ActivityAction{
	ActivityCreated, ActivityStatusChanged, ActivityAssigneeChanged, ActivityPriorityChanged, ActivityReplyAdded,
	ActivityFirstResponded, ActivityFollowerAdded, ActivityFollowerRemoved, ActivitySLAHeld, ActivitySLAResumed,
	ActivitySLAHoldEnded,
}

// ActivityEntry is one line of a ticket's activity log. From and To hold statuses,
// priorities or people's names, depending on the action.
type ActivityEntry struct {
	ID        uuid.UUID
	At        time.Time
	ActorName *string // nil for the system
	Action    ActivityAction
	From      *string
	To        *string
	Reason    *string
	Cause     *ticket.Cause
	Channel   *ticket.Channel
	Code      *ActivityCode
	Items     []dod.Item        // Definition of Done items ticked or cleared
	FileCount int               // files that came with a reply, a note or the ticket itself
	Calendar  *sla.CalendarKind // created: the SLA hours picked instead of the project's

	follower *uuid.UUID // whose name From or To takes, looked up when read
}

// ActivityCode is a commit that reached the ticket. Entries written before 17 Nov may be pull/
// merge requests, CI runs or deployments, with the outcome and items they had then: history.
type ActivityCode struct {
	Provider gitevent.Provider
	Kind     gitevent.Kind
	Ref      string
	Branch   string
	Target   string
	Outcome  CodeOutcome
	Items    []dod.Item
}

// refJSON is the stored form of refData.
type refJSON struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// Activity returns the ticket's audit trail, oldest first: every action for staff, and the
// client's version of it for requesters.
func (s *Service) Activity(ctx context.Context, p *auth.Principal, key string) ([]ActivityEntry, error) {
	a, err := accessFor(p)
	if err != nil {
		return nil, err
	}
	q := s.store.Q()
	t, err := s.getRow(ctx, q, a, key)
	if err != nil {
		return nil, err
	}
	rows, err := q.ListAuditByTarget(ctx, db.ListAuditByTargetParams{TargetType: &targetTicket, TargetID: &t.ID})
	if err != nil {
		return nil, err
	}
	out := make([]ActivityEntry, 0, len(rows))
	for _, r := range rows {
		e, ok := activityFromRow(r)
		if ok && !a.staff {
			e, ok = clientActivity(e)
		}
		if ok {
			out = append(out, e)
		}
	}
	return out, nameFollowers(ctx, q, out)
}

// clientActivity is an entry as client staff read it, or false when it isn't theirs to read. Of
// the reasons staff give, only a hold's reaches them.
func clientActivity(e ActivityEntry) (ActivityEntry, bool) {
	if !slices.Contains(clientActions, e.Action) {
		return ActivityEntry{}, false
	}
	if e.Action != ActivitySLAHeld {
		e.Reason = nil
	}
	if e.Cause != nil && !e.Cause.ClientVisible() {
		e.Cause = nil
	}
	return e, true
}

// nameFollowers fills in the colleagues' names. Audit entries keep only their ids, because they
// can't be erased; someone whose account is gone stays without a name.
func nameFollowers(ctx context.Context, q *db.Queries, entries []ActivityEntry) error {
	var ids []uuid.UUID
	for _, e := range entries {
		if e.follower != nil {
			ids = append(ids, *e.follower)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	users, err := q.ListUserNames(ctx, ids)
	if err != nil {
		return err
	}
	names := make(map[uuid.UUID]string, len(users))
	for _, u := range users {
		names[u.ID] = u.Name
	}
	for i := range entries {
		e := &entries[i]
		if e.follower == nil {
			continue
		}
		name, ok := names[*e.follower]
		switch {
		case !ok:
		case e.Action == ActivityFollowerRemoved:
			e.From = &name
		default:
			e.To = &name
		}
	}
	return nil
}

func activityFromRow(r db.ListAuditByTargetRow) (ActivityEntry, bool) {
	data := map[string]json.RawMessage{}
	_ = json.Unmarshal(r.Data, &data)
	e := ActivityEntry{ID: r.ID, At: r.At, ActorName: r.ActorName, Reason: r.Reason}
	switch r.Action {
	case ActionCreated:
		e.Action = ActivityCreated
		e.Channel = decode[ticket.Channel](data, dataChannel)
		e.Calendar = decode[sla.CalendarKind](data, dataSLACalendar)
		e.FileCount = fileCount(data)
	case ActionStatusChanged:
		e.Action = ActivityStatusChanged
		if c := decode[change[string]](data, dataStatus); c != nil {
			e.From, e.To = &c.From, &c.To
		}
		e.Cause = decode[ticket.Cause](data, dataCause)
	case ActionAssigneeChanged:
		e.Action = ActivityAssigneeChanged
		if c := decode[change[*refJSON]](data, dataAssignee); c != nil {
			e.From, e.To = refName(c.From), refName(c.To)
		}
	case ActionPriorityChanged:
		e.Action = ActivityPriorityChanged
		if c := decode[change[string]](data, dataPriority); c != nil {
			e.From, e.To = &c.From, &c.To
		}
	case ActionMessageAdded:
		e.Action = ActivityReplyAdded
		if v := decode[ticket.Visibility](data, dataVisibility); v != nil && *v == ticket.VisibilityInternal {
			e.Action = ActivityNoteAdded
		}
		e.FileCount = fileCount(data)
	case ActionFirstResponded:
		e.Action = ActivityFirstResponded
	case ActionSLAAtRisk, ActionSLABreached:
		e.Action = ActivitySLAAtRisk
		if r.Action == ActionSLABreached {
			e.Action = ActivitySLABreached
		}
		e.To = decode[string](data, dataClock)
	case ActionCodeLinked:
		e.Action = ActivityCodeLinked
		e.Code = &ActivityCode{
			Provider: deref(decode[gitevent.Provider](data, dataProvider)), Kind: deref(decode[gitevent.Kind](data, dataCodeKind)),
			Ref: deref(decode[string](data, dataCodeRef)), Branch: deref(decode[string](data, dataBranch)),
			Target: deref(decode[string](data, dataTarget)), Outcome: deref(decode[CodeOutcome](data, dataOutcome)),
			Items: deref(decode[[]dod.Item](data, dataItems)),
		}
		if e.Code.Items == nil {
			e.Code.Items = []dod.Item{}
		}
	case ActionWatcherAdded, ActionWatcherRemoved:
		e.Action = ActivityFollowerAdded
		if r.Action == ActionWatcherRemoved {
			e.Action = ActivityFollowerRemoved
		}
		e.follower = decode[uuid.UUID](data, dataWatcher)
	case ActionDoDItemsDone, ActionDoDItemsCleared:
		e.Action = ActivityDoDItemsDone
		if r.Action == ActionDoDItemsCleared {
			e.Action = ActivityDoDItemsCleared
		}
		e.Items = deref(decode[[]dod.Item](data, dataItems))
	case ActionSLAHeld:
		e.Action = ActivitySLAHeld
	case ActionSLAResumed:
		e.Action = ActivitySLAResumed
		if _, resolved := data[dataCause]; resolved {
			e.Action = ActivitySLAHoldEnded
		}
	case ActionDoDChanged:
		e.Action = ActivityDoDChanged
		if c := decode[change[string]](data, dataDoDSource); c != nil {
			e.From, e.To = &c.From, &c.To
		}
	default:
		return e, false
	}
	return e, true
}

// fileCount is how many files an entry's message or ticket came with.
func fileCount(data map[string]json.RawMessage) int {
	return len(deref(decode[[]uuid.UUID](data, dataAttachmentIDs)))
}

func refName(r *refJSON) *string {
	if r == nil {
		return nil
	}
	return &r.Name
}
