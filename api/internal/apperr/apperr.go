// Package apperr defines errors that map to HTTP problem responses.
package apperr

import (
	"errors"
	"fmt"
	"net/http"
	"time"
)

// Stable error codes returned in problem responses. Clients branch on these.
const (
	CodeUnauthenticated    = "unauthenticated"
	CodeInvalidCredentials = "invalid_credentials"
	CodeForbidden          = "forbidden"
	CodeNotFound           = "not_found"
	CodeMethodNotAllowed   = "method_not_allowed"
	CodeCrossOrigin        = "cross_origin"
	CodeRateLimited        = "rate_limited"
	CodeInvalidRequest     = "invalid_request"
	CodeInvalidToken       = "invalid_token"
	CodeWeakPassword       = "weak_password"
	CodeInvalidPassword    = "invalid_password"
	CodeInvalidEmail       = "invalid_email"
	CodeInvalidName        = "invalid_name"
	CodeInvalidRole        = "invalid_role"
	CodeClientRequired     = "client_required"
	CodeClientNotAllowed   = "client_not_allowed"
	CodeClientNotFound     = "client_not_found"
	CodeInternal           = "internal"

	CodeClientNameTaken       = "client_name_taken"
	CodeClientInUse           = "client_in_use"
	CodeInvalidContractPeriod = "invalid_contract_period"
	CodeInvalidAgent          = "invalid_agent"
	CodeInvalidSlaTargets     = "invalid_sla_targets"
	CodeInvalidBusinessHours  = "invalid_business_hours"
	CodeHolidayDateTaken      = "holiday_date_taken"
	CodeHolidayCSVEmpty       = "holiday_csv_empty"
	CodeHolidayCSVTooLarge    = "holiday_csv_too_large"
	CodeHolidayCSVUnreadable  = "holiday_csv_unreadable"
	CodeHolidayImportInvalid  = "holiday_import_invalid"
	CodeInvalidPriorityLevels = "invalid_priority_levels"
	CodeProjectNameTaken      = "project_name_taken"
	CodeProjectIsDefault      = "project_is_default"
	CodeProjectInUse          = "project_in_use"
	CodeInvalidDoD            = "invalid_dod"
	CodeInvalidBranch         = "invalid_branch"

	CodeRequestTooLarge           = "request_too_large"
	CodeAttachmentTooLarge        = "attachment_too_large"
	CodeAttachmentTypeNotAllowed  = "attachment_type_not_allowed"
	CodeAttachmentEmpty           = "attachment_empty"
	CodeTooManyAttachments        = "too_many_attachments"
	CodeTooManyPendingAttachments = "too_many_pending_attachments"
	CodeInvalidAttachment         = "invalid_attachment"
	CodeInvalidInlineImage        = "invalid_inline_image"
	CodeInvalidSubject            = "invalid_subject"
	CodeInvalidDescription        = "invalid_description"
	CodeInvalidMessage            = "invalid_message"
	CodeTextTooComplex            = "text_too_complex"
	CodeInvalidProject            = "invalid_project"
	CodeClientHasNoProject        = "client_has_no_project"
	CodeInvalidCatalogItem        = "invalid_catalog_item"
	CodeInvalidRequester          = "invalid_requester"
	CodeInvalidChannel            = "invalid_channel"
	CodeInvalidAssignee           = "invalid_assignee"
	CodeAssigneeNotAllowed        = "assignee_not_allowed"
	CodeReasonRequired            = "reason_required"
	CodeInvalidStatusChange       = "invalid_status_change"
	CodeTicketClosed              = "ticket_closed"
	CodeStatusChanged             = "status_changed"
	CodeDoDUnmet                  = "dod_unmet"
	CodeDoDOverrideNotAllowed     = "dod_override_not_allowed"
	CodeUATNotWaiting             = "uat_not_waiting"
	CodeReopenNotAllowed          = "reopen_not_allowed"
	CodeSLAHoldNotAllowed         = "sla_hold_not_allowed"
	CodeSLAAlreadyOnHold          = "sla_already_on_hold"
	CodeSLANotOnHold              = "sla_not_on_hold"
	CodeEmailTaken                = "email_taken"
	CodeCatalogItemNameTaken      = "catalog_item_name_taken"
	CodeCatalogItemInUse          = "catalog_item_in_use"
	CodeInvalidWatcher            = "invalid_watcher"
	CodeNotificationLocked        = "notification_locked"
	CodeNotificationEventUnknown  = "notification_event_unknown"
	CodeInvalidEmailFrequency     = "invalid_email_frequency"
	CodeInvalidRepositoryURL      = "invalid_repository_url"
	CodeRepositoryTaken           = "repository_taken"
	CodeRepositoryInUse           = "repository_in_use"
	CodeRepositoryMismatch        = "repository_mismatch"
	CodeInvalidSignature          = "invalid_signature"
	CodeMonthInFuture             = "month_in_future"
	CodeMonthOutOfRange           = "month_out_of_range"
	CodeInvalidMonthRange         = "invalid_month_range"
	CodeInvalidDateRange          = "invalid_date_range"
	CodeInvalidOrganization       = "invalid_organization"
	CodeLogoTypeNotAllowed        = "logo_type_not_allowed"
	CodeLogoTooLarge              = "logo_too_large"
	CodeLastAdmin                 = "last_admin"
	CodeCannotChangeSelf          = "cannot_change_self"
	CodeNotInvited                = "not_invited"
	CodeSetupClosed               = "setup_closed"
	CodeTicketPrefixTaken         = "ticket_prefix_taken"
	CodeOrganizationRequired      = "organization_required"
	CodeOtherOrganization         = "other_organization"
	CodeMemberHasOpenTickets      = "member_has_open_tickets"
	CodeTokenLimit                = "token_limit"
)

