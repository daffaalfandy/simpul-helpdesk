package tickets

import (
	"testing"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/ticket"
)

// What client staff read of each kind of entry. A kind added to ActivityActions must be placed
// here, so nobody shows the client something without deciding to.
func TestClientActivity(t *testing.T) {
	shown := map[ActivityAction]bool{
		ActivityCreated: true, ActivityStatusChanged: true, ActivityAssigneeChanged: true, ActivityPriorityChanged: true,
		ActivityReplyAdded: true, ActivityFirstResponded: true, ActivityFollowerAdded: true, ActivityFollowerRemoved: true,
		ActivitySLAHeld: true, ActivitySLAResumed: true, ActivitySLAHoldEnded: true,

		ActivityNoteAdded: false, ActivitySLAAtRisk: false, ActivitySLABreached: false, ActivityDoDChanged: false,
		ActivityDoDItemsDone: false, ActivityDoDItemsCleared: false, ActivityCodeLinked: false,
	}
	for _, a := range ActivityActions {
		want, decided := shown[a]
		if !decided {
			t.Errorf("%s: decide whether client staff read it", a)
			continue
		}
		reason := "staff reason"
		e, ok := clientActivity(ActivityEntry{Action: a, Reason: &reason})
		if ok != want {
			t.Errorf("%s: shown to the client = %v, want %v", a, ok, want)
		}
		if ok && (e.Reason != nil) != (a == ActivitySLAHeld) {
			t.Errorf("%s: the client reads reason %v", a, e.Reason)
		}
	}
	if _, ok := clientActivity(ActivityEntry{Action: "something_new"}); ok {
		t.Error("an unknown kind reached the client")
	}
}

func TestClientReadsOnlyItsOwnCauses(t *testing.T) {
	visible := map[ticket.Cause]bool{
		ticket.CauseRequesterReply: true, ticket.CauseUATApproved: true, ticket.CauseUATRejected: true,
		ticket.CauseUATAutoApproved: true, ticket.CauseReopened: true, ticket.CauseClosedByClient: true,
	}
	for _, c := range ticket.Causes {
		cause := c
		e, ok := clientActivity(ActivityEntry{Action: ActivityStatusChanged, Cause: &cause})
		if !ok || (e.Cause != nil) != visible[c] {
			t.Errorf("%s: the client reads cause %v, want visible %v", c, e.Cause, visible[c])
		}
	}
}
