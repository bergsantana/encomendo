package audit

import (
	"encoding/json"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/audit"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// FormerMemberName is shown for a member whose name is unknown.
const FormerMemberName = "Ex-membro"

// EntryView is one write as the admin shows it (AuditEntry). It carries no
// transaction id, row id or table name: only the opaque ID leaves.
type EntryView struct {
	ID      string       `json:"id"` // opaque and stable across pages
	At      time.Time    `json:"at"`
	Actor   ActorView    `json:"actor"`
	Action  audit.Action `json:"action"`
	Area    audit.Area   `json:"area"`
	Subject SubjectView  `json:"subject"`
	Changes []ChangeView `json:"changes"`
}

// ActorView says who acted. UserID and Name are set only for a staff
// member; every other kind carries its kind alone, so a client account id,
// which spans stores, never reaches a store.
type ActorView struct {
	Kind   audit.ActorKind `json:"kind"`
	UserID *shared.UserID  `json:"userId,omitempty"`
	Name   string          `json:"name,omitempty"`
}

// SubjectView is what a write was about. Label is empty when the reader may
// not read the subject, and the screen shows the kind's word.
type SubjectView struct {
	Kind  audit.SubjectKind `json:"kind"`
	ID    string            `json:"id,omitempty"`
	Label string            `json:"label,omitempty"`
}

// ChangeView is one field an entry shows. From is absent on an insert and
// To on a delete; a JSON null is an empty value.
type ChangeView struct {
	Row      audit.RowAction `json:"row"`
	Part     string          `json:"part,omitempty"`
	Field    string          `json:"field"`
	Label    string          `json:"label"`
	Kind     audit.FieldKind `json:"kind"`
	From     json.RawMessage `json:"from,omitempty"`
	To       json.RawMessage `json:"to,omitempty"`
	Currency string          `json:"currency,omitempty"`
}
