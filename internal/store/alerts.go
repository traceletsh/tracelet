package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"

	"github.com/traceletsh/tracelet/internal/db"
)

type ChannelKind string

const (
	ChannelWebhook ChannelKind = "webhook"
	ChannelSlack   ChannelKind = "slack"
	ChannelDiscord ChannelKind = "discord"
	// ChannelEmail keeps its recipients as a mailto: URL, like mailto:a@example.com,b@example.com.
	ChannelEmail ChannelKind = "email"
)

type DeliveryStatus string

const (
	DeliveryPending DeliveryStatus = "pending"
	DeliverySent    DeliveryStatus = "sent"
	DeliveryFailed  DeliveryStatus = "failed"
)

// AlertReason is what made an issue worth an alert.
type AlertReason string

const (
	AlertNewIssue   AlertReason = "new_issue"
	AlertRegression AlertReason = "regression"
	AlertSpike      AlertReason = "spike"
	// AlertRecovered is sent when what an issue Tracelet raised itself reports is fixed, such
	// as a URL that is up again, to the rules that alert about new issues or regressions.
	AlertRecovered AlertReason = "recovered"
)

// AlertChannel is where alerts go. Secret signs webhook bodies; Slack channels have none.
type AlertChannel struct {
	ID             int64
	OrganizationID int64
	Name           string
	Kind           ChannelKind
	URL            string
	Secret         string
	CreatedAt      time.Time
	// LastDelivery is the most recent alert sent or given up on, nil before the first.
	LastDelivery *DeliveryOutcome
}

type DeliveryOutcome struct {
	Status DeliveryStatus
	Error  string
	At     time.Time
}

// AlertRule sends alerts about the issues of one project, or of every project when ProjectID
// is nil, to its channels.
type AlertRule struct {
	ID             int64
	OrganizationID int64
	ProjectID      *int64
	Name           string
	OnNewIssue     bool
	OnRegression   bool
	// OnSpike alerts when an issue gets SpikeEvents events within SpikeMinutes.
	OnSpike      bool
	SpikeEvents  int64
	SpikeMinutes int64
	Enabled      bool
	ChannelIDs   []int64
	CreatedAt    time.Time
}

func newWebhookSecret() string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	return "whsec_" + hex.EncodeToString(b[:])
}

const channelSelect = `
	SELECT c.id, c.organization_id, c.name, c.kind, c.url, c.secret, c.created_at, d.status, d.last_error, d.finished_at
	FROM alert_channels c
	LEFT JOIN alert_deliveries d ON d.id = (
		SELECT max(id) FROM alert_deliveries WHERE channel_id = c.id AND status <> 'pending')`

func scanChannel(row interface{ Scan(...any) error }) (AlertChannel, error) {
	var (
		c              AlertChannel
		secret, status sql.NullString
		lastError      sql.NullString
		created        int64
		finished       sql.NullInt64
	)
	if err := row.Scan(&c.ID, &c.OrganizationID, &c.Name, &c.Kind, &c.URL, &secret, &created, &status, &lastError, &finished); err != nil {
		return AlertChannel{}, err
	}
	c.Secret, c.CreatedAt = secret.String, db.FromMillis(created)
	if status.Valid {
		c.LastDelivery = &DeliveryOutcome{Status: DeliveryStatus(status.String), Error: lastError.String, At: db.FromMillis(finished.Int64)}
	}
	return c, nil
}

