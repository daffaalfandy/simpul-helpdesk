// Package mail renders and sends email.
package mail

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	texttemplate "text/template"
	"time"

	gomail "github.com/wneessen/go-mail"

	"github.com/daffaalfandy/simpul-helpdesk/api/internal/lang"
)

const (
	// smtpsPort uses implicit TLS; other ports use STARTTLS (see TLSPolicy).
	smtpsPort   = 465
	sendTimeout = 15 * time.Second
	// localhostName is the loopback host name; loopback addresses are recognised by value.
	localhostName = "localhost"

	templateDir      = "templates/"
	htmlTemplateGlob = templateDir + "*.html.tmpl"
	labelsFormat     = templateDir + "labels.%s.txt.tmpl" // every email's copy, one file per language
	textSuffix       = ".txt.tmpl"
	htmlSuffix       = ".html.tmpl"
	subjectSuffix    = ".subject" // each text template defines "<name>.subject"
)

// Template names (files in templates/).
const (
	TemplatePasswordReset = "password_reset"
	TemplateTicketUpdate  = "ticket_update"
	TemplateDigest        = "digest"
	TemplatePicBreach     = "sla_breach_pic"
	TemplateInvite        = "invite"
	TemplateTokenCreated  = "token_created"
)

// Templates lists every email.
var Templates = []string{
	TemplatePasswordReset, TemplateTicketUpdate, TemplateDigest, TemplatePicBreach, TemplateInvite, TemplateTokenCreated,
}

// Headers for automatic email: auto-responders stay quiet (RFC 3834, and Exchange's own
// header), and mail clients can offer a link to the notification settings (RFC 2369).
const (
	HeaderAutoSubmitted        = "Auto-Submitted"
	HeaderAutoResponseSuppress = "X-Auto-Response-Suppress"
	HeaderListUnsubscribe      = "List-Unsubscribe"
	AutoSubmittedGenerated     = "auto-generated"
	AutoResponseSuppressAll    = "All"
	listUnsubscribeFormat      = "<%s>"
)

// Template helpers shared by the text and HTML sets.
const (
	textFuncName        = "text"
	statusFuncName      = "status"
	colorFuncName       = "color"
	languageFuncName    = "language"
	statusLabelTemplate = "label.status"
	durationTemplate    = "label.duration"
)

// AutoReplyHeaders keep auto-responders quiet on any automatic email.
func AutoReplyHeaders() map[string]string {
	return map[string]string{
		HeaderAutoSubmitted:        AutoSubmittedGenerated,
		HeaderAutoResponseSuppress: AutoResponseSuppressAll,
	}
}

// AutomaticHeaders are the headers of a notification email, with the settings page for
// List-Unsubscribe.
func AutomaticHeaders(settingsURL string) map[string]string {
	h := AutoReplyHeaders()
	h[HeaderListUnsubscribe] = fmt.Sprintf(listUnsubscribeFormat, settingsURL)
	return h
}

// PasswordResetData fills the password_reset template.
type PasswordResetData struct {
	Name      string
	OrgName   string
	Link      string
	ExpiresIn string
}

// InviteData fills the invite template: a new account's set-password link.
type InviteData struct {
	Name        string
	OrgName     string
	LogoURL     string // the organisation logo, absolute; empty without one
	InviterName string // empty when the system sent it
	Role        string // admin | supervisor | agent | requester
	ClientName  string // requesters' client
	Link        string
	ExpiresIn   string
}

// TokenCreatedData fills the token_created template: a personal access token was made.
type TokenCreatedData struct {
	Name      string
	OrgName   string
	LogoURL   string // the organisation logo, absolute; empty without one
	TokenName string
	CanWrite  bool
	ExpiresOn string // "28 March 2027"
	Link      string // where tokens are revoked
}

type Message struct {
	To      string
	ToName  string
	Subject string
	Text    string
	HTML    string
	Headers map[string]string
}

type Sender interface {
	Send(ctx context.Context, m Message) error
}

type SMTPConfig struct {
	Addr     string // host:port
	User     string
	Pass     string
	From     string
	FromName string
	TLS      TLSPolicy
}

