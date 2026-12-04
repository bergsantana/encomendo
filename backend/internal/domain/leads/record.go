package leads

import (
	"fmt"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Record is a lead as a repository stores it.
type Record struct {
	TenantID     shared.TenantID
	ID           shared.ID
	Name         string
	Phone        string
	Email        string
	Status       Status
	Source       SourceKind
	SourceAd     shared.ID
	Order        shared.OrderID
	OrderNumber  int
	LastActivity time.Time
	CreatedAt    time.Time
	AnonymizedAt time.Time
	CreatedBy    shared.UserID
	Version      int
}

// Restore rebuilds a stored lead. It returns ErrInvalidRecord when the
// record breaks a rule a stored lead always keeps.
func Restore(r Record) (*Lead, error) {
	_, statusErr := ParseStatus(string(r.Status))
	bad := statusErr != nil || r.TenantID.IsZero() || r.ID.IsZero() || r.Version < 1 ||
		(r.Source != SourceMetaForm && r.Source != SourceStaff) ||
		(r.AnonymizedAt.IsZero() && (r.Name == "" || r.Phone == "")) ||
		(!r.Order.IsZero() && r.Status != StatusConverted)
	if bad {
		return nil, fmt.Errorf("restore lead %v: %w", r.ID, ErrInvalidRecord)
	}
	return &Lead{
		tenantID: r.TenantID, id: r.ID, name: r.Name, phone: r.Phone, email: r.Email, status: r.Status,
		source: r.Source, sourceAd: r.SourceAd, order: r.Order, orderNumber: r.OrderNumber,
		lastActivity: r.LastActivity, createdAt: r.CreatedAt, anonymizedAt: r.AnonymizedAt,
		createdBy: r.CreatedBy, version: r.Version,
	}, nil
}

// Record returns the lead as a repository stores it.
func (l *Lead) Record() Record {
	return Record{
		TenantID: l.tenantID, ID: l.id, Name: l.name, Phone: l.phone, Email: l.email, Status: l.status,
		Source: l.source, SourceAd: l.sourceAd, Order: l.order, OrderNumber: l.orderNumber,
		LastActivity: l.lastActivity, CreatedAt: l.createdAt, AnonymizedAt: l.anonymizedAt,
		CreatedBy: l.createdBy, Version: l.version,
	}
}

// TenantID returns the store.
func (l *Lead) TenantID() shared.TenantID { return l.tenantID }

// ID returns the lead's id.
func (l *Lead) ID() shared.ID { return l.id }

// Name returns the person's name, "" once erased.
func (l *Lead) Name() string { return l.name }

// Phone returns the WhatsApp number as digits with the country code, ""
// once erased.
func (l *Lead) Phone() string { return l.phone }

// Email returns the address, or "" when none was given or once erased.
func (l *Lead) Email() string { return l.email }

// Status returns where the lead is in the follow-up.
func (l *Lead) Status() Status { return l.status }

// Source returns where the lead first came from.
func (l *Lead) Source() SourceKind { return l.source }

// SourceAd returns Encomendo's ad of the first form, zero for none.
func (l *Lead) SourceAd() shared.ID { return l.sourceAd }

// Order returns the order "Criar pedido" made and its number, zero for none.
func (l *Lead) Order() (shared.OrderID, int) { return l.order, l.orderNumber }

// LastActivity returns the latest form, status change, note or correction.
func (l *Lead) LastActivity() time.Time { return l.lastActivity }

// CreatedAt returns when the lead arrived.
func (l *Lead) CreatedAt() time.Time { return l.createdAt }

// AnonymizedAt returns when the data were erased, zero when they were not.
func (l *Lead) AnonymizedAt() time.Time { return l.anonymizedAt }

// Anonymized reports whether the data were erased.
func (l *Lead) Anonymized() bool { return !l.anonymizedAt.IsZero() }

// CreatedBy returns the staff member who added the lead, zero for a form.
func (l *Lead) CreatedBy() shared.UserID { return l.createdBy }

// Version returns the version the lead was read at, 0 for a new lead.
func (l *Lead) Version() int { return l.version }

// NewEntries returns a copy of the entries added since the lead was built or
// restored, oldest first.
func (l *Lead) NewEntries() []Entry { return append([]Entry(nil), l.added...) }

// ErasesEntries reports whether Anonymize ran on this lead: the repository
// then erases the stored entries' answers, opt-in and text too.
func (l *Lead) ErasesEntries() bool { return l.erased }
