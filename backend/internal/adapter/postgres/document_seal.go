package postgres

import (
	"errors"
	"fmt"

	"github.com/bergsantana/encomendo/backend/internal/domain/customer"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// DocumentBox seals the clients' CPFs and CNPJs at rest (ADR 0042):
// *secretbox.Box built from PERSONAL_DATA_KEYS. Seal answers nonce ||
// ciphertext and the id of the key that sealed it; Open needs both and the
// same bind.
type DocumentBox interface {
	Seal(plain, bind []byte) ([]byte, string, error)
	Open(ciphertext []byte, keyID string, bind []byte) ([]byte, error)
}

// errNoDocumentBox is a wiring bug: a repository that stores documents was
// built without a box.
var errNoDocumentBox = errors.New("postgres: no document box (PERSONAL_DATA_KEYS)")

// documentRow is the sealed document columns of customers and orders, all
// set or all null (0032). No column holds the document in the clear, not even
// masked: Masked is computed after opening.
type documentRow struct {
	Kind       *string
	Ciphertext []byte
	KeyID      *string
}

// documentBind is the additional data a document is sealed with: the table's
// row kind, the store and the row. A sealed document copied to another row,
// another store or the other table no longer opens.
func documentBind(row string, tenant shared.TenantID, id string) []byte {
	return []byte("encomendo/document/v1|" + row + "|" + tenant.String() + "|" + id)
}

// sealDocument returns the columns of d for the row (row is "customer" or
// "order"): all null for the zero Document. The document itself never leaves
// this function unsealed.
func sealDocument(box DocumentBox, row string, tenant shared.TenantID, id string, d customer.Document) (documentRow, error) {
	if d.IsZero() {
		return documentRow{}, nil
	}
	if box == nil {
		return documentRow{}, errNoDocumentBox
	}
	ct, keyID, err := box.Seal([]byte(d.Reveal()), documentBind(row, tenant, id))
	if err != nil {
		return documentRow{}, fmt.Errorf("seal the %s's document: %w", row, err)
	}
	kind := string(d.Kind())
	return documentRow{Kind: &kind, Ciphertext: ct, KeyID: &keyID}, nil
}

// openDocument reads the columns of a row back: the zero Document when they
// are null. A ciphertext that does not open, or opens to something that is
// not a document of its kind, is an error: a broken or moved row, never input.
func openDocument(box DocumentBox, row string, tenant shared.TenantID, id string, r documentRow) (customer.Document, error) {
	if r.Kind == nil || r.KeyID == nil || len(r.Ciphertext) == 0 {
		return customer.Document{}, nil
	}
	if box == nil {
		return customer.Document{}, errNoDocumentBox
	}
	plain, err := box.Open(r.Ciphertext, *r.KeyID, documentBind(row, tenant, id))
	if err != nil {
		return customer.Document{}, fmt.Errorf("open the document of %s %s: %w", row, id, err)
	}
	d, err := customer.RestoreDocument(customer.DocumentKind(*r.Kind), string(plain))
	if err != nil {
		return customer.Document{}, fmt.Errorf("open the document of %s %s: %w", row, id, err)
	}
	return d, nil
}
