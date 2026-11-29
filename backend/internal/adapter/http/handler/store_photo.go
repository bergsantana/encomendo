package handler

import (
	"net/http"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/http/respond"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// Photo timing (ADR 0033): the redirect is cached for ten minutes, behind a
// signature good for an hour, so a photo that stops qualifying can stay
// reachable for about seventy minutes.
const (
	photoSignedFor = time.Hour
	photoCacheFor  = "public, max-age=600"
)

// Photo is GET /api/v1/store/photos/{photoId}: 302 to a signed read of the
// store's logo or cover, or of a photo of a published item or kit while the
// page is published. Anything else, another store's photo and a receipt
// included, is 404, whatever it is. The client area and other store hosts
// load logos from here, so the answer is readable across same-site hosts.
func (s *Store) Photo(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "photoId")
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	key, err := s.uc.Photo(r.Context(), shared.PhotoID(id))
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	url, _, err := s.photos.SignGet(r.Context(), key, photoSignedFor)
	if err != nil {
		respond.StoreError(w, r, s.log, err)
		return
	}
	h := w.Header()
	h.Set("Location", url)
	h.Set("Cache-Control", photoCacheFor)
	h.Set("Cross-Origin-Resource-Policy", "same-site")
	w.WriteHeader(http.StatusFound)
}
