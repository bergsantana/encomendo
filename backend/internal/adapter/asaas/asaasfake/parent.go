package asaasfake

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
)

// This file is what Encomendo's own (parent) account has beyond a
// subaccount's API: subscriptions with their payments, and the webhooks it
// registers through /webhooks (ADR 0049 section 10). Where Asaas's
// behaviour is unverified, the choice made here is the one named in
// adapter/asaas/billing_assumptions.go.

// subscription is a recurring charge: it generates a payment for each
// cycle, on dev action only in this fake (GenerateNext).
type subscription struct {
	id, accountID, customerID               string
	billingType, cycle, description, extRef string
	value                                   int64
	nextDue                                 time.Time
	deleted                                 bool
	created                                 time.Time
}

var subscriptionCycles = []string{"WEEKLY", "BIWEEKLY", "MONTHLY", "BIMONTHLY", "QUARTERLY", "SEMIANNUALLY", "YEARLY"}

func (s *Server) parentRoutes(m *http.ServeMux) {
	m.HandleFunc("POST /v3/subscriptions", s.withAny(s.createSubscription))
	m.HandleFunc("GET /v3/subscriptions", s.withAny(s.listSubscriptions))
	m.HandleFunc("GET /v3/subscriptions/{id}", s.withAny(s.getSubscription))
	m.HandleFunc("PUT /v3/subscriptions/{id}", s.withAny(s.updateSubscription))
	m.HandleFunc("DELETE /v3/subscriptions/{id}", s.withAny(s.deleteSubscription))
	m.HandleFunc("GET /v3/subscriptions/{id}/payments", s.withAny(s.listSubscriptionPayments))
	m.HandleFunc("GET /v3/webhooks", s.withAny(s.listWebhooks))
	m.HandleFunc("POST /v3/webhooks", s.withAny(s.createWebhook))
}

// ownedSub returns the subscription of acc, or nil; mu is held.
func (s *Server) ownedSub(acc *account, id string) *subscription {
	if sub := s.subs[id]; sub != nil && sub.accountID == acc.id {
		return sub
	}
	return nil
}

func (s *Server) subscriptionJSON(sub *subscription) map[string]any {
	status := "ACTIVE"
	if sub.deleted {
		status = "INACTIVE"
	}
	return map[string]any{
		"object": "subscription", "id": sub.id, "dateCreated": dateOnly(sub.created), "customer": sub.customerID,
		"paymentLink": nil, "value": decimal(sub.value), "nextDueDate": dateOnly(sub.nextDue), "cycle": sub.cycle,
		"description": ptr(sub.description), "billingType": sub.billingType, "status": status, "deleted": sub.deleted,
		"externalReference": ptr(sub.extRef), "endDate": nil, "maxPayments": nil,
	}
}

type subscriptionIn struct {
	Customer              string      `json:"customer"`
	BillingType           string      `json:"billingType"`
	Value                 json.Number `json:"value"`
	NextDueDate           string      `json:"nextDueDate"`
	Cycle                 string      `json:"cycle"`
	Description           string      `json:"description"`
	ExternalReference     string      `json:"externalReference"`
	UpdatePendingPayments bool        `json:"updatePendingPayments"`
}

// check validates the fields in carries; a field left out is not checked.
func (in subscriptionIn) check(s *Server) (value int64, due time.Time, code, desc string) {
	if in.BillingType != "" && !contains([]string{"UNDEFINED", "BOLETO", "CREDIT_CARD", "PIX"}, in.BillingType) {
		return 0, time.Time{}, "invalid_billingType", "O tipo de cobrança informado não é suportado."
	}
	if in.Cycle != "" && !contains(subscriptionCycles, in.Cycle) {
		return 0, time.Time{}, "invalid_cycle", "O ciclo informado é inválido."
	}
	if in.Value != "" {
		v, ok := centsOf(in.Value)
		if !ok || v < s.opts.MinPaymentCents {
			return 0, time.Time{}, "invalid_value", fmt.Sprintf("O valor mínimo da assinatura é R$ %d,%02d.", s.opts.MinPaymentCents/100, s.opts.MinPaymentCents%100)
		}
		value = v
	}
	if in.NextDueDate != "" {
		d, err := time.ParseInLocation("2006-01-02", in.NextDueDate, zone)
		if err != nil || d.Before(s.today()) {
			return 0, time.Time{}, "invalid_nextDueDate", "A data de vencimento não pode ser inferior à hoje"
		}
		due = d
	}
	return value, due, "", ""
}

