package notify

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/mail"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
)

// smtpServer is just enough of a mail server to receive one message per connection.
type smtpServer struct {
	addr     string
	mu       sync.Mutex
	auth     []string
	from     string
	to       []string
	data     string
	startTLS bool
}

func newSMTPServer(t *testing.T, startTLS bool) *smtpServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &smtpServer{addr: ln.Addr().String(), startTLS: startTLS}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(conn)
		}
	}()
	return s
}

func (s *smtpServer) serve(conn net.Conn) {
	defer func() { _ = conn.Close() }()
	r := bufio.NewReader(conn)
	reply := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
	reply("220 test ESMTP")
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd := strings.ToUpper(strings.SplitN(line, " ", 2)[0])
		s.mu.Lock()
		switch cmd {
		case "EHLO":
			ext := "250-test\r\n250-AUTH PLAIN\r\n"
			if s.startTLS {
				ext += "250-STARTTLS\r\n"
			}
			reply(ext + "250 8BITMIME")
		case "AUTH":
			creds, _ := base64.StdEncoding.DecodeString(strings.Fields(line)[2])
			s.auth = strings.Split(string(creds), "\x00")
			reply("235 ok")
		case "MAIL":
			s.from = line
			reply("250 ok")
		case "RCPT":
			if strings.Contains(line, "full@") {
				reply("452 mailbox full")
			} else if strings.Contains(line, "nobody@") {
				reply("550 no such user")
			} else {
				s.to = append(s.to, line)
				reply("250 ok")
			}
		case "DATA":
			reply("354 go ahead")
			var b strings.Builder
			for {
				l, err := r.ReadString('\n')
				if err != nil || l == ".\r\n" {
					break
				}
				b.WriteString(l)
			}
			s.data = b.String()
			reply("250 queued")
		case "QUIT":
			reply("221 bye")
			s.mu.Unlock()
			return
		default:
			reply("502 not implemented")
		}
		s.mu.Unlock()
	}
}

func (s *smtpServer) mailer(security config.SMTPSecurity) *SMTPMailer {
	host, port, _ := net.SplitHostPort(s.addr)
	p, _ := strconv.Atoi(port)
	return &SMTPMailer{
		Config:  config.SMTP{Host: host, Port: p, Username: "alerts", Password: "hunter2", From: "Tracelet <alerts@tracelet.example.com>", Security: security},
		Timeout: 2 * time.Second,
	}
}

// parts decodes a sent message into its headers and its text and HTML bodies.
func parts(t *testing.T, raw string) (mail.Header, string, string) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	var bodies []string
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(p)
		bodies = append(bodies, string(b))
	}
	if len(bodies) != 2 {
		t.Fatalf("parts = %d", len(bodies))
	}
	return m.Header, bodies[0], bodies[1]
}