func (q *queries) AlertChannels(ctx context.Context, orgID int64) ([]AlertChannel, error) {
	rows, err := q.query(ctx, channelSelect+` WHERE c.organization_id = ? ORDER BY lower(c.name), c.id`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []AlertChannel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (q *queries) AlertChannel(ctx context.Context, orgID, id int64) (AlertChannel, error) {
	c, err := scanChannel(q.queryRow(ctx, channelSelect+` WHERE c.organization_id = ? AND c.id = ?`, orgID, id))
	return c, notFound(err)
}

func (q *queries) CreateAlertChannel(ctx context.Context, orgID int64, name string, kind ChannelKind, url string) (AlertChannel, error) {
	c := AlertChannel{OrganizationID: orgID, Name: name, Kind: kind, URL: url}
	if kind == ChannelWebhook {
		c.Secret = newWebhookSecret()
	}
	now := q.nowMillis()
	c.CreatedAt = db.FromMillis(now)
	err := q.writeRow(ctx, `
		INSERT INTO alert_channels (organization_id, name, kind, url, secret, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		RETURNING id`, orgID, name, kind, url, nullString(c.Secret), now, now).Scan(&c.ID)
	return c, err
}

func (q *queries) UpdateAlertChannel(ctx context.Context, orgID, id int64, name, url string) error {
	return affectedOne(q.exec(ctx, `
		UPDATE alert_channels SET name = ?, url = ?, updated_at = ? WHERE organization_id = ? AND id = ?`,
		name, url, q.nowMillis(), orgID, id))
}

func (q *queries) DeleteAlertChannel(ctx context.Context, orgID, id int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM alert_channels WHERE organization_id = ? AND id = ?`, orgID, id))
}

const ruleSelect = `
	SELECT id, organization_id, project_id, name, on_new_issue, on_regression, on_spike, spike_events, spike_minutes, enabled, created_at
	FROM alert_rules`

func scanRule(row interface{ Scan(...any) error }) (AlertRule, error) {
	var (
		r       AlertRule
		project sql.NullInt64
		created int64
		spike   [2]sql.NullInt64
	)
	if err := row.Scan(&r.ID, &r.OrganizationID, &project, &r.Name, &r.OnNewIssue, &r.OnRegression, &r.OnSpike,
		&spike[0], &spike[1], &r.Enabled, &created); err != nil {
		return AlertRule{}, err
	}
	if project.Valid {
		r.ProjectID = &project.Int64
	}
	r.CreatedAt = db.FromMillis(created)
	r.SpikeEvents, r.SpikeMinutes = spike[0].Int64, spike[1].Int64
	r.ChannelIDs = []int64{}
	return r, nil
}

func (q *queries) AlertRules(ctx context.Context, orgID int64) ([]AlertRule, error) {
	rows, err := q.query(ctx, ruleSelect+` WHERE organization_id = ? ORDER BY lower(name), id`, orgID)
	if err != nil {
		return nil, err
	}
	out := []AlertRule{}
	index := map[int64]int{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			_ = rows.Close()
			return nil, err
		}
		index[r.ID] = len(out)
		out = append(out, r)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}
	rows, err = q.query(ctx, `
		SELECT rc.rule_id, rc.channel_id FROM alert_rule_channels rc
		JOIN alert_rules r ON r.id = rc.rule_id
		WHERE r.organization_id = ? ORDER BY rc.rule_id, rc.channel_id`, orgID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var rule, channel int64
		if err := rows.Scan(&rule, &channel); err != nil {
			return nil, err
		}
		if i, ok := index[rule]; ok {
			out[i].ChannelIDs = append(out[i].ChannelIDs, channel)
		}
	}
	return out, rows.Err()
}

func closeRows(rows *sql.Rows) error {
	err := rows.Err()
	if cerr := rows.Close(); err == nil {
		err = cerr
	}
	return err
}

func (q *queries) AlertRule(ctx context.Context, orgID, id int64) (AlertRule, error) {
	rules, err := q.AlertRules(ctx, orgID)
	if err != nil {
		return AlertRule{}, err
	}
	for _, r := range rules {
		if r.ID == id {
			return r, nil
		}
	}
	return AlertRule{}, ErrNotFound
}

// CreateAlertRule stores r, whose project and channels the caller has checked belong to its
// organization.
func (s *Store) CreateAlertRule(ctx context.Context, r AlertRule) (AlertRule, error) {
	err := s.tx(ctx, func(q *queries) error {
		now := q.nowMillis()
		r.CreatedAt = db.FromMillis(now)
		err := q.writeRow(ctx, `
			INSERT INTO alert_rules (organization_id, project_id, name, on_new_issue, on_regression, on_spike, spike_events, spike_minutes, enabled, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			RETURNING id`, r.OrganizationID, nullInt64(r.ProjectID), r.Name, r.OnNewIssue, r.OnRegression, r.OnSpike,
			r.spikeEvents(), r.spikeMinutes(), r.Enabled, now, now).Scan(&r.ID)
		if err != nil {
			return err
		}
		return q.setRuleChannels(ctx, r.ID, r.ChannelIDs)
	})
	return r, err
}

func (s *Store) UpdateAlertRule(ctx context.Context, r AlertRule) error {
	return s.tx(ctx, func(q *queries) error {
		err := affectedOne(q.exec(ctx, `
			UPDATE alert_rules SET project_id = ?, name = ?, on_new_issue = ?, on_regression = ?, on_spike = ?,
				spike_events = ?, spike_minutes = ?, enabled = ?, updated_at = ?
			WHERE organization_id = ? AND id = ?`,
			nullInt64(r.ProjectID), r.Name, r.OnNewIssue, r.OnRegression, r.OnSpike, r.spikeEvents(), r.spikeMinutes(),
			r.Enabled, q.nowMillis(), r.OrganizationID, r.ID))
		if err != nil {
			return err
		}
		if _, err := q.exec(ctx, `DELETE FROM alert_rule_channels WHERE rule_id = ?`, r.ID); err != nil {
			return err
		}
		return q.setRuleChannels(ctx, r.ID, r.ChannelIDs)
	})
}

// A rule that does not alert on spikes keeps no spike settings.
func (r AlertRule) spikeEvents() sql.NullInt64 {
	return sql.NullInt64{Int64: r.SpikeEvents, Valid: r.OnSpike}
}

func (r AlertRule) spikeMinutes() sql.NullInt64 {
	return sql.NullInt64{Int64: r.SpikeMinutes, Valid: r.OnSpike}
}

func (q *queries) setRuleChannels(ctx context.Context, ruleID int64, channels []int64) error {
	for _, c := range channels {
		if _, err := q.exec(ctx, `INSERT INTO alert_rule_channels (rule_id, channel_id) VALUES (?, ?)`, ruleID, c); err != nil {
			return err
		}
	}
	return nil
}

func (q *queries) DeleteAlertRule(ctx context.Context, orgID, id int64) error {
	return affectedOne(q.exec(ctx, `DELETE FROM alert_rules WHERE organization_id = ? AND id = ?`, orgID, id))
}

func nullInt64(v *int64) sql.NullInt64 {
	if v == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: *v, Valid: true}
}

type alertTrigger struct {
	issueID   int64
	projectID int64
	reason    AlertReason
}

// enqueueAlerts queues one delivery per channel that an enabled rule matching the issue sends
// to, however many of those rules there are. It returns how many it queued.
func (q *queries) enqueueAlerts(ctx context.Context, triggers []alertTrigger) (int, error) {
	total := 0
	now := q.nowMillis()
	for _, t := range triggers {
		on := "r.on_new_issue"
		switch t.reason {
		case AlertRegression:
			on = "r.on_regression"
		case AlertRecovered:
			on = "(r.on_new_issue OR r.on_regression)"
		}
		res, err := q.exec(ctx, `
			INSERT INTO alert_deliveries (channel_id, rule_id, issue_id, reason, status, attempts, available_at, created_at)
			SELECT rc.channel_id, min(r.id), CAST(? AS BIGINT), CAST(? AS TEXT), 'pending', 0, CAST(? AS BIGINT), CAST(? AS BIGINT)
			FROM alert_rules r
			JOIN alert_rule_channels rc ON rc.rule_id = r.id
			JOIN projects p ON p.organization_id = r.organization_id
			WHERE p.id = ? AND r.enabled AND `+on+` AND (r.project_id IS NULL OR r.project_id = p.id)
			GROUP BY rc.channel_id`,
			t.issueID, t.reason, now, now, t.projectID)
		if err != nil {
			return total, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return total, err
		}
		total += int(n)
	}
	return total, nil
}

// issueSeen is an issue that got events in a batch, which may make it spike.
type issueSeen struct {
	issueID   int64
	projectID int64
}

// enqueueSpikes queues alerts for the spike rules whose threshold an issue reached within their
// window. A rule alerts about an issue at most once per spike cooldown, however long it spikes.
func (q *queries) enqueueSpikes(ctx context.Context, seen []issueSeen) (int, error) {
	type spikeRule struct{ id, events, minutes int64 }
	rulesByProject := map[int64][]spikeRule{}
	total := 0
	now := q.nowMillis()
	for _, s := range seen {
		rules, ok := rulesByProject[s.projectID]
		if !ok {
			rows, err := q.query(ctx, `
				SELECT r.id, r.spike_events, r.spike_minutes
				FROM alert_rules r JOIN projects p ON p.organization_id = r.organization_id
				WHERE p.id = ? AND r.enabled AND r.on_spike AND (r.project_id IS NULL OR r.project_id = p.id)`, s.projectID)
			if err != nil {
				return total, err
			}
			rules = []spikeRule{}
			for rows.Next() {
				var r spikeRule
				if err := rows.Scan(&r.id, &r.events, &r.minutes); err != nil {
					_ = rows.Close()
					return total, err
				}
				rules = append(rules, r)
			}
			if err := closeRows(rows); err != nil {
				return total, err
			}
			rulesByProject[s.projectID] = rules
		}
		for _, r := range rules {
			var recent int
			err := q.queryRow(ctx, `
				SELECT count(*) FROM alert_deliveries
				WHERE rule_id = ? AND issue_id = ? AND reason = 'spike' AND created_at >= ?`,
				r.id, s.issueID, now-q.spikeCooldown.Milliseconds()).Scan(&recent)
			if err != nil {
				return total, err
			}
			if recent > 0 {
				continue
			}
			// Counting stops at the threshold, so a busy issue costs no more than a quiet one.
			var events int64
			err = q.queryRow(ctx, `
				SELECT count(*) FROM (
					SELECT 1 FROM events WHERE issue_id = ? AND received_at >= ? LIMIT ?
				) recent`, s.issueID, now-r.minutes*60_000, r.events).Scan(&events)
			if err != nil {
				return total, err
			}
			if events < r.events {
				continue
			}
			res, err := q.exec(ctx, `
				INSERT INTO alert_deliveries (channel_id, rule_id, issue_id, reason, status, attempts, available_at, created_at, spike_events, spike_minutes)
				SELECT channel_id, rule_id, CAST(? AS BIGINT), 'spike', 'pending', 0, CAST(? AS BIGINT), CAST(? AS BIGINT), CAST(? AS BIGINT), CAST(? AS BIGINT)
				FROM alert_rule_channels WHERE rule_id = ?`,
				s.issueID, now, now, events, r.minutes, r.id)
			if err != nil {
				return total, err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return total, err
			}
			total += int(n)
		}
	}
	return total, nil
}

// Delivery is a claimed alert with what is needed to send it.
type Delivery struct {
	ID       int64
	Reason   AlertReason
	Attempts int
	// SpikeEvents events arrived within SpikeMinutes, for a spike alert.
	SpikeEvents  int64
	SpikeMinutes int64
	Channel      AlertChannel
	Issue        Issue
	Project      Project
	OrgSlug      string
	OrgName      string
}

// ClaimDeliveries reserves up to limit pending alerts that are due, oldest first, until the
// lease ends, the same way ClaimEvents does.
func (s *Store) ClaimDeliveries(ctx context.Context, owner string, limit int, lease time.Duration) ([]Delivery, error) {
	now := s.now()
	rows, err := s.db.Write.QueryContext(ctx, s.dialect.Rebind(`
		UPDATE alert_deliveries SET available_at = ?, claimed_by = ?, attempts = attempts + 1
		WHERE id IN (
			SELECT id FROM alert_deliveries WHERE status = 'pending' AND available_at <= ?
			ORDER BY available_at, id LIMIT ?`+s.skipLocked()+`
		)
		RETURNING id, channel_id, issue_id, reason, attempts, spike_events, spike_minutes`),
		db.Millis(now.Add(lease)), owner, db.Millis(now), limit)
	if err != nil {
		return nil, err
	}
	type claimed struct {
		id, channel, issue int64
		reason             AlertReason
		attempts           int
		spike              [2]sql.NullInt64
	}
	var list []claimed
	for rows.Next() {
		var c claimed
		if err := rows.Scan(&c.id, &c.channel, &c.issue, &c.reason, &c.attempts, &c.spike[0], &c.spike[1]); err != nil {
			_ = rows.Close()
			return nil, err
		}
		list = append(list, c)
	}
	if err := closeRows(rows); err != nil {
		return nil, err
	}

	out := make([]Delivery, 0, len(list))
	for _, c := range list {
		d := Delivery{ID: c.id, Reason: c.reason, Attempts: c.attempts, SpikeEvents: c.spike[0].Int64, SpikeMinutes: c.spike[1].Int64}
		d.Issue, err = s.IssueByID(ctx, c.issue)
		if err == nil {
			d.Project, err = s.ProjectByID(ctx, d.Issue.ProjectID)
		}
		if err == nil {
			err = s.queryRow(ctx, `SELECT slug, name FROM organizations WHERE id = ?`, d.Project.OrganizationID).Scan(&d.OrgSlug, &d.OrgName)
		}
		if err == nil {
			d.Channel, err = s.AlertChannel(ctx, d.Project.OrganizationID, c.channel)
		}
		if err != nil {
			// The issue or channel was deleted since it was claimed; its row went with it.
			if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
				continue
			}
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (s *Store) FinishDelivery(ctx context.Context, id int64, status DeliveryStatus, reason string) error {
	_, err := s.exec(ctx, `
		UPDATE alert_deliveries SET status = ?, last_error = ?, finished_at = ?, claimed_by = NULL WHERE id = ?`,
		status, nullString(reason), s.nowMillis(), id)
	return err
}

func (s *Store) RetryDelivery(ctx context.Context, id int64, retryAt time.Time, reason string) error {
	_, err := s.exec(ctx, `
		UPDATE alert_deliveries SET available_at = ?, claimed_by = NULL, last_error = ? WHERE id = ?`,
		db.Millis(retryAt), reason, id)
	return err
}

// PurgeDeliveries deletes alerts sent or given up on before the given time.
func (s *Store) PurgeDeliveries(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.exec(ctx, `DELETE FROM alert_deliveries WHERE status <> 'pending' AND finished_at < ?`, db.Millis(before))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