// TLSPolicy says whether STARTTLS is required on ports other than smtpsPort. Reset and invite
// links travel by email, so a relay reached over the network must not fall back to plain text
// when an attacker strips STARTTLS from its greeting.
type TLSPolicy string

const (
	// TLSAuto requires STARTTLS, except for a relay on this machine (a local Postfix, Mailpit).
	TLSAuto TLSPolicy = "auto"
	// TLSMandatory refuses to send without STARTTLS.
	TLSMandatory TLSPolicy = "mandatory"
	// TLSOpportunistic uses STARTTLS when the relay offers it.
	TLSOpportunistic TLSPolicy = "opportunistic"
	// TLSOff never uses STARTTLS (a relay on a private network without TLS).
	TLSOff TLSPolicy = "off"
)

// TLSPolicies lists the accepted values.
var TLSPolicies = []TLSPolicy{TLSAuto, TLSMandatory, TLSOpportunistic, TLSOff}

func (p TLSPolicy) Valid() bool { return slices.Contains(TLSPolicies, p) }

type SMTP struct {
	cfg  SMTPConfig
	host string
	port int
}

// NewSMTP validates the config and returns a sender.
func NewSMTP(cfg SMTPConfig) (*SMTP, error) {
	host, portStr, err := net.SplitHostPort(cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("SMTP address must be host:port: %w", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		return nil, fmt.Errorf("SMTP port: %w", err)
	}
	if cfg.TLS == "" {
		cfg.TLS = TLSAuto
	}
	if !cfg.TLS.Valid() {
		return nil, fmt.Errorf("SMTP TLS policy %q: use one of %v", cfg.TLS, TLSPolicies)
	}
	return &SMTP{cfg: cfg, host: host, port: port}, nil
}

func (s *SMTP) Send(ctx context.Context, m Message) error {
	msg := gomail.NewMsg()
	if err := msg.FromFormat(s.cfg.FromName, s.cfg.From); err != nil {
		return fmt.Errorf("from address: %w", err)
	}
	if err := msg.AddToFormat(m.ToName, m.To); err != nil {
		return fmt.Errorf("to address: %w", err)
	}
	msg.Subject(m.Subject)
	msg.SetMessageID()
	msg.SetDate()
	for name, value := range m.Headers {
		msg.SetGenHeader(gomail.Header(name), value)
	}
	msg.SetBodyString(gomail.TypeTextPlain, m.Text)
	if m.HTML != "" {
		msg.AddAlternativeString(gomail.TypeTextHTML, m.HTML)
	}

	opts := []gomail.Option{gomail.WithPort(s.port), gomail.WithTimeout(sendTimeout)}
	switch {
	case s.port == smtpsPort:
		opts = append(opts, gomail.WithSSL())
	case s.cfg.TLS == TLSOff:
		opts = append(opts, gomail.WithTLSPolicy(gomail.NoTLS))
	case s.cfg.TLS == TLSOpportunistic || (s.cfg.TLS == TLSAuto && IsLoopback(s.host)):
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSOpportunistic))
	default:
		opts = append(opts, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	if s.cfg.User != "" {
		opts = append(opts,
			gomail.WithSMTPAuth(gomail.SMTPAuthAutoDiscover),
			gomail.WithUsername(s.cfg.User),
			gomail.WithPassword(s.cfg.Pass))
	}
	client, err := gomail.NewClient(s.host, opts...)
	if err != nil {
		return fmt.Errorf("smtp client: %w", err)
	}
	if err := client.DialAndSendWithContext(ctx, msg); err != nil {
		return fmt.Errorf("send mail: %w", err)
	}
	return nil
}

// IsLoopback reports whether host names this machine.
func IsLoopback(host string) bool {
	if host == localhostName {
		return true
	}
	addr, err := netip.ParseAddr(host)
	return err == nil && addr.IsLoopback()
}

// Recorder is an in-memory Sender for tests. With Fail set, every send fails with it.
type Recorder struct {
	mu       sync.Mutex
	messages []Message
	Fail     error
}

func (r *Recorder) Send(_ context.Context, m Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Fail != nil {
		return r.Fail
	}
	r.messages = append(r.messages, m)
	return nil
}

// Messages returns a copy of everything sent so far.
func (r *Recorder) Messages() []Message {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Message(nil), r.messages...)
}

