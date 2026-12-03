package melhorenvio

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	appshipping "github.com/bergsantana/encomendo/backend/internal/app/shipping"
)

// Checkout pays the cart items from the account's balance (POST
// /api/v2/me/shipment/checkout). A balance that falls short is
// ErrInsufficientBalance and nothing is paid. The write is sent once.
func (cl *Client) Checkout(ctx context.Context, access appshipping.Secret, ids []string) error {
	return cl.do(ctx, call{
		method: http.MethodPost, path: "/api/v2/me/shipment/checkout", token: access, body: idsRequest{Orders: ids}, op: opCheckout,
	})
}

// Generate makes the paid labels printable (POST /api/v2/me/shipment/generate).
func (cl *Client) Generate(ctx context.Context, access appshipping.Secret, ids []string) error {
	var out map[string]json.RawMessage
	err := cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/shipment/generate", token: access, body: idsRequest{Orders: ids}, out: &out})
	if err != nil {
		return err
	}
	return perOrderRefusal("POST /api/v2/me/shipment/generate", out, func(o perOrder) bool { return o.Status != nil && !*o.Status })
}

// Print returns the address of the labels' PDF (POST
// /api/v2/me/shipment/print with mode public).
func (cl *Client) Print(ctx context.Context, access appshipping.Secret, ids []string) (string, error) {
	var out printResponse
	err := cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/shipment/print", token: access, body: printRequest{Mode: "public", Orders: ids}, out: &out})
	if err != nil {
		return "", err
	}
	if !strings.HasPrefix(out.URL, "https://") && !strings.HasPrefix(out.URL, "http://") {
		return "", fmt.Errorf("melhorenvio POST /api/v2/me/shipment/print: %w: the answer has no address", appshipping.ErrProviderUnavailable)
	}
	return out.URL, nil
}

// Track reads many labels at once (POST /api/v2/me/shipment/tracking). A
// label Melhor Envio does not know is absent from the map.
func (cl *Client) Track(ctx context.Context, access appshipping.Secret, ids []string) (map[string]appshipping.ProviderOrder, error) {
	var out map[string]orderResponse
	err := cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/shipment/tracking", token: access, body: idsRequest{Orders: ids}, out: &out, read: true})
	if err != nil {
		return nil, err
	}
	res := make(map[string]appshipping.ProviderOrder, len(ids))
	for _, id := range ids {
		if o, ok := out[id]; ok {
			res[id] = providerOrderOf(o)
		}
	}
	return res, nil
}

// Cancel cancels a paid or generated label (POST /api/v2/me/shipment/cancel);
// Melhor Envio returns the money to the balance. A label already posted is
// refused. The write is sent once.
func (cl *Client) Cancel(ctx context.Context, access appshipping.Secret, providerOrderID, reason string) error {
	var req cancelRequest
	req.Order.ID, req.Order.ReasonID, req.Order.Description = providerOrderID, cancelReasonID, reason
	var out map[string]json.RawMessage
	err := cl.do(ctx, call{method: http.MethodPost, path: "/api/v2/me/shipment/cancel", token: access, body: req, out: &out})
	if err != nil {
		return err
	}
	return perOrderRefusal("POST /api/v2/me/shipment/cancel", out, func(o perOrder) bool { return o.Canceled != nil && !*o.Canceled })
}

// perOrderRefusal turns a 200 whose per-order entry says "no" into a refusal.
// Entries that are not objects of the known shape are ignored: Melhor Envio
// has put other keys beside the orders.
func perOrderRefusal(where string, out map[string]json.RawMessage, failed func(perOrder) bool) error {
	for _, raw := range out {
		var o perOrder
		if json.Unmarshal(raw, &o) != nil || !failed(o) {
			continue
		}
		reason := "o Melhor Envio não aceitou o pedido"
		if o.Message != nil && *o.Message != "" {
			reason = *o.Message
		}
		return fmt.Errorf("melhorenvio %s: %w", where, appshipping.NewRefusedError([]string{reason}, nil))
	}
	return nil
}
