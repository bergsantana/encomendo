package postgres

import (
	"context"
	"fmt"
	"slices"
	"time"

	appcampaigns "github.com/bergsantana/encomendo/backend/internal/app/campaigns"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/campaigns"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// CampaignRecipients implements appcampaigns.Recipients on
// campaign_recipients (0039), in a staff or system scope of a store. Every
// move is a conditional update on the state it leaves, so a move the state
// does not allow changes nothing.
type CampaignRecipients struct{ ids appshared.IDGenerator }

var _ appcampaigns.Recipients = (*CampaignRecipients)(nil)

// NewCampaignRecipients returns the repository; ids makes the rows' ids.
func NewCampaignRecipients(ids appshared.IDGenerator) *CampaignRecipients {
	return &CampaignRecipients{ids: ids}
}

// Add implements appcampaigns.Recipients.
func (r *CampaignRecipients) Add(ctx context.Context, campaign shared.ID, picks []campaigns.Pick) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	if len(picks) == 0 {
		return nil
	}
	rows := make([]map[string]any, 0, len(picks))
	for _, p := range picks {
		rows = append(rows, map[string]any{
			"tenant_id": tenant.String(), "id": r.ids.NewID().String(), "campaign_id": campaign.String(),
			"phone": p.Phone, "first_name": optText(p.FirstName), "state": string(campaigns.RecipientQueued),
		})
	}
	return wrap("add the campaign's recipients", db.Table("campaign_recipients").CreateInBatches(rows, 500).Error)
}

// optText is the text, or nil for "".
func optText(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// Claim implements appcampaigns.Recipients: oldest first, skipping rows
// another transaction holds.
func (*CampaignRecipients) Claim(ctx context.Context, campaign shared.ID, limit int, now time.Time) ([]appcampaigns.Claim, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID        string  `gorm:"column:id"`
		Phone     string  `gorm:"column:phone"`
		FirstName *string `gorm:"column:first_name"`
	}
	// A materialized CTE: an IN (subquery ... LIMIT) may run more than once
	// and claim more than limit.
	err = db.Raw(`WITH picked AS MATERIALIZED (SELECT id FROM campaign_recipients
			WHERE tenant_id = ? AND campaign_id = ? AND state = 'queued'
			ORDER BY created_at, id LIMIT ? FOR UPDATE SKIP LOCKED)
		UPDATE campaign_recipients r SET state = 'claimed', claimed_at = ?, updated_at = ?
		FROM picked WHERE r.tenant_id = ? AND r.id = picked.id
		RETURNING r.id, r.phone, r.first_name`, tenant.String(), campaign.String(), limit, now.UTC(), now.UTC(), tenant.String()).
		Scan(&rows).Error
	if err != nil {
		return nil, wrap("claim the campaign's recipients", err)
	}
	out := make([]appcampaigns.Claim, 0, len(rows))
	for _, row := range rows {
		id, err := shared.ParseID(row.ID)
		if err != nil {
			return nil, fmt.Errorf("stored recipient id: %w", err)
		}
		out = append(out, appcampaigns.Claim{ID: id, Phone: row.Phone, FirstName: deref(row.FirstName)})
	}
	slices.SortFunc(out, func(a, b appcampaigns.Claim) int { return compareIDs(a.ID, b.ID) })
	return out, nil
}

func compareIDs(a, b shared.ID) int {
	for i := range a {
		if a[i] != b[i] {
			return int(a[i]) - int(b[i])
		}
	}
	return 0
}

// move updates one recipient in state from to the values set; a recipient
// not in from is campaigns.ErrInvalidTransition.
func move(ctx context.Context, id shared.ID, from campaigns.RecipientState, set map[string]any) error {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return err
	}
	res := db.Table("campaign_recipients").Where("tenant_id = ? AND id = ? AND state = ?", tenant.String(), id.String(), string(from)).
		Updates(set)
	ok, err := affected(res, "move the recipient")
	if err != nil {
		return err
	}
	if !ok {
		return campaigns.ErrInvalidTransition
	}
	return nil
}

// Release implements appcampaigns.Recipients.
func (*CampaignRecipients) Release(ctx context.Context, id shared.ID) error {
	return move(ctx, id, campaigns.RecipientClaimed, map[string]any{
		"state": string(campaigns.RecipientQueued), "claimed_at": nil, "updated_at": time.Now().UTC(),
	})
}

