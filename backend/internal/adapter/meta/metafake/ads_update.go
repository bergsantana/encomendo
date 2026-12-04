package metafake

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

// update is POST /{version}/{id}: status or daily_budget of an object.
// Archived is final, and a fifth budget change of an ad set within an hour
// is refused with the budget limit (check 22).
func (s *Server) update(w http.ResponseWriter, r *http.Request, t *token) {
	if err := r.ParseForm(); err != nil {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Malformed request.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	b := businessOf(w, t)
	if b == nil {
		return
	}
	o := s.liveObject(w, b, r.PathValue("id"), "")
	if o == nil {
		return
	}
	if status := r.PostForm.Get("status"); status != "" {
		s.setStatus(w, o, status)
		return
	}
	cents, err := strconv.ParseInt(r.PostForm.Get("daily_budget"), 10, 64)
	if err != nil || cents <= 0 || o.Kind != "adset" {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid parameter.")
		return
	}
	s.setBudget(w, o, cents)
}

func (s *Server) setStatus(w http.ResponseWriter, o *object, status string) {
	switch {
	case status != "ACTIVE" && status != "PAUSED" && status != "ARCHIVED":
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid status.")
	case o.Status == "ARCHIVED" && status != "ARCHIVED":
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "An archived object cannot change.")
	default:
		o.Status = status
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

func (s *Server) setBudget(w http.ResponseWriter, o *object, cents int64) {
	now := s.now()
	recent := o.changes[:0:0]
	for _, at := range o.changes {
		if now.Sub(at) < time.Hour {
			recent = append(recent, at)
		}
	}
	if len(recent) >= budgetChangesPerHour {
		graphErrorSub(w, http.StatusBadRequest, 100, budgetLimitSubcode, "Ad set budget can only be changed 4 times per hour.")
		return
	}
	recent = append(recent, now)
	o.changes, o.Budget = recent, cents
	writeJSON(w, http.StatusOK, map[string]bool{"success": true})
}

// remove is DELETE /{version}/{id}.
func (s *Server) remove(w http.ResponseWriter, r *http.Request, t *token) {
	s.mu.Lock()
	defer s.mu.Unlock()
	b := businessOf(w, t)
	if b == nil {
		return
	}
	if o := s.liveObject(w, b, r.PathValue("id"), ""); o != nil {
		o.Deleted = true
		writeJSON(w, http.StatusOK, map[string]bool{"success": true})
	}
}

// leadForm is the part of a leadgen_forms body the fake checks.
type leadForm struct {
	Name          string `json:"name"`
	PrivacyPolicy struct {
		URL string `json:"url"`
	} `json:"privacy_policy"`
	Questions []struct {
		Type string `json:"type"`
	} `json:"questions"`
	CustomDisclaimer *struct {
		Checkboxes []struct {
			IsCheckedByDefault bool `json:"is_checked_by_default"`
		} `json:"checkboxes"`
	} `json:"custom_disclaimer"`
}

// leadForms is POST /{version}/{page}/leadgen_forms, with the Page's own
// token: a name, a privacy link, FULL_NAME and PHONE are required, and an
// opt-in box may never be checked by default.
func (s *Server) leadForms(w http.ResponseWriter, r *http.Request, t *token) {
	id := r.PathValue("id")
	if t.page != id {
		graphError(w, http.StatusForbidden, 210, "OAuthException", "This call requires a Page access token.")
		return
	}
	var f leadForm
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&f); err != nil || !f.valid() {
		graphError(w, http.StatusBadRequest, 100, "OAuthException", "Invalid lead form.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := r.Header.Get("X-Client-Idempotent-Key")
	if formID, ok := s.ads.byKey[id+"|"+key]; ok && key != "" {
		writeJSON(w, http.StatusOK, map[string]string{"id": formID})
		return
	}
	o := &object{ID: strconv.Itoa(611000000 + s.next()), Kind: "leadform", Account: id, business: t.business, Status: "ACTIVE",
		PrivacyURL: f.PrivacyPolicy.URL}
	s.ads.objects[o.ID] = o
	if key != "" {
		s.ads.byKey[id+"|"+key] = o.ID
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": o.ID})
}

func (f leadForm) valid() bool {
	types := map[string]bool{}
	for _, q := range f.Questions {
		types[q.Type] = true
	}
	if f.CustomDisclaimer != nil {
		for _, c := range f.CustomDisclaimer.Checkboxes {
			if c.IsCheckedByDefault {
				return false
			}
		}
	}
	return f.Name != "" && f.PrivacyPolicy.URL != "" && types["FULL_NAME"] && types["PHONE"]
}
