package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	appcustomer "github.com/bergsantana/encomendo/backend/internal/app/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// customersPhoneKey is the unique key of (tenant_id, whatsapp_phone) in
// 0012_customers, which Postgres names after its columns.
const customersPhoneKey = "customers_tenant_id_whatsapp_phone_key"

// ordersOfCustomer joins the count and the newest creation time of a
// customer's orders, cancelled ones included. A lateral join reads each
// customer's orders through orders_tenant_customer_idx, and a customer with
// none still gets a row (a count of 0 and no date).
const ordersOfCustomer = `LEFT JOIN LATERAL (
	SELECT count(*) AS orders_count, max(created_at) AS last_order_at
	FROM orders
	WHERE orders.tenant_id = customers.tenant_id AND orders.customer_id = customers.id
) o ON true`

// Customers implements appcustomer.Repository on customers and
// customer_addresses, staff-only since 0021: a staff scope sees and writes
// only its own store's rows, and any other scope none. The store page finds
// its customer through ForStoreOrder alone.
//
// The GORM model leaves client_account_id out of every write: encomendo_app
// has no grant on it. Every update names its columns (the UPDATE grant
// covers only some).
//
// The CPF or CNPJ is stored sealed by box and bound to the customer
// (ADR 0042): the database never holds it in the clear.
type Customers struct{ box DocumentBox }

// NewCustomers returns the customers repository, sealing documents with box
// (PERSONAL_DATA_KEYS). A nil box stores and reads customers without a
// document only; one with a document is then an error.
func NewCustomers(box DocumentBox) *Customers { return &Customers{box: box} }

// documentColumns are the columns of c's document to write: on an update
// (inserting false), none when it did not change, so an unchanged document
// keeps its seal and its date; otherwise the sealed document and
// document_set_at = now() (ADR 0042). A new row always gets its document.
func (r *Customers) documentColumns(c *customer.Customer, inserting bool) (map[string]any, error) {
	if !inserting && !c.DocumentChanged() {
		return nil, nil
	}
	if inserting && c.Document().IsZero() {
		return nil, nil
	}
	doc, err := sealDocument(r.box, "customer", c.TenantID(), c.ID().String(), c.Document())
	if err != nil {
		return nil, err
	}
	if doc.Kind == nil {
		return map[string]any{"document_kind": nil, "document_ciphertext": nil, "document_key_id": nil, "document_set_at": nil}, nil
	}
	return map[string]any{
		"document_kind": *doc.Kind, "document_ciphertext": doc.Ciphertext, "document_key_id": *doc.KeyID,
		"document_set_at": gorm.Expr("now()"),
	}, nil
}

// Insert stores a new customer and its addresses. A number another customer
// of the store has is appcustomer.ErrPhoneTaken; a taken id, or an address
// id in use, is an error matching shared.ErrConflict.
func (r *Customers) Insert(ctx context.Context, c *customer.Customer) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.CustomerFromDomain(c)
	doc, err := r.documentColumns(c, true)
	if err != nil {
		return err
	}
	row := map[string]any{
		"tenant_id": m.TenantID, "id": m.ID, "name": m.Name, "whatsapp_phone": m.WhatsAppPhone, "email": m.Email,
		"notes": m.Notes, "version": m.Version,
	}
	for k, v := range doc {
		row[k] = v
	}
	if err := db.Model(&models.Customer{}).Create(row).Error; err != nil {
		return customerWrite("insert customer", err)
	}
	addresses := models.CustomerAddressesFromDomain(c)
	if len(addresses) == 0 {
		return nil
	}
	return wrap("insert customer addresses", db.Create(&addresses).Error)
}

// Update stores the customer's fields while the stored version is still
// c.Version(), and the next version, then replaces its addresses as a set.
// It returns shared.ErrVersionConflict for a stale version,
// customer.ErrNotFound when the customer is gone or not visible to the
// scope, appcustomer.ErrPhoneTaken for a number another customer has, and an
// error matching shared.ErrInvalid for an address id of another customer.
func (r *Customers) Update(ctx context.Context, c *customer.Customer) error {
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.CustomerFromDomain(c)
	doc, err := r.documentColumns(c, false)
	if err != nil {
		return err
	}
	cols := map[string]any{
		"name": m.Name, "whatsapp_phone": m.WhatsAppPhone, "email": m.Email, "notes": m.Notes,
		"version": c.Version() + 1, "updated_at": gorm.Expr("now()"),
	}
	for k, v := range doc {
		cols[k] = v
	}
	res := db.Model(&models.Customer{}).
		Where("tenant_id = ? AND id = ? AND version = ?", m.TenantID, m.ID, c.Version()).
		Updates(cols)
	if res.Error != nil {
		return customerWrite("update customer", res.Error)
	}
	if res.RowsAffected == 0 {
		return missingOrStale(db, "customers", c.TenantID(), m.ID, customer.ErrNotFound)
	}
	return replaceAddresses(db, c)
}