// Sent implements appcampaigns.Recipients. A message id another recipient
// of the store has is shared.ErrConflict.
func (*CampaignRecipients) Sent(ctx context.Context, id shared.ID, messageID string, now time.Time) error {
	return move(ctx, id, campaigns.RecipientClaimed, map[string]any{
		"state": string(campaigns.RecipientSent), "message_id": messageID, "sent_at": now.UTC(), "updated_at": now.UTC(),
	})
}

// Fail implements appcampaigns.Recipients.
func (*CampaignRecipients) Fail(ctx context.Context, id shared.ID, kind campaigns.FailureKind, now time.Time) error {
	if !kind.Valid() {
		return fmt.Errorf("fail a recipient as %q: %w", kind, shared.ErrInvalid)
	}
	return move(ctx, id, campaigns.RecipientClaimed, map[string]any{
		"state": string(campaigns.RecipientFailed), "failure_kind": string(kind), "updated_at": now.UTC(),
	})
}

// Skip implements appcampaigns.Recipients.
func (*CampaignRecipients) Skip(ctx context.Context, id shared.ID, now time.Time) error {
	return move(ctx, id, campaigns.RecipientClaimed, map[string]any{
		"state": string(campaigns.RecipientNotSent), "updated_at": now.UTC(),
	})
}

// CancelQueued implements appcampaigns.Recipients.
func (*CampaignRecipients) CancelQueued(ctx context.Context, campaign shared.ID, now time.Time) (int64, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	res := db.Exec(`UPDATE campaign_recipients SET state = 'not_sent', updated_at = ?
		WHERE tenant_id = ? AND campaign_id = ? AND state = 'queued'`, now.UTC(), tenant.String(), campaign.String())
	return res.RowsAffected, wrap("cancel the queued recipients", res.Error)
}

// FailStale implements appcampaigns.Recipients.
func (*CampaignRecipients) FailStale(ctx context.Context, before, now time.Time) (int64, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	res := db.Exec(`UPDATE campaign_recipients SET state = 'failed', failure_kind = 'other', updated_at = ?
		WHERE tenant_id = ? AND state = 'claimed' AND claimed_at < ?`, now.UTC(), tenant.String(), before.UTC())
	return res.RowsAffected, wrap("fail the stale claims", res.Error)
}

// Waiting implements appcampaigns.Recipients.
func (*CampaignRecipients) Waiting(ctx context.Context, campaign shared.ID) (int, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	var n int64
	err = db.Table("campaign_recipients").
		Where("tenant_id = ? AND campaign_id = ? AND state IN ('queued', 'claimed')", tenant.String(), campaign.String()).
		Count(&n).Error
	return int(n), wrap("count the waiting recipients", err)
}

// SentSince implements appcampaigns.Recipients.
func (*CampaignRecipients) SentSince(ctx context.Context, since time.Time) (int, time.Time, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, time.Time{}, err
	}
	var row struct {
		N      int        `gorm:"column:n"`
		Oldest *time.Time `gorm:"column:oldest"`
	}
	err = db.Raw(`SELECT count(*) AS n, min(sent_at) AS oldest FROM campaign_recipients
		WHERE tenant_id = ? AND sent_at >= ?`, tenant.String(), since.UTC()).Scan(&row).Error
	if err != nil {
		return 0, time.Time{}, wrap("count the messages sent", err)
	}
	var oldest time.Time
	if row.Oldest != nil {
		oldest = row.Oldest.UTC()
	}
	return row.N, oldest, nil
}

// LastSent implements appcampaigns.Recipients.
func (*CampaignRecipients) LastSent(ctx context.Context, campaign shared.ID) (time.Time, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return time.Time{}, err
	}
	var row struct {
		Last *time.Time `gorm:"column:last"`
	}
	err = db.Raw(`SELECT max(sent_at) AS last FROM campaign_recipients WHERE tenant_id = ? AND campaign_id = ?`,
		tenant.String(), campaign.String()).Scan(&row).Error
	if err != nil {
		return time.Time{}, wrap("read the last message sent", err)
	}
	if row.Last == nil {
		return time.Time{}, nil
	}
	return row.Last.UTC(), nil
}

