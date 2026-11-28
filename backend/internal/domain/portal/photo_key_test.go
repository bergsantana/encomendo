package portal

import (
	"errors"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func TestPortalPhotoKey_Format(t *testing.T) {
	t.Parallel()

	want := "t/" + tenantID.String() + "/portal/logo/" + photoID(4).String()
	if got := PortalPhotoKey(tenantID, SlotLogo, photoID(4)); got != want {
		t.Errorf("logo key = %q, want %q", got, want)
	}
	want = "t/" + tenantID.String() + "/portal/cover/" + photoID(4).String()
	if got := PortalPhotoKey(tenantID, SlotCover, photoID(4)); got != want {
		t.Errorf("cover key = %q, want %q", got, want)
	}
}

func TestPortalPhotoKey_RoundTrip(t *testing.T) {
	t.Parallel()

	for _, slot := range []PhotoSlot{SlotLogo, SlotCover} {
		id, err := ParsePortalPhotoKey(PortalPhotoKey(tenantID, slot, photoID(4)), tenantID, slot)
		if err != nil || id != photoID(4) {
			t.Errorf("%s: ParsePortalPhotoKey = %v, %v", slot, id, err)
		}
	}
}

// Every key that is not exactly the caller's own is refused the same way.
func TestParsePortalPhotoKey_RefusesEveryOtherKey(t *testing.T) {
	t.Parallel()

	other := shared.TenantID(newID(9))
	own := PortalPhotoKey(tenantID, SlotLogo, photoID(4))
	tests := []struct {
		name   string
		key    string
		tenant shared.TenantID
		slot   PhotoSlot
	}{
		{"empty", "", tenantID, SlotLogo},
		{"another store's", PortalPhotoKey(other, SlotLogo, photoID(4)), tenantID, SlotLogo},
		{"the other slot", PortalPhotoKey(tenantID, SlotCover, photoID(4)), tenantID, SlotLogo},
		{"a catalog photo", "t/" + tenantID.String() + "/items/" + newID(2).String() + "/" + photoID(4).String(), tenantID, SlotLogo},
		{"a trailing segment", own + "/x", tenantID, SlotLogo},
		{"dot dot", "t/" + tenantID.String() + "/portal/logo/../" + photoID(4).String(), tenantID, SlotLogo},
		{"an upper-case id", strings.ToUpper(own[:len(own)-36]) + strings.ToUpper(photoID(4).String()), tenantID, SlotLogo},
		{"an encoded slash", strings.Replace(own, "/logo/", "%2Flogo/", 1), tenantID, SlotLogo},
		{"not an id", "t/" + tenantID.String() + "/portal/logo/photo", tenantID, SlotLogo},
		{"no tenant", own, shared.TenantID{}, SlotLogo},
		{"unknown slot", own, tenantID, PhotoSlot("banner")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			_, err := ParsePortalPhotoKey(tt.key, tt.tenant, tt.slot)
			if !errors.Is(err, ErrInvalidPhotoKey) || !errors.Is(err, shared.ErrInvalid) {
				t.Errorf("err = %v, want ErrInvalidPhotoKey (an ErrInvalid)", err)
			}
		})
	}
}

func TestParsePhotoSlot(t *testing.T) {
	t.Parallel()

	for _, s := range []string{"logo", "cover"} {
		if got, err := ParsePhotoSlot(s); err != nil || string(got) != s {
			t.Errorf("ParsePhotoSlot(%q) = %q, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "Logo", "banner"} {
		if _, err := ParsePhotoSlot(s); !errors.Is(err, ErrInvalidPhotoKey) {
			t.Errorf("ParsePhotoSlot(%q) err = %v, want ErrInvalidPhotoKey", s, err)
		}
	}
}
