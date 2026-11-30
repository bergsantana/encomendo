package postgres

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/bergsantana/encomendo/backend/internal/adapter/postgres/models"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// RefreshTokens implements appidentity.RefreshTokens on refresh_families and
// refresh_tokens, following the lock protocol of ADR 0013, for staff and
// client families alike (ADR 0033). Every query that reads or changes a
// family or a token names its audience as a bound parameter (audienceIs),
// so a call for one audience finds and changes nothing of the other. The
// tables are global: they work in every scope but the store page's, which
// 0021's fence shuts out.
type RefreshTokens struct{}

// NewRefreshTokens returns the refresh tokens repository.
func NewRefreshTokens() *RefreshTokens { return &RefreshTokens{} }

// audienceIs is the condition every family and token query carries, bound
// to the audience the caller names.
const audienceIs = "audience = ?"

// knownAudience returns an error for an audience neither staff nor client
// families have, before any statement: only a wiring mistake passes one,
// and it matches no sentinel, so it is a 500.
func knownAudience(aud shared.Audience) error {
	if aud != shared.AudienceBackoffice && aud != shared.AudienceClient {
		return fmt.Errorf("postgres: refresh tokens of unknown audience %q", aud)
	}
	return nil
}

// CreateFamily stores a new staff family. It refuses any other, as the port
// says, before any statement.
func (r *RefreshTokens) CreateFamily(ctx context.Context, f identity.RefreshFamily) error {
	return r.createFamily(ctx, shared.AudienceBackoffice, f)
}

// CreateClientFamily stores a new client family. It refuses any other
// before any statement; a family of an account that does not exist is
// refused by the foreign key, an error matching shared.ErrInvalid.
func (r *RefreshTokens) CreateClientFamily(ctx context.Context, f identity.RefreshFamily) error {
	return r.createFamily(ctx, shared.AudienceClient, f)
}

func (*RefreshTokens) createFamily(ctx context.Context, aud shared.Audience, f identity.RefreshFamily) error {
	if f.Audience() != aud {
		return fmt.Errorf("postgres: a family of audience %q stored as %q", f.Audience(), aud)
	}
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.FamilyFromDomain(f)
	return wrap("create refresh family", db.Create(&m).Error)
}

// InsertRefreshToken stores a new token of an existing family of audience
// aud; the composite key refuses a family of the other audience.
func (*RefreshTokens) InsertRefreshToken(ctx context.Context, aud shared.Audience, t identity.RefreshToken) error {
	if err := knownAudience(aud); err != nil {
		return err
	}
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	m := models.TokenFromDomain(aud, t)
	return wrap("insert refresh token", db.Create(&m).Error)
}

// RefreshTokenByHash finds a token of audience aud by its hash, with its
// family.
func (r *RefreshTokens) RefreshTokenByHash(ctx context.Context, aud shared.Audience, hash shared.SecretHash) (identity.RefreshToken, identity.RefreshFamily, error) {
	if err := knownAudience(aud); err != nil {
		return identity.RefreshToken{}, identity.RefreshFamily{}, err
	}
	db, err := conn(ctx)
	if err != nil {
		return identity.RefreshToken{}, identity.RefreshFamily{}, err
	}
	var m models.RefreshToken
	if err := db.Where("token_hash = ? AND "+audienceIs, hash[:], string(aud)).Take(&m).Error; err != nil {
		return identity.RefreshToken{}, identity.RefreshFamily{}, wrap("read refresh token", err)
	}
	tok, err := m.ToDomain()
	if err != nil {
		return identity.RefreshToken{}, identity.RefreshFamily{}, err
	}
	fam, err := r.family(db, aud, m.FamilyID)
	return tok, fam, err
}

// RefreshTokenByID reads a token of audience aud again.
func (*RefreshTokens) RefreshTokenByID(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID) (identity.RefreshToken, error) {
	if err := knownAudience(aud); err != nil {
		return identity.RefreshToken{}, err
	}
	db, err := conn(ctx)
	if err != nil {
		return identity.RefreshToken{}, err
	}
	var m models.RefreshToken
	if err := db.Where("id = ? AND "+audienceIs, shared.ID(id).String(), string(aud)).Take(&m).Error; err != nil {
		return identity.RefreshToken{}, wrap("read refresh token", err)
	}
	return m.ToDomain()
}

// LockFamily locks the family row of audience aud FOR UPDATE and returns it
// as it is then.
func (r *RefreshTokens) LockFamily(ctx context.Context, aud shared.Audience, id identity.FamilyID) (identity.RefreshFamily, error) {
	if err := knownAudience(aud); err != nil {
		return identity.RefreshFamily{}, err
	}
	db, err := conn(ctx)
	if err != nil {
		return identity.RefreshFamily{}, err
	}
	return r.family(db, aud, shared.ID(id).String(), forUpdate)
}

func (*RefreshTokens) family(db *gorm.DB, aud shared.Audience, id string, locks ...clause.Locking) (identity.RefreshFamily, error) {
	q := db.Where("id = ? AND "+audienceIs, id, string(aud))
	for _, l := range locks {
		q = q.Clauses(l)
	}
	var m models.RefreshFamily
	if err := q.Take(&m).Error; err != nil {
		return identity.RefreshFamily{}, wrap("read refresh family", err)
	}
	return m.ToDomain()
}

// MarkRefreshTokenUsed sets used_at while the token is neither used nor
// superseded, and reports whether it did.
func (*RefreshTokens) MarkRefreshTokenUsed(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID, at time.Time) (bool, error) {
	return setOnce(ctx, aud, id, "used_at", at, "mark refresh token used")
}