func TestEmailAlert(t *testing.T) {
	srv := newSMTPServer(t, false)
	s, fs := newTestSender(t)
	s.Mailer = srv.mailer(config.SMTPNone)
	issue := testIssue
	issue.Title = "Error: <b>bold</b> & more"
	d := delivery(9, store.AlertChannel{ID: 3, Kind: store.ChannelEmail, URL: "mailto:sam@example.com,ops@example.com"}, store.AlertNewIssue, 1)
	d.Issue = issue
	fs.pending = []store.Delivery{d}
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fs.finished[9] != store.DeliverySent {
		t.Fatalf("status = %q %q", fs.finished[9], fs.reasons[9])
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.auth) != 3 || srv.auth[1] != "alerts" || srv.auth[2] != "hunter2" {
		t.Errorf("auth = %q", srv.auth)
	}
	if !strings.HasPrefix(srv.from, "MAIL FROM:<alerts@tracelet.example.com>") {
		t.Errorf("from = %q", srv.from)
	}
	if len(srv.to) != 2 {
		t.Errorf("to = %q", srv.to)
	}
	h, text, html := parts(t, srv.data)
	subject, _ := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if subject != "[Acme] New issue in Shop: Error: <b>bold</b> & more" || h.Get("Auto-Submitted") != "auto-generated" ||
		!strings.HasSuffix(h.Get("Message-ID"), "@tracelet.example.com>") {
		t.Errorf("headers = %v (subject %q)", h, subject)
	}
	for _, want := range []string{"New issue in Shop", "SHOP-3 · 12 events · 1 user · release shop@1.5.0", "Open in Tracelet: https://tracelet.example.com/o/acme/issues/42"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if !strings.Contains(html, "Error: &lt;b&gt;bold&lt;/b&gt; &amp; more") || strings.Contains(html, "<b>bold") {
		t.Errorf("html does not escape the title:\n%s", html)
	}
}

func TestEmailFailures(t *testing.T) {
	srv := newSMTPServer(t, false)
	ch := func(to string) store.AlertChannel {
		return store.AlertChannel{ID: 3, Kind: store.ChannelEmail, URL: "mailto:" + to}
	}
	s, fs := newTestSender(t,
		delivery(1, ch("nobody@example.com"), store.AlertNewIssue, 1),
		delivery(2, ch("full@example.com"), store.AlertNewIssue, 1),
	)
	s.Mailer = srv.mailer(config.SMTPNone)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fs.finished[1] != store.DeliveryFailed || fs.reasons[1] != "the mail server answered 550 no such user" {
		t.Errorf("550: %q %q", fs.finished[1], fs.reasons[1])
	}
	if _, ok := fs.retries[2]; !ok {
		t.Errorf("452 was not retried: %q", fs.reasons[2])
	}

	// A server that cannot encrypt is refused rather than sent the password in the clear.
	s.Mailer = srv.mailer(config.SMTPStartTLS)
	err := s.Test(t.Context(), ch("sam@example.com"), "acme", "Acme")
	if err == nil || !isPermanent(err) || !strings.Contains(err.Error(), "STARTTLS") {
		t.Errorf("without STARTTLS: %v", err)
	}

	s.Mailer = nil
	if err := s.Test(t.Context(), ch("sam@example.com"), "acme", "Acme"); err == nil || !isPermanent(err) {
		t.Errorf("without a mailer: %v", err)
	}
}

func TestRecipients(t *testing.T) {
	got, err := Recipients("mailto:sam@example.com,%20ops@example.com")
	if err != nil || len(got) != 2 || got[1] != "ops@example.com" {
		t.Fatalf("Recipients = %q, %v", got, err)
	}
	for _, bad := range []string{
		"sam@example.com", "mailto:", "mailto:not-an-address", "mailto:Sam <sam@example.com>",
		"mailto:" + strings.Repeat("a@example.com,", MaxRecipients+1),
	} {
		if _, err := Recipients(bad); err == nil {
			t.Errorf("Recipients(%q) accepted", bad)
		}
	}
	if err := CheckURL(store.ChannelEmail, "mailto:sam@example.com"); err != nil {
		t.Errorf("CheckURL email: %v", err)
	}
}

func TestDiscord(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	d := delivery(1, store.AlertChannel{ID: 1, Kind: store.ChannelDiscord, URL: srv.URL}, store.AlertSpike, 1)
	d.SpikeEvents, d.SpikeMinutes = 120, 10
	d.Issue.Title = "@everyone look"
	d.Issue.TimesSeen = 500
	s, fs := newTestSender(t, d)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if fs.finished[1] != store.DeliverySent {
		t.Fatalf("status = %q %q", fs.finished[1], fs.reasons[1])
	}
	b, _ := json.Marshal(got)
	text := string(b)
	for _, want := range []string{
		`"allowed_mentions":{"parse":[]}`,
		`"author":{"name":"Spike in Shop"}`,
		`"title":"@everyone look"`,
		`"url":"https://tracelet.example.com/o/acme/issues/42"`,
		`SHOP-3 · 120 events in 10 minutes · 500 events in all · 1 user · release shop@1.5.0`,
		`"color":15488256`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("message lacks %s:\n%s", want, text)
		}
	}

	for url, ok := range map[string]bool{
		"https://discord.com/api/webhooks/1/abc":        true,
		"https://canary.discord.com/api/webhooks/1/abc": true,
		"https://discord.com/other":                     false,
		"http://discord.com/api/webhooks/1/abc":         false,
		"https://discord.com.evil.test/api/webhooks/1":  false,
	} {
		if err := CheckURL(store.ChannelDiscord, url); (err == nil) != ok {
			t.Errorf("CheckURL(discord, %q) = %v", url, err)
		}
	}
}

func TestSpikeWebhook(t *testing.T) {
	var got webhookBody
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
	}))
	defer srv.Close()
	d := delivery(1, store.AlertChannel{ID: 1, Kind: store.ChannelWebhook, URL: srv.URL, Secret: "s"}, store.AlertSpike, 1)
	d.SpikeEvents, d.SpikeMinutes = 120, 10
	s, _ := newTestSender(t, d)
	if _, err := s.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got.Type != "issue.spiked" || got.Spike == nil || got.Spike.Events != 120 || got.Spike.Minutes != 10 {
		t.Fatalf("body = %+v", got)
	}
}

func TestSpikeFacts(t *testing.T) {
	a := Alert{ShortID: "SHOP-5", Reason: store.AlertSpike, SpikeEvents: 5, SpikeMinutes: 1}
	a.Issue.TimesSeen = 5
	if got := strings.Join(a.facts(), " · "); got != "SHOP-5 · 5 events in 1 minute" {
		t.Errorf("new issue spike = %q", got)
	}
	a.Issue.TimesSeen = 80
	if got := strings.Join(a.facts(), " · "); got != "SHOP-5 · 5 events in 1 minute · 80 events in all" {
		t.Errorf("older issue spike = %q", got)
	}
}
