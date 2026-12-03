package asaasfake

import (
	"encoding/json"
	"errors"
	"net/http"
)

func (s *Server) refundPayment(w http.ResponseWriter, r *http.Request, acc *account) {
	var in struct {
		Value        json.Number `json:"value"`
		SplitRefunds []struct {
			ID    string      `json:"id"`
			Value json.Number `json:"value"`
		} `json:"splitRefunds"`
	}
	if !decode(w, r, &in) {
		return
	}
	cents, ok := centsOf(in.Value)
	named := map[string]int64{}
	for _, sr := range in.SplitRefunds {
		v, ok2 := centsOf(sr.Value)
		ok = ok && ok2
		named[sr.ID] = v
	}
	if !ok {
		fail(w, http.StatusBadRequest, "invalid_value", "Valor de estorno inválido.")
		return
	}
	s.mu.Lock()
	p := s.owned(acc, r.PathValue("id"))
	if p == nil {
		s.mu.Unlock()
		notFound(w)
		return
	}
	err := s.refund(p, cents, named, s.base(r))
	var out map[string]any
	if err == nil {
		out = s.paymentJSON(p, s.base(r))
	}
	s.mu.Unlock()
	if err != nil {
		failWith(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func failWith(w http.ResponseWriter, err error) {
	var f *failure
	if errors.As(err, &f) {
		fail(w, http.StatusBadRequest, f.code, f.desc)
		return
	}
	fail(w, http.StatusBadRequest, "invalid_action", err.Error())
}

// refundInstallment refunds every payment of a card installment in full. A
// partial installment refund is not modelled: the notes do not say how
// Asaas spreads it.
func (s *Server) refundInstallment(w http.ResponseWriter, r *http.Request, acc *account) {
	var in struct {
		Value json.Number `json:"value"`
	}
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	s.mu.Lock()
	var ps []*payment
	for _, pid := range s.installments[id] {
		if p := s.owned(acc, pid); p != nil {
			ps = append(ps, p)
		}
	}
	if len(ps) == 0 {
		s.mu.Unlock()
		notFound(w)
		return
	}
	if in.Value != "" {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, "invalid_action", "O estorno parcial de parcelamento não é suportado por este fake.")
		return
	}
	var err error
	for _, p := range ps {
		if err = s.refund(p, 0, nil, s.base(r)); err != nil {
			break
		}
	}
	s.mu.Unlock()
	if err != nil {
		failWith(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "installment", "id": id, "installmentCount": len(ps), "billingType": "CREDIT_CARD", "refunds": []any{}})
}