// Error is a domain error with a stable machine-readable code.
type Error struct {
	Status     int
	Code       string
	Title      string
	Detail     string
	RetryAfter time.Duration
	Fields     []FieldError
	Err        error
}

type FieldError struct {
	Field   string
	Message string
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Code, e.Err)
	}
	return e.Code
}

func (e *Error) Unwrap() error { return e.Err }

// IsCode reports whether err is (or wraps) an API error with this code.
func IsCode(err error, code string) bool {
	var ae *Error
	return errors.As(err, &ae) && ae.Code == code
}

// Unauthenticated means the request has no valid session.
func Unauthenticated() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: CodeUnauthenticated, Title: "Sign in required"}
}

// InvalidCredentials means the email or password is wrong. It never says which.
func InvalidCredentials() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: CodeInvalidCredentials, Title: "Wrong email or password"}
}

// Forbidden means the user is signed in but may not do this.
func Forbidden() *Error {
	return &Error{Status: http.StatusForbidden, Code: CodeForbidden, Title: "You don't have access to this"}
}

// OrganizationRequired means the request needs an organization and the user has none to work in.
func OrganizationRequired() *Error {
	return &Error{Status: http.StatusConflict, Code: CodeOrganizationRequired, Title: "Choose an organization first"}
}

// OtherOrganization means the ticket is in another organization the user works in; detail is
// that organization's id, so the client can offer to switch.
func OtherOrganization(orgID string) *Error {
	return &Error{Status: http.StatusConflict, Code: CodeOtherOrganization, Title: "This ticket is in another organization", Detail: orgID}
}

// NotFound means the resource does not exist (or is hidden from the user).
func NotFound() *Error {
	return &Error{Status: http.StatusNotFound, Code: CodeNotFound, Title: "Not found"}
}

// MethodNotAllowed means the path exists but not for this HTTP method.
func MethodNotAllowed() *Error {
	return &Error{Status: http.StatusMethodNotAllowed, Code: CodeMethodNotAllowed, Title: "Method not allowed"}
}

// CrossOrigin means a state-changing request came from another site.
func CrossOrigin() *Error {
	return &Error{Status: http.StatusForbidden, Code: CodeCrossOrigin, Title: "Cross-origin request blocked"}
}

// RateLimited means too many attempts; retry after the given duration.
func RateLimited(retryAfter time.Duration) *Error {
	return &Error{Status: http.StatusTooManyRequests, Code: CodeRateLimited, Title: "Too many attempts", RetryAfter: retryAfter}
}

// Internal hides an unexpected error behind a generic 500.
func Internal() *Error {
	return &Error{Status: http.StatusInternalServerError, Code: CodeInternal, Title: "Something went wrong on our side"}
}

// Invalid is a 400 with a specific code.
func Invalid(code, title, detail string) *Error {
	return &Error{Status: http.StatusBadRequest, Code: code, Title: title, Detail: detail}
}

// Conflict is a 409: the request clashes with the current state, e.g. a taken name.
func Conflict(code, title, detail string) *Error {
	return &Error{Status: http.StatusConflict, Code: code, Title: title, Detail: detail}
}

// TooLarge is a 413: the request or file is over a size limit.
func TooLarge(code, title, detail string) *Error {
	return &Error{Status: http.StatusRequestEntityTooLarge, Code: code, Title: title, Detail: detail}
}

// InvalidSignature is a 401 for a webhook sent without the repository's secret.
func InvalidSignature() *Error {
	return &Error{Status: http.StatusUnauthorized, Code: CodeInvalidSignature, Title: "The webhook secret doesn't match"}
}

// InvalidRequest means the request doesn't match the API contract.
func InvalidRequest(detail string) *Error {
	return Invalid(CodeInvalidRequest, "The request is not valid", detail)
}

// InvalidToken means a reset or action token is unknown, used or expired.
func InvalidToken() *Error {
	return Invalid(CodeInvalidToken, "This link is invalid or has expired", "")
}

// InvalidPassword means the password confirming a sensitive change is wrong. It isn't a 401: the
// session is fine, and clients take a 401 for a lost one.
func InvalidPassword() *Error {
	return Invalid(CodeInvalidPassword, "That password isn't right", "")
}

// WeakPassword means the new password does not meet the policy.
func WeakPassword(detail string) *Error {
	return Invalid(CodeWeakPassword, "Choose a stronger password", detail)
}
