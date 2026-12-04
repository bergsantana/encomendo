//go:build integration

package rls_test

import (
	"bytes"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// TestStoreFn_FillDocumentPolicy pins 0032's customers.store_fn_fill_document
// on its own, not through store_customer_document: as encomendo_store_fn in a
// store page scope, an UPDATE reaches no customer that has a document and no
// customer this transaction did not create, so even a bug in the function
// cannot give an existing customer a document (ADR 0042). Only a customer
// inserted in the same transaction, without a document, is reachable.
func TestStoreFn_FillDocumentPolicy(t *testing.T) {
	t.Parallel()
	s := env.Seeder(t)
	db := s.DB()
	tenant := s.Tenant(s.User())
	withDoc, bare, fresh := pgtest.NewID().String(), pgtest.NewID().String(), pgtest.NewID().String()
	sealed := bytes.Repeat([]byte{7}, 40)
	if _, err := db.ExecContext(t.Context(), `INSERT INTO customers (tenant_id, id, name, whatsapp_phone, document_kind, document_ciphertext, document_key_id, document_set_at)
		VALUES ($1, $2, 'Com documento', '5592981230001', 'cpf', $3, 'k1', now()), ($1, $4, 'Sem documento', '5592981230002', NULL, NULL, NULL, NULL)`,
		tenant.String(), withDoc, sealed, bare); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	ctx := t.Context()
	if _, err := tx.ExecContext(ctx, setScopeSQL, tenant.String(), "", "", "", flagSetting(true)); err != nil {
		t.Fatal(err)
	}
	// The row a store_customer call would make, in this transaction.
	if _, err := tx.ExecContext(ctx, `INSERT INTO customers (tenant_id, id, name, whatsapp_phone) VALUES ($1, $2, 'Nova', '5592981230003')`,
		tenant.String(), fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.ExecContext(ctx, `SET LOCAL ROLE encomendo_store_fn`); err != nil {
		t.Fatal(err)
	}
	update := func(id string) int64 {
		t.Helper()
		res, err := tx.ExecContext(ctx, `UPDATE customers SET document_kind = 'cnpj', document_ciphertext = $2,
			document_key_id = 'k2', document_set_at = now() WHERE id = $1`, id, sealed)
		if err != nil {
			t.Fatalf("update %s: %v", id, err)
		}
		n, _ := res.RowsAffected()
		return n
	}
	if n := update(withDoc); n != 0 {
		t.Errorf("a customer with a document: %d rows changed, want 0", n)
	}
	if n := update(bare); n != 0 {
		t.Errorf("a customer made before this transaction, without a document: %d rows changed, want 0", n)
	}
	if n := update(fresh); n != 1 {
		t.Errorf("a customer this transaction made: %d rows changed, want 1", n)
	}
}