// replaceAddresses makes the customer's stored addresses exactly c's: the
// ones c no longer has are deleted and the others upserted with their new
// position and text.
//
// The upsert may update only a row of this customer. An id that belongs to
// another customer matches no row, which would drop the address silently, so
// it is refused as an invalid reference instead: a client's id must never
// reach another customer's address.
func replaceAddresses(db *gorm.DB, c *customer.Customer) error {
	rows := models.CustomerAddressesFromDomain(c)
	del := db.Where("tenant_id = ? AND customer_id = ?", c.TenantID().String(), c.ID().String())
	if len(rows) > 0 {
		ids := make([]string, 0, len(rows))
		for _, r := range rows {
			ids = append(ids, r.ID)
		}
		del = del.Where("id NOT IN ?", ids)
	}
	if err := del.Delete(&models.CustomerAddress{}).Error; err != nil {
		return wrap("delete customer addresses", err)
	}
	if len(rows) == 0 {
		return nil
	}
	res := db.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "id"}},
		Where:   clause.Where{Exprs: []clause.Expression{gorm.Expr("customer_addresses.customer_id = excluded.customer_id")}},
		DoUpdates: append(
			clause.AssignmentColumns([]string{"position", "label", "cep", "street", "number", "complement", "district", "city", "state"}),
			clause.Assignment{Column: clause.Column{Name: "updated_at"}, Value: gorm.Expr("now()")},
		),
	}).Create(&rows)
	if res.Error != nil {
		return wrap("save customer addresses", res.Error)
	}
	if res.RowsAffected != int64(len(rows)) {
		return fmt.Errorf("save customer addresses: an address id belongs to another customer: %w", shared.ErrInvalid)
	}
	return nil
}

// customerWrite maps the error of a write on customers: the unique number is
// appcustomer.ErrPhoneTaken, anything else as every repository does.
func customerWrite(doing string, err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == customersPhoneKey {
		return fmt.Errorf("%s: %w: %w", doing, appcustomer.ErrPhoneTaken, err)
	}
	return wrap(doing, err)
}

// ByID returns the customer with its addresses in order, or
// customer.ErrNotFound.
func (r *Customers) ByID(ctx context.Context, tenant shared.TenantID, id shared.CustomerID) (*customer.Customer, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	return r.loadCustomer(db, tenant, "tenant_id = ? AND id = ?", tenant.String(), id.String())
}

// ByPhone returns the store's customer with this number, or
// customer.ErrNotFound.
func (r *Customers) ByPhone(ctx context.Context, tenant shared.TenantID, phone string) (*customer.Customer, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	return r.loadCustomer(db, tenant, "tenant_id = ? AND whatsapp_phone = ?", tenant.String(), phone)
}

// loadCustomer reads the one customer of tenant matching the condition, its
// addresses by position, and opens its document.
func (r *Customers) loadCustomer(db *gorm.DB, tenant shared.TenantID, cond string, args ...any) (*customer.Customer, error) {
	var m models.Customer
	err := db.Where(cond, args...).Take(&m).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, customer.ErrNotFound
	}
	if err != nil {
		return nil, wrap("read customer", err)
	}
	var addresses []models.CustomerAddress
	err = db.Where("tenant_id = ? AND customer_id = ?", m.TenantID, m.ID).Order("position").Find(&addresses).Error
	if err != nil {
		return nil, wrap("read customer addresses", err)
	}
	doc, err := openDocument(r.box, "customer", tenant, m.ID, documentRow{
		Kind: m.DocumentKind, Ciphertext: m.DocumentCiphertext, KeyID: m.DocumentKeyID,
	})
	if err != nil {
		return nil, err
	}
	return m.ToDomain(addresses, doc)
}

// List returns one page of the store's customers by name in pt-BR order
// (encomendo_ptbr), then id, with the count and last date of their orders.
func (*Customers) List(ctx context.Context, tenant shared.TenantID, f appcustomer.ListFilter, page shared.PageRequest) (shared.Page[appcustomer.Summary], error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.Page[appcustomer.Summary]{}, err
	}
	rows, next, err := namePageRows(db, namePage{
		table: "customers", tenant: tenant, req: page,
		narrow: func(q *gorm.DB) *gorm.DB {
			return narrowCustomers(q.Joins(ordersOfCustomer).
				Select("customers.id, customers.name, customers.whatsapp_phone, o.orders_count, o.last_order_at"), f)
		},
	}, func(m models.CustomerSummary) string { return m.ID })
	if err != nil {
		return shared.Page[appcustomer.Summary]{}, err
	}
	out := shared.Page[appcustomer.Summary]{Items: make([]appcustomer.Summary, 0, len(rows)), NextCursor: next}
	for _, m := range rows {
		s, err := m.ToSummary()
		if err != nil {
			return shared.Page[appcustomer.Summary]{}, err
		}
		out.Items = append(out.Items, s)
	}
	return out, nil
}

