package portal

import (
	"strings"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// PhotoSlot is where a store's branding photo goes: the logo, the cover or
// the footer photo.
type PhotoSlot string

// The slots, as the contract spells them in /portal/photos/{slot}.
const (
	SlotLogo   PhotoSlot = "logo"
	SlotCover  PhotoSlot = "cover"
	SlotFooter PhotoSlot = "footer" // "Imagem do rodapé" (ADR 0037)
)

// ParsePhotoSlot returns the slot named s, or ErrInvalidPhotoKey when s is
// not "logo", "cover" or "footer".
func ParsePhotoSlot(s string) (PhotoSlot, error) {
	if slot := PhotoSlot(s); slot.valid() {
		return slot, nil
	}
	return "", ErrInvalidPhotoKey
}

func (s PhotoSlot) valid() bool { return s == SlotLogo || s == SlotCover || s == SlotFooter }

func keyPrefix(tenant shared.TenantID, slot PhotoSlot) string {
	return "t/" + tenant.String() + "/portal/" + string(slot) + "/"
}

// PortalPhotoKey returns the storage key of photo id in slot of tenant:
// t/{tenant}/portal/{logo|cover|footer}/{id}, the id in its lowercase
// canonical form. The slot must be valid; migrations 0020 and 0027 hold every
// stored key to this prefix.
//
//nolint:revive // the name is fixed by docs/plans/m7-code-design.md 1.4 and used by the later steps; it mirrors catalog.PhotoKey
func PortalPhotoKey(tenant shared.TenantID, slot PhotoSlot, id shared.PhotoID) string {
	return keyPrefix(tenant, slot) + id.String()
}

// ParsePortalPhotoKey returns the photo id of key when key is exactly the key
// PortalPhotoKey builds for tenant and slot: the caller's own store, this
// slot's folder, a canonical id and nothing after it. Any other key, another
// store's or slot's, one with a trailing segment, "..", an encoded slash or
// an upper-case id, is ErrInvalidPhotoKey, the same answer as a key nobody
// uploaded to (ADR 0025). Comparing with the rebuilt key refuses every other
// spelling of the same photo.
func ParsePortalPhotoKey(key string, tenant shared.TenantID, slot PhotoSlot) (shared.PhotoID, error) {
	if tenant.IsZero() || !slot.valid() {
		return shared.PhotoID{}, ErrInvalidPhotoKey
	}
	rest, ok := strings.CutPrefix(key, keyPrefix(tenant, slot))
	if !ok {
		return shared.PhotoID{}, ErrInvalidPhotoKey
	}
	id, err := shared.ParsePhotoID(rest)
	if err != nil || PortalPhotoKey(tenant, slot, id) != key {
		return shared.PhotoID{}, ErrInvalidPhotoKey
	}
	return id, nil
}
