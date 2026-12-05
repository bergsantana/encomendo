package postgres

import (
	"context"
	"fmt"

	apporder "github.com/bergsantana/encomendo/backend/internal/app/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// InHouseQueue implements apporder.Repository: the planned in-house items
// with no start day, of the store's open orders whose purchases may start
// (released, or past their draft when beforeDeposit is on), first released
// first made. An order that was not released counts from its creation day
// in the store's time zone. A store page order waits for its release
// whatever beforeDeposit says (order.Order.Purchasable; ADR 0033), so one
// awaiting its payment at checkout is never queued (ADR 0046). The progress is staff and worker data, so a
// scope with neither sees every planned item as not started.
func (*Orders) InHouseQueue(ctx context.Context, tenant shared.TenantID, beforeDeposit bool) ([]apporder.QueuedItem, error) {
	db, err := conn(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		OrderID     string `gorm:"column:order_id"`
		OrderItemID string `gorm:"column:order_item_id"`
		Units       int    `gorm:"column:units"`
	}
	// A cancelled order counts as closed whatever its status holds, as in
	// narrowOrders. The phase test is the draft phase of the order's own
	// workflow version (never a status key, architecture rule 9).
	err = db.Raw(`SELECT o.id AS order_id, i.id AS order_item_id, i.quantity AS units
		FROM orders o
		JOIN order_items i ON i.tenant_id = o.tenant_id AND i.order_id = o.id
		LEFT JOIN order_item_progress p ON p.tenant_id = i.tenant_id AND p.order_item_id = i.id
		LEFT JOIN tenant_settings ts ON ts.tenant_id = o.tenant_id
		WHERE o.tenant_id = @tenant
		  AND o.cancelled_at IS NULL AND o.handed_over_at IS NULL
		  AND i.sourcing_mode = 'in_house' AND i.status = 'planned' AND p.started_on IS NULL
		  AND (o.release_date IS NOT NULL OR (@before_deposit AND o.origin <> 'store' AND EXISTS (
		        SELECT 1 FROM workflow_statuses ws
		        WHERE ws.workflow_id = o.workflow_id AND ws.workflow_version = o.workflow_version
		          AND ws.key = o.status_key AND ws.phase <> 'draft')))
		ORDER BY COALESCE(o.release_date, (o.created_at AT TIME ZONE COALESCE(ts.time_zone, 'America/Sao_Paulo'))::date),
		         o.number, i.position`,
		map[string]any{"tenant": tenant.String(), "before_deposit": beforeDeposit}).Scan(&rows).Error
	if err != nil {
		return nil, wrap("read the in-house queue", err)
	}
	out := make([]apporder.QueuedItem, 0, len(rows))
	for _, r := range rows {
		oid, err := shared.ParseOrderID(r.OrderID)
		if err != nil {
			return nil, fmt.Errorf("stored order id is invalid: %s", err.Error()) // a bug, never bad input
		}
		iid, err := shared.ParseOrderItemID(r.OrderItemID)
		if err != nil {
			return nil, fmt.Errorf("stored order item id is invalid: %s", err.Error()) // a bug, never bad input
		}
		out = append(out, apporder.QueuedItem{Order: oid, Item: iid, Units: r.Units})
	}
	return out, nil
}

// StartedUnits implements apporder.Repository: the units of in-house items
// whose production started in [from, to), whatever their order's state now.
// It sees nothing outside a staff or system scope, like the progress it sums.
func (*Orders) StartedUnits(ctx context.Context, tenant shared.TenantID, from, to shared.CivilDate) (int, error) {
	db, err := conn(ctx)
	if err != nil {
		return 0, err
	}
	var units int64
	err = db.Raw(`SELECT COALESCE(SUM(i.quantity), 0)
		FROM order_item_progress p
		JOIN order_items i ON i.tenant_id = p.tenant_id AND i.id = p.order_item_id
		WHERE p.tenant_id = @tenant AND p.started_on >= CAST(@first AS date) AND p.started_on < CAST(@until AS date)`,
		map[string]any{"tenant": tenant.String(), "first": from.String(), "until": to.String()}).Scan(&units).Error
	if err != nil {
		return 0, wrap("sum the started units", err)
	}
	return int(units), nil
}