func (s *Server) createSubscription(w http.ResponseWriter, r *http.Request, acc *account) {
	var in subscriptionIn
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	sub, code, desc := s.newSubscription(acc, in)
	if code != "" {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, code, desc)
		return
	}
	s.subs[sub.id] = sub
	s.subOrder = append(s.subOrder, sub.id)
	out := s.subscriptionJSON(sub)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// newSubscription validates a creation as Asaas does; mu is held.
func (s *Server) newSubscription(acc *account, in subscriptionIn) (*subscription, string, string) {
	if _, ok := acc.customers[in.Customer]; !ok {
		return nil, "invalid_customer", "Customer inválido ou não encontrado."
	}
	if in.BillingType == "" || in.Cycle == "" || in.Value == "" || in.NextDueDate == "" {
		return nil, "invalid_object", "Informe billingType, cycle, value e nextDueDate."
	}
	value, due, code, desc := in.check(s)
	if code != "" {
		return nil, code, desc
	}
	return &subscription{
		id: s.newID("sub_"), accountID: acc.id, customerID: in.Customer, billingType: in.BillingType, cycle: in.Cycle,
		description: in.Description, extRef: in.ExternalReference, value: value, nextDue: due, created: s.opts.Now(),
	}, "", ""
}

func (s *Server) getSubscription(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	sub := s.ownedSub(acc, r.PathValue("id"))
	var out map[string]any
	if sub != nil {
		out = s.subscriptionJSON(sub)
	}
	s.mu.Unlock()
	if out == nil {
		notFound(w)
		return
	}
	// A deleted subscription is still readable, flagged deleted, and
	// INACTIVE (check B3).
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) listSubscriptions(w http.ResponseWriter, r *http.Request, acc *account) {
	q := r.URL.Query()
	s.mu.Lock()
	var rows []map[string]any
	for _, id := range s.subOrder {
		sub := s.subs[id]
		if sub.accountID != acc.id || sub.deleted ||
			(q.Get("externalReference") != "" && sub.extRef != q.Get("externalReference")) ||
			(q.Get("customer") != "" && sub.customerID != q.Get("customer")) {
			continue
		}
		rows = append(rows, s.subscriptionJSON(sub))
	}
	s.mu.Unlock()
	writeList(w, q, rows)
}

