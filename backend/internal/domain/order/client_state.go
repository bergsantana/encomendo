package order

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/catalog"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// ClientState is the one word a client sees for an item (ADR 0033): never
// its status, its date or its check, which give away the supplier's date
// and "Pode atrasar". The values are part of the API contract, and the
// client_order_items view computes the same table in SQL; an integration
// test keeps the two equal.
type ClientState string

// The client states.
const (
	ClientWaiting      ClientState = "waiting"       // "A caminho": bought, not arrived
	ClientReserved     ClientState = "reserved"      // "Separado para você": held from stock
	ClientInProduction ClientState = "in_production" // "Em produção": in-house, not ready
	ClientReady        ClientState = "ready"         // "Pronto"
)

// ClientStateOf maps an item's status and its order's phase to the client's
// word. Before the order is released (draft or awaiting_deposit) and once
// it is cancelled it returns "": the page shows no word for an item then.
// The sourcing mode tells a bought stock item ("A caminho") from one held
// on the shelf, and a queued in-house item ("Em produção") from a bought
// one still to buy.
func ClientStateOf(s ItemStatus, mode catalog.SourcingMode, phase workflow.Phase) ClientState {
	switch phase {
	case workflow.PhaseDraft, workflow.PhaseAwaitingDeposit, workflow.PhaseCancelled:
		return ""
	}
	switch s {
	case ItemReceived, ItemReady, ItemInstalled:
		return ClientReady
	case ItemReserved:
		return ClientReserved
	case ItemPlanned, ItemInProduction:
		return ClientInProduction
	}
	if mode == catalog.ModeInHouse {
		return ClientInProduction
	}
	return ClientWaiting
}
