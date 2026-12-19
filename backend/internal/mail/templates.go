package mail

import (
	"bytes"
	"embed"
	"fmt"
	htmltemplate "html/template"
	"slices"
	"strings"
	texttemplate "text/template"
	"time"
)

// Template kinds.
const (
	KindLoginCode   = "login_code"
	KindMagicLink   = "magic_link"
	KindVerifyEmail = "verify_email"
	KindInvite      = "invite"
)

var kinds = []string{KindLoginCode, KindMagicLink, KindVerifyEmail, KindInvite}

//go:embed templates/*
var templateFS embed.FS

// TemplateData is what every mail template receives.
type TemplateData struct {
	AppName    string
	Code       string // login_code, verify_email
	URL        string // magic_link, invite
	TTLMinutes int
	TTLHours   int    // invite
	Username   string // invite
}

type compiled struct {
	text *texttemplate.Template
	html *htmltemplate.Template
}

// templates are parsed once at package init; a broken embedded template is a
// programming error, so it panics (caught by the tests).
var templates = func() map[string]compiled {
	m := make(map[string]compiled, len(kinds))
	for _, k := range kinds {
		m[k] = compiled{
			text: texttemplate.Must(texttemplate.New(k+".txt").Option("missingkey=error").
				ParseFS(templateFS, "templates/"+k+".txt")),
			html: htmltemplate.Must(htmltemplate.New("layout.html").Option("missingkey=error").
				ParseFS(templateFS, "templates/layout.html", "templates/"+k+".html")),
		}
	}
	return m
}()

// Render fills the templates of kind: the subject (one line), the plain-text
// body and the HTML body (auto-escaped).
func Render(kind string, data TemplateData) (subject, text, html string, err error) {
	t, ok := templates[kind]
	if !ok {
		return "", "", "", fmt.Errorf("mail: unknown template %q (use %s)", kind, strings.Join(kinds, ", "))
	}
	var b bytes.Buffer
	if err := t.text.ExecuteTemplate(&b, "subject", data); err != nil {
		return "", "", "", fmt.Errorf("mail: render %s subject: %w", kind, err)
	}
	// A subject is one header line: never let data break it.
	subject = strings.Join(strings.Fields(b.String()), " ")
	b.Reset()
	if err := t.text.Execute(&b, data); err != nil {
		return "", "", "", fmt.Errorf("mail: render %s text: %w", kind, err)
	}
	text = b.String()
	b.Reset()
	if err := t.html.Execute(&b, data); err != nil {
		return "", "", "", fmt.Errorf("mail: render %s html: %w", kind, err)
	}
	return subject, text, b.String(), nil
}

// Kinds lists the template kinds.
func Kinds() []string { return slices.Clone(kinds) }

func minutes(ttl time.Duration) int {
	m := int((ttl + time.Minute - 1) / time.Minute)
	return max(m, 1)
}

func build(kind, to string, data TemplateData) (Message, error) {
	subject, text, html, err := Render(kind, data)
	if err != nil {
		return Message{}, err
	}
	return Message{To: to, Subject: subject, Text: text, HTML: html}, nil
}

// LoginCode is the mail with a one-time sign-in code.
func LoginCode(to, appName, code string, ttl time.Duration) (Message, error) {
	return build(KindLoginCode, to, TemplateData{AppName: appName, Code: code, TTLMinutes: minutes(ttl)})
}

// MagicLink is the mail with a one-time sign-in link.
func MagicLink(to, appName, url string, ttl time.Duration) (Message, error) {
	return build(KindMagicLink, to, TemplateData{AppName: appName, URL: url, TTLMinutes: minutes(ttl)})
}

// VerifyEmail is the mail with an address verification code.
func VerifyEmail(to, appName, code string, ttl time.Duration) (Message, error) {
	return build(KindVerifyEmail, to, TemplateData{AppName: appName, Code: code, TTLMinutes: minutes(ttl)})
}

// Invite is the mail with an admin's one-time link to set a password
// (v6.0.0); the TTL is shown in hours.
func Invite(to, appName, url, username string, ttl time.Duration) (Message, error) {
	hours := max(int((ttl+time.Hour-1)/time.Hour), 1)
	return build(KindInvite, to, TemplateData{AppName: appName, URL: url, Username: username, TTLMinutes: minutes(ttl), TTLHours: hours})
}