//go:embed templates/*.tmpl
var templateFS embed.FS

// templateSet is one language's templates: the shared layouts with that language's labels file.
type templateSet struct {
	lang lang.Language
	text *texttemplate.Template
	html *htmltemplate.Template
}

var templateSets = func() map[lang.Language]*templateSet {
	sets := make(map[lang.Language]*templateSet, len(lang.Languages))
	for _, l := range lang.Languages {
		sets[l] = newTemplateSet(l)
	}
	return sets
}()

// newTemplateSet parses the layouts and l's labels. The layouts share four helpers: text runs a
// text template block (so copy lives in the labels file only), status labels a ticket status for
// the recipient's audience, color names a palette colour, and language is the HTML lang attribute.
func newTemplateSet(l lang.Language) *templateSet {
	s := &templateSet{lang: l}
	funcs := map[string]any{textFuncName: s.runText, statusFuncName: s.statusLabel, colorFuncName: color,
		languageFuncName: func() string { return string(l) }}
	labels := fmt.Sprintf(labelsFormat, l)
	files := []string{labels}
	for _, name := range Templates {
		files = append(files, templateDir+name+textSuffix)
	}
	s.text = texttemplate.Must(texttemplate.New("").Funcs(funcs).ParseFS(templateFS, files...))
	s.html = htmltemplate.Must(htmltemplate.New("").Funcs(funcs).ParseFS(templateFS, htmlTemplateGlob))
	return s
}

func setFor(l lang.Language) *templateSet { return templateSets[l.OrDefault()] }

func (s *templateSet) runText(name string, data any) (string, error) {
	var b bytes.Buffer
	err := s.text.ExecuteTemplate(&b, name, data)
	return b.String(), err
}

// statusArgs feeds the label.status block.
type statusArgs struct {
	Status string
	Portal bool
}

func (s *templateSet) statusLabel(status string, portal bool) (string, error) {
	return s.runText(statusLabelTemplate, statusArgs{Status: status, Portal: portal})
}

// Render builds a message in l from templates/<name>.txt.tmpl and <name>.html.tmpl.
func Render(l lang.Language, name, to, toName string, data any) (Message, error) {
	set := setFor(l)
	var subject, text, html bytes.Buffer
	if err := set.text.ExecuteTemplate(&subject, name+subjectSuffix, data); err != nil {
		return Message{}, fmt.Errorf("render %s subject: %w", name, err)
	}
	if err := set.text.ExecuteTemplate(&text, name+textSuffix, data); err != nil {
		return Message{}, fmt.Errorf("render %s text: %w", name, err)
	}
	if err := set.html.ExecuteTemplate(&html, name+htmlSuffix, data); err != nil {
		return Message{}, fmt.Errorf("render %s html: %w", name, err)
	}
	return Message{To: to, ToName: toName, Subject: subject.String(), Text: text.String(), HTML: html.String()}, nil
}

// day is a calendar day, for link lifetimes in email copy.
const day = 24 * time.Hour

// Units the label.duration block knows; they match the SLA targets' units (internal/sla).
const (
	unitMinutes = "min"
	unitHours   = "h"
	unitDays    = "d"
)

// durationArgs feeds the label.duration block.
type durationArgs struct {
	TargetValue int
	TargetUnit  string
}

// HumanDuration writes a whole number of days, hours or minutes for email copy in l.
func HumanDuration(l lang.Language, d time.Duration) (string, error) {
	args := durationArgs{int(d / time.Minute), unitMinutes}
	switch {
	case d >= day && d%day == 0:
		args = durationArgs{int(d / day), unitDays}
	case d >= time.Hour && d%time.Hour == 0:
		args = durationArgs{int(d / time.Hour), unitHours}
	}
	return setFor(l).runText(durationTemplate, args)
}