// ApplyStatus implements appcampaigns.Recipients: only along the moves the
// recipient's state allows, so a late or repeated status changes nothing.
func (*CampaignRecipients) ApplyStatus(ctx context.Context, u appcampaigns.StatusUpdate) (string, bool, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return "", false, err
	}
	from := campaigns.MovesInto(u.To)
	if u.MessageID == "" || len(from) == 0 {
		return "", false, nil
	}
	states := make([]string, len(from))
	for i, s := range from {
		states[i] = string(s)
	}
	var failure any
	if u.To == campaigns.RecipientFailed {
		kind := u.Failure
		if !kind.Valid() {
			kind = campaigns.FailureOther
		}
		failure = string(kind)
	}
	var rows []struct {
		Phone *string `gorm:"column:phone"`
	}
	err = db.Raw(`UPDATE campaign_recipients SET state = ?, failure_kind = ?, updated_at = ?
		WHERE tenant_id = ? AND message_id = ? AND state IN ? RETURNING phone`,
		string(u.To), failure, u.At.UTC(), tenant.String(), u.MessageID, states).Scan(&rows).Error
	if err != nil {
		return "", false, wrap("apply a message status", err)
	}
	if len(rows) == 0 {
		return "", false, nil
	}
	return deref(rows[0].Phone), true, nil
}

// MarkStops implements appcampaigns.Recipients.
func (*CampaignRecipients) MarkStops(ctx context.Context, phones []string, at time.Time) (int64, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	if len(phones) == 0 {
		return 0, nil
	}
	res := db.Exec(`UPDATE campaign_recipients SET stopped_at = ?, updated_at = now()
		WHERE tenant_id = ? AND phone IN ? AND stopped_at IS NULL AND sent_at BETWEEN ? AND ?`,
		at.UTC(), tenant.String(), phones, at.Add(-campaigns.StopWindow).UTC(), at.UTC())
	return res.RowsAffected, wrap("mark the stops", res.Error)
}

// Tallies implements appcampaigns.Recipients.
func (*CampaignRecipients) Tallies(ctx context.Context, ids []shared.ID) (map[shared.ID]appcampaigns.Tally, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return nil, err
	}
	out := map[shared.ID]appcampaigns.Tally{}
	if len(ids) == 0 {
		return out, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = id.String()
		out[id] = appcampaigns.Tally{Failures: map[campaigns.FailureKind]int{}}
	}
	var rows []tallyRow
	err = db.Raw(`SELECT campaign_id, state, failure_kind, count(*) AS n, count(stopped_at) AS stops,
			max(updated_at) AS updated_at
		FROM campaign_recipients WHERE tenant_id = ? AND campaign_id IN ?
		GROUP BY campaign_id, state, failure_kind`, tenant.String(), keys).Scan(&rows).Error
	if err != nil {
		return nil, wrap("count the campaigns' recipients", err)
	}
	for _, row := range rows {
		id, err := shared.ParseID(row.CampaignID)
		if err != nil {
			return nil, fmt.Errorf("stored campaign id: %w", err)
		}
		t := out[id]
		row.add(&t)
		out[id] = t
	}
	return out, nil
}

type tallyRow struct {
	CampaignID  string    `gorm:"column:campaign_id"`
	State       string    `gorm:"column:state"`
	FailureKind *string   `gorm:"column:failure_kind"`
	N           int       `gorm:"column:n"`
	Stops       int       `gorm:"column:stops"`
	UpdatedAt   time.Time `gorm:"column:updated_at"`
}

func (row tallyRow) add(t *appcampaigns.Tally) {
	counts := map[campaigns.RecipientState]*int{
		campaigns.RecipientQueued: &t.Queued, campaigns.RecipientClaimed: &t.Claimed, campaigns.RecipientSent: &t.Sent,
		campaigns.RecipientDelivered: &t.Delivered, campaigns.RecipientRead: &t.Read, campaigns.RecipientFailed: &t.Failed,
		campaigns.RecipientNotSent: &t.NotSent,
	}
	if n, ok := counts[campaigns.RecipientState(row.State)]; ok {
		*n += row.N
	}
	if row.FailureKind != nil {
		t.Failures[campaigns.FailureKind(*row.FailureKind)] += row.N
	}
	t.Stops += row.Stops
	if row.UpdatedAt.After(t.UpdatedAt) {
		t.UpdatedAt = row.UpdatedAt.UTC()
	}
}

// EraseEnded implements appcampaigns.Recipients.
func (*CampaignRecipients) EraseEnded(ctx context.Context, before, now time.Time) (int64, error) {
	db, tenant, err := metaScope(ctx)
	if err != nil {
		return 0, err
	}
	res := db.Exec(`UPDATE campaign_recipients r SET phone = NULL, first_name = NULL, message_id = NULL,
			erased_at = ?, updated_at = ?
		FROM campaigns c
		WHERE r.tenant_id = ? AND c.tenant_id = r.tenant_id AND c.id = r.campaign_id
			AND c.finished_at < ? AND r.erased_at IS NULL`, now.UTC(), now.UTC(), tenant.String(), before.UTC())
	return res.RowsAffected, wrap("erase the ended campaigns' recipients", res.Error)
}
