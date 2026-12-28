package notify

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/tracelet-sh/tracelet/internal/config"
	"github.com/tracelet-sh/tracelet/internal/store"
	"github.com/tracelet-sh/tracelet/internal/version"
)

type Store interface {
	ClaimDeliveries(ctx context.Context, owner string, limit int, lease time.Duration) ([]store.Delivery, error)
	FinishDelivery(ctx context.Context, id int64, status store.DeliveryStatus, reason string) error
	RetryDelivery(ctx context.Context, id int64, retryAt time.Time, reason string) error
}

type Options struct {
	Store     Store
	Config    config.Alerts
	PublicURL *url.URL
	Logger    *slog.Logger
	// Mailer sends email alerts; without one, email channels fail.
	Mailer Mailer
}

// Sender delivers queued alerts. Alerts are claimed with a lease, so several instances can run
// one each; one whose instance dies is sent by another once the lease ends.
type Sender struct {
	Options
	client *http.Client
	owner  string
	wake   chan struct{}
	now    func() time.Time
}

func New(o Options) *Sender {
	return &Sender{
		Options: o,
		client:  newClient(o.Config.Timeout, o.Config.AllowPrivateNetworks),
		owner:   ownerID(),
		wake:    make(chan struct{}, 1),
		now:     time.Now,
	}
}

func ownerID() string {
	host, _ := os.Hostname()
	var b [4]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s:%d:%s", host, os.Getpid(), hex.EncodeToString(b[:]))
}

// Notify wakes the sender because alerts were queued. It never blocks.
func (s *Sender) Notify() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Sender) Run(ctx context.Context) {
	poll := time.NewTicker(s.Config.PollInterval)
	defer poll.Stop()
	for {
		n, err := s.RunOnce(ctx)
		if err != nil && ctx.Err() == nil {
			s.Logger.Error("send alerts", slog.Any("error", err))
		}
		if ctx.Err() != nil {
			return
		}
		if n > 0 && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
		case <-poll.C:
		}
	}
}

// RunOnce sends one batch of due alerts and returns how many it claimed.
func (s *Sender) RunOnce(ctx context.Context) (int, error) {
	batch, err := s.Store.ClaimDeliveries(ctx, s.owner, s.Config.BatchSize, s.Config.Lease)
	if err != nil || len(batch) == 0 {
		return 0, err
	}
	// Finish the batch even if shutdown begins, so its alerts are not sent twice.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), s.Config.Lease)
	defer cancel()
	var errs []error
	for _, d := range batch {
		errs = append(errs, s.deliver(work, d))
	}
	return len(batch), errors.Join(errs...)
}

func (s *Sender) deliver(ctx context.Context, d store.Delivery) error {
	err := s.send(ctx, d.Channel, newAlert(d, s.PublicURL, s.now()))
	log := s.Logger.With(slog.Int64("delivery_id", d.ID), slog.Int64("channel_id", d.Channel.ID),
		slog.Int64("issue_id", d.Issue.ID), slog.String("reason", string(d.Reason)))
	switch {
	case err == nil:
		log.Debug("alert sent")
		return s.Store.FinishDelivery(ctx, d.ID, store.DeliverySent, "")
	case isPermanent(err) || d.Attempts >= s.Config.MaxAttempts:
		log.Warn("alert could not be sent and was given up", slog.Int("attempts", d.Attempts), slog.Any("error", err))
		return s.Store.FinishDelivery(ctx, d.ID, store.DeliveryFailed, err.Error())
	default:
		delay := s.Config.RetryDelay << min(d.Attempts-1, 20)
		log.Info("alert could not be sent; trying again", slog.Duration("in", delay), slog.Any("error", err))
		return s.Store.RetryDelivery(ctx, d.ID, s.now().Add(delay), err.Error())
	}
}

// Test sends a test alert to a channel at once and reports what went wrong, if anything.
func (s *Sender) Test(ctx context.Context, ch store.AlertChannel, orgSlug, orgName string) error {
	return s.send(ctx, ch, testAlert(orgSlug, orgName, s.PublicURL, s.now()))
}

func (s *Sender) send(ctx context.Context, ch store.AlertChannel, a Alert) error {
	if ch.Kind == store.ChannelEmail {
		return s.sendEmail(ctx, ch, a)
	}
	req, err := request(ctx, ch, a, "Tracelet/"+version.Version)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(err, errBlockedAddress) {
			return permanent(errBlockedAddress)
		}
		return errors.New(describeTransportError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil
	}
	detail, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
	msg := "the channel answered " + resp.Status
	if d := strings.TrimSpace(string(detail)); d != "" && !strings.ContainsAny(d, "<\n") {
		msg += ": " + d
	}
	err = errors.New(msg)
	switch {
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return permanent(errors.New(msg + " (redirects are not followed)"))
	case resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode == http.StatusTooManyRequests:
		return err
	case resp.StatusCode < 500:
		// The channel refuses this request, as Slack does once a webhook is removed; sending it
		// again would only fail the same way.
		return permanent(err)
	default:
		return err
	}
}

// describeTransportError drops the URL that net/http puts in its errors: it holds the
// webhook's secret path, and the message is shown in settings and logs.
func describeTransportError(err error) string {
	if ue, ok := errors.AsType[*url.Error](err); ok {
		err = ue.Err
	}
	if errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err) {
		return "the channel did not answer in time"
	}
	return "could not reach the channel: " + err.Error()
}

type permanentError struct{ error }

func (e permanentError) Unwrap() error { return e.error }

func permanent(err error) error { return permanentError{err} }

func isPermanent(err error) bool {
	_, ok := errors.AsType[permanentError](err)
	return ok
}

var errBlockedAddress = errors.New("the channel's address is on a private network, which this server does not send alerts to")

func newClient(timeout time.Duration, allowPrivate bool) *http.Client {
	dialer := &net.Dialer{Timeout: timeout}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   timeout,
		ResponseHeaderTimeout: timeout,
		MaxIdleConnsPerHost:   2,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	if allowPrivate {
		transport.Proxy = http.ProxyFromEnvironment
	} else {
		// The address is checked as it is dialled, after DNS, so a name that resolves to a
		// private address is refused too. A proxy would hide the real address, so none is used.
		dialer.Control = func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip, err := netip.ParseAddr(host)
			if err != nil || !isPublic(ip) {
				return errBlockedAddress
			}
			return nil
		}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

var sharedAddressSpace = netip.MustParsePrefix("100.64.0.0/10")

func isPublic(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !sharedAddressSpace.Contains(ip)
}
