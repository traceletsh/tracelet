package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
)

// Mailer sends an email to every address in to.
type Mailer interface {
	Send(ctx context.Context, to []string, subject, text, html string) error
}

// SMTPMailer sends through the server configured with TRACELET_SMTP_*.
type SMTPMailer struct {
	Config  config.SMTP
	Timeout time.Duration
}

func (m *SMTPMailer) Send(ctx context.Context, to []string, subject, text, html string) error {
	msg, err := buildMessage(m.Config.From, to, subject, text, html, time.Now())
	if err != nil {
		return permanent(err)
	}
	ctx, cancel := context.WithTimeout(ctx, m.Timeout)
	defer cancel()
	addr := net.JoinHostPort(m.Config.Host, strconv.Itoa(m.Config.Port))
	tlsConfig := &tls.Config{ServerName: m.Config.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if m.Config.Security == config.SMTPTLS {
		conn, err = (&tls.Dialer{Config: tlsConfig}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return fmt.Errorf("could not reach the mail server: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	c, err := smtp.NewClient(conn, m.Config.Host)
	if err != nil {
		return smtpError(err)
	}
	if m.Config.Security == config.SMTPStartTLS {
		// Refuse to go on in the clear: the password and the alert would travel unencrypted.
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return permanent(errors.New("the mail server does not offer STARTTLS; set TRACELET_SMTP_SECURITY"))
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return smtpError(err)
		}
	}
	if m.Config.Username != "" {
		if err := c.Auth(smtp.PlainAuth("", m.Config.Username, m.Config.Password, m.Config.Host)); err != nil {
			return smtpError(err)
		}
	}
	from, _ := mail.ParseAddress(m.Config.From)
	if err := c.Mail(from.Address); err != nil {
		return smtpError(err)
	}
	for _, rcpt := range to {
		if err := c.Rcpt(rcpt); err != nil {
			return smtpError(err)
		}
	}
	w, err := c.Data()
	if err != nil {
		return smtpError(err)
	}
	if _, err := w.Write(msg); err != nil {
		return smtpError(err)
	}
	if err := w.Close(); err != nil {
		return smtpError(err)
	}
	return smtpError(c.Quit())
}

// smtpError makes a 5xx answer permanent: the server refuses the message, so sending it again
// would fail the same way. 4xx answers and connection problems are worth another try.
func smtpError(err error) error {
	if err == nil {
		return nil
	}
	if te, ok := errors.AsType[*textproto.Error](err); ok {
		err = fmt.Errorf("the mail server answered %d %s", te.Code, te.Msg)
		if te.Code >= 500 {
			return permanent(err)
		}
		return err
	}
	return fmt.Errorf("mail server: %w", err)
}

func buildMessage(from string, to []string, subject, text, html string, now time.Time) ([]byte, error) {
	var buf bytes.Buffer
	body := multipart.NewWriter(&buf)
	sender, err := mail.ParseAddress(from)
	if err != nil {
		return nil, err
	}
	domain := sender.Address[strings.LastIndex(sender.Address, "@")+1:]
	headers := []string{
		"From: " + sender.String(),
		"To: " + strings.Join(to, ", "),
		"Subject: " + mime.QEncoding.Encode("utf-8", subject),
		"Date: " + now.Format(time.RFC1123Z),
		"Message-ID: <" + rand.Text() + "@" + domain + ">",
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=" + body.Boundary(),
		// Asks mail servers not to send out-of-office replies to an automated message.
		"Auto-Submitted: auto-generated",
	}
	var out bytes.Buffer
	out.WriteString(strings.Join(headers, "\r\n") + "\r\n\r\n")
	for _, part := range []struct{ kind, content string }{{"text/plain", text}, {"text/html", html}} {
		w, err := body.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part.kind + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := qp.Write([]byte(part.content)); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := body.Close(); err != nil {
		return nil, err
	}
	out.Write(buf.Bytes())
	return out.Bytes(), nil
}

var emailHTML = template.Must(template.New("alert").Parse(`<!doctype html>
<html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head><body style="margin:0;padding:24px;background:#f6f6f7;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',sans-serif;color:#18181b">
<div style="max-width:560px;margin:0 auto;background:#fff;border:1px solid #e4e4e7;border-radius:8px;padding:24px">
<p style="margin:0 0 8px;font-size:13px;color:#71717a">{{.Headline}}</p>
{{if .Title}}<p style="margin:0 0 8px;font-size:17px;font-weight:600"><a href="{{.URL}}" style="color:#18181b;text-decoration:none">{{.Title}}</a></p>{{end}}
{{if .Culprit}}<p style="margin:0 0 12px;font-family:ui-monospace,Menlo,monospace;font-size:13px;color:#52525b">{{.Culprit}}</p>{{end}}
{{if .Facts}}<p style="margin:0 0 20px;font-size:13px;color:#71717a">{{.Facts}}</p>{{end}}
{{if .Body}}<p style="margin:0 0 20px;font-size:14px">{{.Body}}</p>{{end}}
<a href="{{.URL}}" style="display:inline-block;background:#18181b;color:#fff;text-decoration:none;font-size:14px;padding:8px 14px;border-radius:6px">{{.Action}}</a>
</div>
<p style="max-width:560px;margin:16px auto 0;font-size:12px;color:#a1a1aa">You get this because {{.Org}} sends alerts to this address. <a href="{{.SettingsURL}}" style="color:#a1a1aa">Alert settings</a></p>
</body></html>`))

// emailMessage renders an alert as a subject and a plain-text and HTML body.
func emailMessage(a Alert) (subject, text, html string, err error) {
	v := struct {
		Headline, Title, Culprit, Facts, Body, URL, Action, Org, SettingsURL string
	}{Headline: a.headline(), URL: a.URL, Org: a.OrgName, SettingsURL: a.SettingsURL, Action: "Open in Tracelet"}
	if a.Reason == reasonTest {
		v.Body = "Alerts for " + a.OrgName + " will arrive at this address."
		v.Action = "Alert settings"
		subject = "[" + a.OrgName + "] Test alert from Tracelet"
	} else {
		v.Title, v.Culprit, v.Facts = truncate(a.Issue.Title, 300), truncate(a.Issue.Culprit, 300), strings.Join(a.facts(), " · ")
		subject = truncate("["+a.OrgName+"] "+a.headline()+": "+a.Issue.Title, 160)
	}
	lines := []string{v.Headline, ""}
	for _, l := range []string{v.Title, v.Culprit, v.Facts, v.Body} {
		if l != "" {
			lines = append(lines, l)
		}
	}
	lines = append(lines, "", v.Action+": "+v.URL, "", "--", "You get this because "+v.Org+" sends alerts to this address.",
		"Alert settings: "+v.SettingsURL)
	var buf bytes.Buffer
	if err := emailHTML.Execute(&buf, v); err != nil {
		return "", "", "", err
	}
	return subject, strings.Join(lines, "\n") + "\n", buf.String(), nil
}

var errNoEmail = errors.New("email is not set up on this server; set TRACELET_SMTP_HOST and TRACELET_SMTP_FROM")

func (s *Sender) sendEmail(ctx context.Context, ch store.AlertChannel, a Alert) error {
	if s.Mailer == nil {
		return permanent(errNoEmail)
	}
	to, err := Recipients(ch.URL)
	if err != nil {
		return permanent(err)
	}
	subject, text, html, err := emailMessage(a)
	if err != nil {
		return permanent(err)
	}
	return s.Mailer.Send(ctx, to, subject, text, html)
}
