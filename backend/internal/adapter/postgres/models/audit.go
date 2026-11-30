package models

import (
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// AuditRow maps one audit_log row as the transaction page query selects it.
// The log is written by the audit_row() trigger only and read here, so the
// model has no FromDomain. The jsonb columns and the xid8 are selected as
// text and decoded in ToDomain.
type AuditRow struct {
	ID          int64     `gorm:"column:id"`
	At          time.Time `gorm:"column:at"`
	TableName   string    `gorm:"column:table_name"`
	Action      string    `gorm:"column:action"`
	ActorUserID *string   `gorm:"column:actor_user_id"`
	ActorKind   string    `gorm:"column:actor_kind"`
	OldRow      *string   `gorm:"column:old_row"`
	NewRow      *string   `gorm:"column:new_row"`
	// Xact is xact_id::text, nil for a row written before 0023.
	Xact *string `gorm:"column:xact"`
}

// ToDomain rebuilds the row of tenant. Actor is set for a member's row only.
func (m AuditRow) ToDomain(tenant shared.TenantID) (audit.Row, error) {
	row := audit.Row{
		Tenant: tenant, ID: m.ID, At: m.At.UTC(), Table: m.TableName,
		Action: audit.RowAction(m.Action), ActorKind: audit.ActorKind(m.ActorKind),
	}
	if m.Xact != nil {
		x, err := strconv.ParseUint(*m.Xact, 10, 64)
		if err != nil {
			return audit.Row{}, fmt.Errorf("audit row %d: transaction id %q: %w", m.ID, *m.Xact, err)
		}
		row.Xact = x
	}
	if row.ActorKind == audit.ActorMember && m.ActorUserID != nil {
		user, err := parseID[shared.UserID](*m.ActorUserID)
		if err != nil {
			return audit.Row{}, fmt.Errorf("audit row %d: %w", m.ID, err)
		}
		row.Actor = user
	}
	var err error
	if row.Old, err = decodeAuditJSON(m.OldRow); err != nil {
		return audit.Row{}, fmt.Errorf("audit row %d: old_row: %w", m.ID, err)
	}
	if row.New, err = decodeAuditJSON(m.NewRow); err != nil {
		return audit.Row{}, fmt.Errorf("audit row %d: new_row: %w", m.ID, err)
	}
	return row, nil
}

// decodeAuditJSON reads a row image; an absent image (an insert's old row, a
// delete's new row) is a nil map.
func decodeAuditJSON(s *string) (map[string]json.RawMessage, error) {
	if s == nil {
		return nil, nil
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal([]byte(*s), &out); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	return out, nil
}
