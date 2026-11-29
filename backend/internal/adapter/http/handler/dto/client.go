package dto

import (
	"time"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
)

// EmptyRequest is the {} body of the client calls that need no input: the
// body is required so the origin and Content-Type checks apply.
type EmptyRequest struct{}

// ClientEmailCodeRequest is POST /auth/client/email-code.
type ClientEmailCodeRequest struct {
	Email string `json:"email"`
}

// ClientVerifyCodeRequest is POST /auth/client/email-code/verify.
type ClientVerifyCodeRequest struct {
	Email      string `json:"email"`
	Code       string `json:"code"`
	GoogleLink string `json:"googleLink"`
}

// ClientGoogleRequest is POST /auth/client/google.
type ClientGoogleRequest struct {
	IDToken string `json:"idToken"`
	Nonce   string `json:"nonce"`
}

// RenameClientRequest is PUT /api/v1/me. Version is a pointer so a missing
// one is told from a wrong one.
type RenameClientRequest struct {
	Name    string `json:"name"`
	Version *int   `json:"version"`
}

// GoogleNonce is the GoogleNonce schema.
type GoogleNonce struct {
	Nonce string `json:"nonce"`
}

// ClientProfile is the ClientProfile schema: the account as its owner sees
// it, nothing any store knows about the client.
type ClientProfile struct {
	ID      string   `json:"id"`
	Name    string   `json:"name,omitempty"`
	Emails  []string `json:"emails"`
	Google  bool     `json:"google"`
	Version int      `json:"version"`
}

// NewClientProfile maps a profile view.
func NewClientProfile(v appidentity.ClientProfileView) ClientProfile {
	emails := v.Emails
	if emails == nil {
		emails = []string{}
	}
	return ClientProfile{ID: v.ID.String(), Name: v.Name, Emails: emails, Google: v.Google, Version: v.Version}
}

// ClientSession is the ClientSession schema. The refresh token is never in
// it: it travels only as the client cookie (ADR 0033).
type ClientSession struct {
	AccessToken     string        `json:"accessToken"`
	AccessExpiresAt time.Time     `json:"accessExpiresAt"`
	Account         ClientProfile `json:"account"`
}

// NewClientSession maps a client session, leaving its refresh token out.
func NewClientSession(s appidentity.ClientSession) ClientSession {
	return ClientSession{
		AccessToken: s.AccessToken, AccessExpiresAt: s.AccessExpiresAt.UTC(), Account: NewClientProfile(s.Account),
	}
}