func (s *Server) updateSubscription(w http.ResponseWriter, r *http.Request, acc *account) {
	var in subscriptionIn
	if !decode(w, r, &in) {
		return
	}
	s.mu.Lock()
	sub := s.ownedSub(acc, r.PathValue("id"))
	if sub == nil || sub.deleted {
		s.mu.Unlock()
		notFound(w)
		return
	}
	value, due, code, desc := in.check(s)
	if code != "" {
		s.mu.Unlock()
		fail(w, http.StatusBadRequest, code, desc)
		return
	}
	s.applyUpdate(sub, in, value, due)
	out := s.subscriptionJSON(sub)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// applyUpdate changes what in names. With updatePendingPayments the value
// and description reach the payments already generated and pending, not
// their due dates (check B10); mu is held.
func (s *Server) applyUpdate(sub *subscription, in subscriptionIn, value int64, due time.Time) {
	if in.BillingType != "" {
		sub.billingType = in.BillingType
	}
	if in.Cycle != "" {
		sub.cycle = in.Cycle
	}
	if in.Value != "" {
		sub.value = value
	}
	if in.NextDueDate != "" {
		sub.nextDue = due
	}
	if in.Description != "" {
		sub.description = in.Description
	}
	if in.ExternalReference != "" {
		sub.extRef = in.ExternalReference
	}
	if !in.UpdatePendingPayments {
		return
	}
	for _, id := range s.order {
		if p := s.payments[id]; p.subscriptionID == sub.id && p.status == "PENDING" && !p.deleted {
			p.value, p.description = sub.value, sub.description
		}
	}
}

func (s *Server) deleteSubscription(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	sub := s.ownedSub(acc, r.PathValue("id"))
	if sub == nil || sub.deleted {
		s.mu.Unlock()
		notFound(w)
		return
	}
	sub.deleted = true
	if !s.opts.KeepPaymentsOnSubscriptionDelete {
		for _, id := range s.order {
			if p := s.payments[id]; p.subscriptionID == sub.id {
				_, _ = s.remove(acc, p, s.base(r)) // a paid payment stays; remove says no
			}
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": sub.id})
}

func (s *Server) listSubscriptionPayments(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	sub := s.ownedSub(acc, r.PathValue("id"))
	var rows []map[string]any
	if sub != nil {
		for _, id := range s.order {
			if p := s.payments[id]; p.subscriptionID == sub.id {
				rows = append(rows, s.paymentJSON(p, s.base(r)))
			}
		}
	}
	s.mu.Unlock()
	if sub == nil {
		notFound(w)
		return
	}
	writeList(w, r.URL.Query(), rows)
}

// generate makes the payment a subscription is due to make: due on its
// next due date, which then moves one cycle on; mu is held.
func (s *Server) generate(sub *subscription, base string) *payment {
	p := &payment{
		id: s.newID("pay_1_"), accountID: sub.accountID, customerID: sub.customerID, billingType: sub.billingType,
		value: sub.value, dueDate: sub.nextDue, status: "PENDING", installmentNumber: 1, installmentCount: 1,
		subscriptionID: sub.id, description: sub.description, created: s.opts.Now(),
	}
	s.payments[p.id] = p
	s.order = append(s.order, p.id)
	sub.nextDue = addCycle(sub.nextDue, sub.cycle)
	s.enqueue(s.owner(p), "PAYMENT_CREATED", map[string]any{"payment": s.paymentJSON(p, base)})
	return p
}

// addCycle moves a date one cycle on; a month with no such day ends on its
// last day (31 January plus a month is 28 February).
func addCycle(t time.Time, cycle string) time.Time {
	months := map[string]int{"MONTHLY": 1, "BIMONTHLY": 2, "QUARTERLY": 3, "SEMIANNUALLY": 6, "YEARLY": 12}[cycle]
	switch cycle {
	case "WEEKLY":
		return t.AddDate(0, 0, 7)
	case "BIWEEKLY":
		return t.AddDate(0, 0, 14)
	}
	first := time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, t.Location()).AddDate(0, months, 0)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(t.Day(), last), 0, 0, 0, 0, t.Location())
}

// GenerateNext makes a subscription generate its next payment, as Asaas
// does ahead of each cycle (PAYMENT_CREATED), and returns the payment's id.
func (s *Server) GenerateNext(subscriptionID string) (string, error) {
	s.mu.Lock()
	sub := s.subs[subscriptionID]
	if sub == nil || sub.deleted {
		s.mu.Unlock()
		return "", ErrNotFound
	}
	id := s.generate(sub, s.publicBase()).id
	s.mu.Unlock()
	s.flush()
	return id, nil
}

// SubscriptionInfo is a subscription as the dev pages and tests see it.
type SubscriptionInfo struct {
	ID, CustomerID, Cycle, BillingType, Description, ExternalReference string
	ValueCents                                                         int64
	NextDueDate                                                        time.Time
	Deleted                                                            bool
}

// Subscriptions lists the subscriptions, oldest first.
func (s *Server) Subscriptions() []SubscriptionInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]SubscriptionInfo, 0, len(s.subOrder))
	for _, id := range s.subOrder {
		sub := s.subs[id]
		out = append(out, SubscriptionInfo{
			ID: sub.id, CustomerID: sub.customerID, Cycle: sub.cycle, BillingType: sub.billingType, Description: sub.description,
			ExternalReference: sub.extRef, ValueCents: sub.value, NextDueDate: sub.nextDue, Deleted: sub.deleted,
		})
	}
	return out
}

