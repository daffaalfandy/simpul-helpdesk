package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/auth"
	"github.com/daffaalfandy/simpul-helpdesk/api/internal/httpapi/gen"
)

// signedInResponse is the 200 of every operation that starts a session. The generated responses hold one
// Set-Cookie, and this sets two: the session and the known browser.
type signedInResponse struct {
	me      gen.Me
	cookies []*http.Cookie
}

var (
	_ gen.LoginResponseObject         = signedInResponse{}
	_ gen.AcceptInviteResponseObject  = signedInResponse{}
	_ gen.CompleteSetupResponseObject = signedInResponse{}
	_ gen.ResetPasswordResponseObject = passwordResetResponse{}
)

func (s *server) signedInAs(me gen.Me, sess auth.NewSession) signedInResponse {
	return signedInResponse{me: me, cookies: []*http.Cookie{
		s.sessionCookie(sess.Token, sess.CookieExpires), s.browserCookie(sess.Browser),
	}}
}

func (r signedInResponse) write(w http.ResponseWriter) error {
	var body bytes.Buffer
	if err := json.NewEncoder(&body).Encode(r.me); err != nil {
		return err
	}
	for _, c := range r.cookies {
		http.SetCookie(w, c)
	}
	w.Header().Set(headerContentType, contentTypeJSON)
	w.WriteHeader(http.StatusOK)
	_, err := body.WriteTo(w)
	return err
}

func (r signedInResponse) VisitLoginResponse(w http.ResponseWriter) error         { return r.write(w) }
func (r signedInResponse) VisitAcceptInviteResponse(w http.ResponseWriter) error  { return r.write(w) }
func (r signedInResponse) VisitCompleteSetupResponse(w http.ResponseWriter) error { return r.write(w) }

// passwordResetResponse is the 204 of a password reset, which makes the browser a known one.
type passwordResetResponse struct{ browser *http.Cookie }

func (r passwordResetResponse) VisitResetPasswordResponse(w http.ResponseWriter) error {
	http.SetCookie(w, r.browser)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
