//go:build integration

package postgres_test

import (
	"bytes"
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres"
	appshared "github.com/bergsantana/encomendo/backend/internal/app/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/test/contract/chargeports"
	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// The CPF and CNPJ of migration 0032's tests (ADR 0042).
func pgDocument(t *testing.T, kind, value string) customer.Document {
	t.Helper()
	d, err := customer.ParseDocument("document", kind, value)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// placeDocument stores a store page order of tenant's customer, keeping doc.
func (w *storeWorld) placeDocument(t *testing.T, doc customer.Document) (*order.Order, shared.Secret) {
	t.Helper()
	return w.placeWith(t, func(s *order.NewSpec) { s.Document = doc })
}

// The store page's OrderDocuments over store_order_document: the suite the
// fake passes in test/contract/chargeports.
func TestOrderDocuments_Contract(t *testing.T) {
	box := pgtest.DocumentBox(t)
	chargeports.RunOrderDocumentsContract(t, func(t *testing.T) chargeports.DocumentsHarness {
		worlds := map[shared.TenantID]*storeWorld{}
		return chargeports.DocumentsHarness{
			Documents: postgres.NewStoreOrderDocuments(box), Tx: postgres.NewTxManager(openApp(t)),
			NewStore: func(t *testing.T) chargeports.Store {
				w := newStoreWorld(t)
				worlds[w.tenant] = w
				return chargeports.Store{Tenant: w.tenant, User: w.user}
			},
			NewStoreOrder: func(t *testing.T, tenant shared.TenantID, doc customer.Document) shared.Secret {
				_, tok := worlds[tenant].placeDocument(t, doc)
				return tok
			},
		}
	})
}

// rawDocument reads a row's document columns past RLS.
func rawDocument(t *testing.T, db *sql.DB, table, id string) (kind, keyID string, ct []byte) {
	t.Helper()
	err := db.QueryRowContext(t.Context(), `SELECT document_kind, document_key_id, document_ciphertext FROM `+table+` WHERE id = $1`, id).
		Scan(&kind, &keyID, &ct)
	if err != nil {
		t.Fatal(err)
	}
	return kind, keyID, ct
}

// documentColumns lists table's columns whose name holds "document".
func documentColumns(t *testing.T, db *sql.DB, table string) []string {
	t.Helper()
	rows, err := db.QueryContext(t.Context(), `SELECT column_name FROM information_schema.columns
		WHERE table_name = $1 AND column_name LIKE '%document%' ORDER BY column_name`, table)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			t.Fatal(err)
		}
		out = append(out, c)
	}
	return out
}