// SupersedeRefreshToken sets superseded_at under the same condition.
func (*RefreshTokens) SupersedeRefreshToken(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID, at time.Time) (bool, error) {
	return setOnce(ctx, aud, id, "superseded_at", at, "supersede refresh token")
}

func setOnce(ctx context.Context, aud shared.Audience, id identity.RefreshTokenID, column string, at time.Time, doing string) (bool, error) {
	if err := knownAudience(aud); err != nil {
		return false, err
	}
	db, err := conn(ctx)
	if err != nil {
		return false, err
	}
	res := db.Model(&models.RefreshToken{}).
		Where("id = ? AND used_at IS NULL AND superseded_at IS NULL AND "+audienceIs, shared.ID(id).String(), string(aud)).
		Update(column, at)
	return affected(res, doing)
}

// SetSuccessor points a used token at next, a token of its family. It
// returns shared.ErrNotFound when no used token of audience aud has this
// id.
func (*RefreshTokens) SetSuccessor(ctx context.Context, aud shared.Audience, id, next identity.RefreshTokenID) error {
	if err := knownAudience(aud); err != nil {
		return err
	}
	db, err := conn(ctx)
	if err != nil {
		return err
	}
	res := db.Model(&models.RefreshToken{}).
		Where("id = ? AND used_at IS NOT NULL AND "+audienceIs, shared.ID(id).String(), string(aud)).
		Update("replaced_by", shared.ID(next).String())
	ok, err := affected(res, "set refresh token successor")
	if err != nil {
		return err
	}
	if !ok {
		return notFound("set refresh token successor")
	}
	return nil
}

// RevokeFamily revokes a live family of audience aud at at, then reads, in
// a later statement, the jtis of its tokens created after issuedSince.
func (*RefreshTokens) RevokeFamily(ctx context.Context, aud shared.Audience, id identity.FamilyID, at, issuedSince time.Time) ([]shared.ID, error) {
	if err := knownAudience(aud); err != nil {
		return nil, err
	}
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	key := shared.ID(id).String()
	if err := db.Model(&models.RefreshFamily{}).Where("id = ? AND revoked_at IS NULL AND "+audienceIs, key, string(aud)).
		Update("revoked_at", at).Error; err != nil {
		return nil, wrap("revoke refresh family", err)
	}
	return jtis(db.Where("family_id = ? AND created_at > ? AND "+audienceIs, key, issuedSince, string(aud)))
}

// RevokeUserFamilies locks every staff family of the user, revokes the live
// ones, and reads the jtis in a later statement. It never touches a client
// family: a user id is never a client account's.
func (*RefreshTokens) RevokeUserFamilies(ctx context.Context, user shared.UserID, at, issuedSince time.Time) ([]shared.ID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	staff := string(shared.AudienceBackoffice)
	var locked []string
	if err := db.Model(&models.RefreshFamily{}).Clauses(forUpdate).Where("user_id = ? AND "+audienceIs, user.String(), staff).
		Order("id").Pluck("id", &locked).Error; err != nil {
		return nil, wrap("lock refresh families", err)
	}
	if len(locked) == 0 {
		return []shared.ID{}, nil
	}
	if err := db.Model(&models.RefreshFamily{}).Where("id IN ? AND revoked_at IS NULL AND "+audienceIs, locked, staff).
		Update("revoked_at", at).Error; err != nil {
		return nil, wrap("revoke refresh families", err)
	}
	return jtis(db.Where("family_id IN ? AND created_at > ? AND "+audienceIs, locked, issuedSince, staff))
}

// RevokeClientFamilies locks the client account's row, then every family
// of the account, revokes the live ones, and reads the jtis in a later
// statement, as RevokeUserFamilies does. Locking the account first makes a
// sign-in on another device, whose new family takes a key share on that
// row, wait until the transaction ends, so no family slips in between the
// revoke and a deletion (security review of step 8.8). It never touches a
// staff family.
func (*RefreshTokens) RevokeClientFamilies(ctx context.Context, account shared.ClientAccountID, at, issuedSince time.Time) ([]shared.ID, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var held []string
	if err := db.Model(&models.ClientAccount{}).Clauses(forUpdate).Where("id = ?", account.String()).Pluck("id", &held).Error; err != nil {
		return nil, wrap("lock client account", err)
	}
	client := string(shared.AudienceClient)
	var locked []string
	if err := db.Model(&models.RefreshFamily{}).Clauses(forUpdate).Where("client_account_id = ? AND "+audienceIs, account.String(), client).
		Order("id").Pluck("id", &locked).Error; err != nil {
		return nil, wrap("lock client refresh families", err)
	}
	if len(locked) == 0 {
		return []shared.ID{}, nil
	}
	if err := db.Model(&models.RefreshFamily{}).Where("id IN ? AND revoked_at IS NULL AND "+audienceIs, locked, client).
		Update("revoked_at", at).Error; err != nil {
		return nil, wrap("revoke client refresh families", err)
	}
	return jtis(db.Where("family_id IN ? AND created_at > ? AND "+audienceIs, locked, issuedSince, client))
}

func jtis(q *gorm.DB) ([]shared.ID, error) {
	var raw []string
	if err := q.Model(&models.RefreshToken{}).Order("created_at, id").Pluck("access_jti", &raw).Error; err != nil {
		return nil, wrap("read access jtis", err)
	}
	out := make([]shared.ID, 0, len(raw))
	for _, s := range raw {
		id, err := shared.ParseID(s)
		if err != nil {
			return nil, wrap("read access jtis", err)
		}
		out = append(out, id)
	}
	return out, nil
}
