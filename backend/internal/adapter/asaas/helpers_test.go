package asaas_test

import (
	"io"
	"log/slog"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// errNotFoundShared is what a 404 must also match, for the API's 404.
var errNotFoundShared = shared.ErrNotFound

func newTextLogger(w io.Writer) *slog.Logger {
	return slog.New(slog.NewTextHandler(w, &slog.HandlerOptions{Level: slog.LevelDebug}))
}