// The database holds the document only sealed, never masked, and the audit
// log gets neither the sealed bytes, the key id nor any digit (ADR 0042).
func TestDocuments_SealedAtRestAndNotInTheAuditLog(t *testing.T) {
	w := newStoreWorld(t)
	doc := pgDocument(t, "cnpj", "12.ABC.345/01DE-35")
	o, _ := w.placeDocument(t, doc)
	for table, want := range map[string]string{
		"customers": "document_ciphertext document_key_id document_kind document_set_at",
		"orders":    "document_ciphertext document_differs document_key_id document_kind",
	} {
		if got := strings.Join(documentColumns(t, w.seed.DB(), table), " "); got != want {
			t.Errorf("%s document columns = %s, want %s", table, got, want)
		}
	}
	kind, keyID, ct := rawDocument(t, w.seed.DB(), "orders", o.ID().String())
	if kind != "cnpj" || keyID != "test" || bytes.Contains(ct, []byte("12ABC34501DE35")) || bytes.Contains(ct, []byte("34501")) {
		t.Errorf("order row: %s %s, ciphertext holds the document: %v", kind, keyID, bytes.Contains(ct, []byte("12ABC")))
	}

	repo := postgres.NewCustomers(pgtest.DocumentBox(t))
	c, err := customer.New(w.tenant, shared.CustomerID(pgtest.NewID()), customer.Spec{
		Name: "Ana", Phone: "5592981239911", Document: customer.DocumentSpec{Kind: "cpf", Value: "529.982.247-25"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.in(t, w.staff(), func(ctx context.Context) error { return repo.Insert(ctx, c) })
	kind, _, ct = rawDocument(t, w.seed.DB(), "customers", c.ID().String())
	if kind != "cpf" || bytes.Contains(ct, []byte("52998224725")) || bytes.Contains(ct, []byte("982247")) {
		t.Errorf("customer row: %s", kind)
	}

	rows, err := w.seed.DB().QueryContext(t.Context(), `SELECT new_row::text FROM audit_log
		WHERE tenant_id = $1 AND table_name IN ('customers', 'orders') AND new_row IS NOT NULL`, w.tenant.String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		var row string
		if err := rows.Scan(&row); err != nil {
			t.Fatal(err)
		}
		n++
		for _, leak := range []string{"document_ciphertext", "document_key_id", "document_masked", "52998224725", "982.247", "982247", "12ABC34501DE35", "34501", "\\x"} {
			if strings.Contains(row, leak) {
				t.Errorf("an audit row holds %s: %s", leak, row)
			}
		}
		if !strings.Contains(row, "document_kind") {
			t.Errorf("an audit row lacks the document's kind: %s", row)
		}
	}
	if n < 2 {
		t.Errorf("audit rows = %d, want the order's and the customer's", n)
	}
}

// A sealed document copied onto another order does not open there: it is
// bound to its row (ADR 0042).
func TestDocuments_BoundToTheirRow(t *testing.T) {
	w := newStoreWorld(t)
	a, _ := w.placeDocument(t, pgDocument(t, "cpf", "52998224725"))
	b, _ := w.placeDocument(t, pgDocument(t, "cnpj", "11222333000181"))
	_, err := w.seed.DB().ExecContext(t.Context(), `UPDATE orders SET (document_kind, document_ciphertext, document_key_id) =
		(SELECT document_kind, document_ciphertext, document_key_id FROM orders WHERE id = $1) WHERE id = $2`,
		a.ID().String(), b.ID().String())
	if err != nil {
		t.Fatal(err)
	}
	err = w.tx.WithinTx(appshared.WithScope(t.Context(), w.staff()), func(ctx context.Context) error {
		_, err := w.orders.ByID(ctx, w.tenant, b.ID())
		return err
	})
	if err == nil {
		t.Error("a document moved to another order opened")
	}
	w.in(t, w.staff(), func(ctx context.Context) error {
		rec, err := w.orders.ByID(ctx, w.tenant, a.ID())
		if err == nil && rec.Document.Reveal() != "52998224725" {
			t.Errorf("order A's document = %s", rec.Document.Masked())
		}
		return err
	})
}

// The order's copy is written once: encomendo_app may not change it.
func TestDocuments_TheOrdersCopyIsNeverUpdated(t *testing.T) {
	w := newStoreWorld(t)
	o, _ := w.placeDocument(t, pgDocument(t, "cpf", "52998224725"))
	err := w.tx.WithinTx(appshared.WithScope(t.Context(), w.staff()), func(ctx context.Context) error {
		return w.gorm.WithContext(ctx).Exec(`UPDATE orders SET document_differs = true WHERE id = ?`, o.ID().String()).Error
	})
	if err == nil || !strings.Contains(err.Error(), "42501") {
		t.Errorf("an update of the order's document = %v, want permission denied", err)
	}
}

// store_customer_document runs only in a store page scope, on the scope's
// own store's customer.
func TestStoreCustomerDocument_Scopes(t *testing.T) {
	w := newStoreWorld(t)
	other := newStoreWorld(t)
	call := func(s appshared.Scope, id shared.CustomerID) error {
		return w.tx.WithinTx(appshared.WithScope(t.Context(), s), func(ctx context.Context) error {
			return w.gorm.WithContext(ctx).Exec(`SELECT * FROM store_customer_document(?, 'cpf', ?, 'test')`,
				id.String(), bytes.Repeat([]byte{1}, 40)).Error
		})
	}
	if err := call(w.staff(), w.customer); err == nil {
		t.Error("a staff scope called store_customer_document")
	}
	if err := call(w.page(), other.customer); err == nil {
		t.Error("store_customer_document reached another store's customer")
	}
	var kind sql.NullString
	if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT document_kind FROM customers WHERE id = $1`, other.customer.String()).Scan(&kind); err != nil || kind.Valid {
		t.Errorf("the other store's customer got a document: %v %v", kind, err)
	}
}

// A save that does not change the document keeps its seal and its date; a
// new document is sealed again and stamped (ADR 0042).
func TestCustomers_ReSealOnlyAChangedDocument(t *testing.T) {
	w := newStoreWorld(t)
	repo := postgres.NewCustomers(pgtest.DocumentBox(t))
	c, err := customer.New(w.tenant, shared.CustomerID(pgtest.NewID()), customer.Spec{
		Name: "Ana", Phone: "5592981239912", Document: customer.DocumentSpec{Kind: "cpf", Value: "529.982.247-25"},
	})
	if err != nil {
		t.Fatal(err)
	}
	w.in(t, w.staff(), func(ctx context.Context) error { return repo.Insert(ctx, c) })
	seal := func() (ct []byte, at string) {
		t.Helper()
		if err := w.seed.DB().QueryRowContext(t.Context(), `SELECT document_ciphertext, document_set_at::text FROM customers WHERE id = $1`,
			c.ID().String()).Scan(&ct, &at); err != nil {
			t.Fatal(err)
		}
		return ct, at
	}
	ct0, at0 := seal()
	save := func(name string, doc customer.DocumentSpec) {
		t.Helper()
		w.in(t, w.staff(), func(ctx context.Context) error {
			cur, err := repo.ByID(ctx, w.tenant, c.ID())
			if err != nil {
				return err
			}
			if err := cur.Replace(customer.Spec{Name: name, Phone: cur.Phone(), Document: doc}, cur.Version()); err != nil {
				return err
			}
			return repo.Update(ctx, cur)
		})
	}
	save("Ana Maria", customer.DocumentSpec{Kind: "cpf", Value: "52998224725"})
	if ct1, at1 := seal(); !bytes.Equal(ct0, ct1) || at0 != at1 {
		t.Error("a save with the same document sealed or stamped it again")
	}
	save("Ana Maria", customer.DocumentSpec{Kind: "cnpj", Value: "11222333000181"})
	if ct2, at2 := seal(); bytes.Equal(ct0, ct2) || at2 == at0 {
		t.Error("a new document kept the old seal or date")
	}
}
