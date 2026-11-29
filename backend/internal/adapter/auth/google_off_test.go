package auth_test

import (
	"context"
	"errors"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/adapter/auth"
	"github.com/bergsantana/encomendo/backend/internal/domain/identity"
	"github.com/bergsantana/encomendo/backend/internal/platform/config"
)

// A stack with Google sign-in off signs no one in, whatever the token.
func TestGoogleOff_RefusesEveryToken(t *testing.T) {
	t.Parallel()

	_, err := auth.GoogleOff{}.Verify(context.Background(), "any.id.token", "nonce")
	if !errors.Is(err, identity.ErrGoogleTokenInvalid) {
		t.Errorf("Verify = %v, want ErrGoogleTokenInvalid", err)
	}
}

// The configuration refuses any key set but Google's in production, by its
// own copy of the address: the two must be the same.
func TestGoogleCertsURL_IsTheOneTheConfigurationRequires(t *testing.T) {
	t.Parallel()

	if auth.GoogleCertsURL != config.GoogleCertsURL {
		t.Errorf("auth.GoogleCertsURL = %q, config.GoogleCertsURL = %q", auth.GoogleCertsURL, config.GoogleCertsURL)
	}
}