// Webhooks.

func (s *Server) webhookJSON(h hookEntry) map[string]any {
	return map[string]any{
		"id": h.id, "name": h.name, "url": h.url, "email": ptr(h.email), "enabled": h.enabled, "interrupted": false,
		"apiVersion": 3, "hasAuthToken": h.token != "", "sendType": "SEQUENTIALLY", "events": h.events,
	}
}

func (s *Server) listWebhooks(w http.ResponseWriter, r *http.Request, acc *account) {
	if acc != s.parent {
		fail(w, http.StatusForbidden, "invalid_action", "Somente a conta principal registra webhooks por esta API.")
		return
	}
	s.mu.Lock()
	rows := make([]map[string]any, 0, len(acc.hooks))
	for _, h := range acc.hooks {
		rows = append(rows, s.webhookJSON(h))
	}
	s.mu.Unlock()
	writeList(w, r.URL.Query(), rows)
}

func (s *Server) createWebhook(w http.ResponseWriter, r *http.Request, acc *account) {
	if acc != s.parent {
		fail(w, http.StatusForbidden, "invalid_action", "Somente a conta principal registra webhooks por esta API.")
		return
	}
	var in struct {
		Name      string   `json:"name"`
		URL       string   `json:"url"`
		Email     string   `json:"email"`
		Enabled   bool     `json:"enabled"`
		AuthToken string   `json:"authToken"`
		Events    []string `json:"events"`
	}
	if !decode(w, r, &in) {
		return
	}
	if !strings.HasPrefix(in.URL, "http://") && !strings.HasPrefix(in.URL, "https://") {
		fail(w, http.StatusBadRequest, "invalid_url", "A URL do webhook é inválida.")
		return
	}
	if in.AuthToken != "" && (len(in.AuthToken) < 32 || len(in.AuthToken) > 255) {
		fail(w, http.StatusBadRequest, "invalid_authToken", "O authToken deve ter entre 32 e 255 caracteres.")
		return
	}
	s.mu.Lock()
	h := hookEntry{id: s.uuid(), name: in.Name, email: in.Email, webhook: webhook{url: in.URL, token: in.AuthToken, events: in.Events, enabled: in.Enabled}}
	acc.hooks = append(acc.hooks, h)
	out := s.webhookJSON(h)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

// WebhookInfo is a webhook of the parent account as tests see it.
type WebhookInfo struct {
	URL, Token, Email string
	Events            []string
	Enabled           bool
}

// ParentWebhooks lists the webhooks Encomendo's own account registered.
func (s *Server) ParentWebhooks() []WebhookInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]WebhookInfo, 0, len(s.parent.hooks))
	for _, h := range s.parent.hooks {
		out = append(out, WebhookInfo{URL: h.url, Token: h.token, Email: h.email, Events: append([]string(nil), h.events...), Enabled: h.enabled})
	}
	return out
}

// ParentCustomer is a customer of the parent account as tests see it.
type ParentCustomer struct {
	ID, Name, Email, ExternalReference string
	NotificationDisabled               bool
}

// ParentCustomers lists the parent's customers by id.
func (s *Server) ParentCustomers() []ParentCustomer {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ParentCustomer, 0, len(s.parent.customers))
	for id, c := range s.parent.customers {
		out = append(out, ParentCustomer{ID: id, Name: c.name, Email: c.email, ExternalReference: c.externalReference, NotificationDisabled: c.notificationDisabled})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