// narrowCustomers keeps the customers whose name starts with the query,
// ignoring case and taking "%" and "_" literally, or whose number contains
// the query's digits.
func narrowCustomers(q *gorm.DB, f appcustomer.ListFilter) *gorm.DB {
	prefix := f.NamePrefix()
	if prefix == "" {
		return q
	}
	cond, args := "lower(customers.name) LIKE lower(?)", []any{likeEscaper.Replace(prefix) + "%"}
	if digits := f.PhoneDigits(); digits != "" {
		cond += " OR customers.whatsapp_phone LIKE ?"
		args = append(args, "%"+digits+"%")
	}
	return q.Where("("+cond+")", args...)
}

// ForStoreOrder returns the id of the store's customer with phone, or of a
// new one named name, through store_customer, in a store page scope (ADR
// 0033): a stored name never changes, and nothing else of the customer is
// read. It serves apporder.Customers.ForStoreOrder (adapter/inproc). The id
// is a UUIDv7 whose prefix tells when the phone first ordered, so it must
// never reach the client. A phone or name store_customer refuses is its
// 22023, a bug of the caller, who checked both.
//
// doc is the CPF or CNPJ the client typed (ADR 0042), required. The
// customer gets it, sealed and bound to it, through store_customer_document
// only when this transaction's store_customer just created the customer; any
// other customer keeps what it has, and differs reports that doc is not the
// customer's stored document (a customer with none differs). The customer's
// document is never changed and never leaves this method.
func (r *Customers) ForStoreOrder(ctx context.Context, phone, name string, doc customer.Document) (shared.CustomerID, bool, error) {
	db, err := conn(ctx)
	if err != nil {
		return shared.CustomerID{}, false, err
	}
	if !hasStore(ctx) {
		return shared.CustomerID{}, false, errStoreScope
	}
	if doc.IsZero() {
		return shared.CustomerID{}, false, fmt.Errorf("store page customer: no document: %w", customer.ErrInvalidCustomer)
	}
	var id string
	if err := db.Raw(`SELECT store_customer(?, ?)::text`, phone, name).Scan(&id).Error; err != nil {
		return shared.CustomerID{}, false, wrap("find or make the store page's customer", err)
	}
	c, err := shared.ParseCustomerID(id)
	if err != nil {
		return shared.CustomerID{}, false, fmt.Errorf("store_customer answered a bad id: %s", err.Error())
	}
	differs, err := r.storeDocument(db, txScope(ctx).TenantID, c, doc)
	if err != nil {
		return shared.CustomerID{}, false, err
	}
	return c, differs, nil
}

// storeFill is store_customer_document's answer.
type storeFill struct {
	Filled           bool    `gorm:"column:filled"`
	StoredKind       *string `gorm:"column:stored_kind"`
	StoredCiphertext []byte  `gorm:"column:stored_ciphertext"`
	StoredKeyID      *string `gorm:"column:stored_key_id"`
}

// storeDocument gives customer id of tenant the sealed doc when this
// transaction created it, and otherwise reports whether doc differs from the
// customer's stored document, none included.
func (r *Customers) storeDocument(db *gorm.DB, tenant shared.TenantID, id shared.CustomerID, doc customer.Document) (bool, error) {
	sealed, err := sealDocument(r.box, "customer", tenant, id.String(), doc)
	if err != nil {
		return false, err
	}
	var out storeFill
	err = db.Raw(`SELECT filled, stored_kind, stored_ciphertext, stored_key_id FROM store_customer_document(?, ?, ?, ?)`,
		id.String(), *sealed.Kind, sealed.Ciphertext, *sealed.KeyID).Scan(&out).Error
	if err != nil {
		return false, wrap("give the store page's customer its document", err)
	}
	if out.Filled {
		return false, nil
	}
	stored, err := openDocument(r.box, "customer", tenant, id.String(), documentRow{
		Kind: out.StoredKind, Ciphertext: out.StoredCiphertext, KeyID: out.StoredKeyID,
	})
	if err != nil {
		return false, err
	}
	return stored.IsZero() || !stored.Equal(doc), nil
}
