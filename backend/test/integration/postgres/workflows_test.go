//go:build integration

package postgres_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/test/integration/pgtest"
)

// phaseOrder is the order of workflow.Phase (ADR 0004). This test reads the
// seed with plain SQL, so it still checks the rows when the repository
// cannot load them; workflow_repo_test.go loads every preset through
// workflow.New (ADR 0006).
var phaseOrder = []string{"draft", "awaiting_deposit", "confirmed", "sourcing", "assembling", "ready", "shipped", "handed_over"}

type seededStatus struct{ key, label, clientLabel, phase string }

// TestWorkflowSeed_FollowsThePhaseRules checks the launch presets of
// docs/architecture.md 4.2, at each seeded version (1 by 0003, 2 with
// "Enviado" by 0033): each one has draft, awaiting_deposit, ready and
// handed_over, its phases never go backwards, every status has both labels,
// and exactly one preset version is the default for new stores, the latest
// of encomenda_montagem.
func TestWorkflowSeed_FollowsThePhaseRules(t *testing.T) {
	t.Parallel()
	db := env.Open(t, pgtest.App)
	ctx := t.Context()

	rows, err := db.QueryContext(ctx, `SELECT w.key || ' v' || w.version, s.key, s.label, s.client_label, s.phase
		FROM status_workflows w JOIN workflow_statuses s ON s.workflow_id = w.id AND s.workflow_version = w.version
		ORDER BY w.key, w.version, s.position`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	presets := map[string][]seededStatus{}
	for rows.Next() {
		var preset string
		var s seededStatus
		if err := rows.Scan(&preset, &s.key, &s.label, &s.clientLabel, &s.phase); err != nil {
			t.Fatal(err)
		}
		presets[preset] = append(presets[preset], s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	wantPresets := []string{"encomenda_montagem v1", "encomenda_montagem v2", "orcamento_primeiro v1", "orcamento_primeiro v2",
		"producao_propria v1", "producao_propria v2", "pronta_entrega v1", "pronta_entrega v2"}
	var got []string
	for k := range presets {
		got = append(got, k)
	}
	slices.Sort(got)
	if !slices.Equal(got, wantPresets) {
		t.Fatalf("presets = %v, want %v", got, wantPresets)
	}
	for preset, statuses := range presets {
		checkPreset(t, preset, statuses)
	}

	var defaults []string
	defaultRows, err := db.QueryContext(ctx, `SELECT key || ' v' || version FROM status_workflows WHERE is_default`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = defaultRows.Close() }()
	for defaultRows.Next() {
		var k string
		if err := defaultRows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		defaults = append(defaults, k)
	}
	if !slices.Equal(defaults, []string{"encomenda_montagem v2"}) {
		t.Errorf("default presets = %v, want only encomenda_montagem's latest version (ADR 0006)", defaults)
	}
}

func checkPreset(t *testing.T, preset string, statuses []seededStatus) {
	t.Helper()
	last := -1
	phases := map[string]bool{}
	for _, s := range statuses {
		i := slices.Index(phaseOrder, s.phase)
		if i < last {
			t.Errorf("%s: %s (%s) comes after a later phase", preset, s.key, s.phase)
		}
		last = i
		phases[s.phase] = true
		if s.label == "" || s.clientLabel == "" {
			t.Errorf("%s: %s needs a label and a client label", preset, s.key)
		}
		// Clients never see suppliers, purchases or "Pode atrasar"
		// (docs/product/design-document.md, System rules).
		for _, internal := range []string{"fornecedor", "compra", "atras"} {
			if strings.Contains(strings.ToLower(s.clientLabel), internal) {
				t.Errorf("%s: client label %q of %s names internal work (%q)", preset, s.clientLabel, s.key, internal)
			}
		}
	}
	for _, required := range []string{"draft", "awaiting_deposit", "ready", "handed_over"} {
		if !phases[required] {
			t.Errorf("%s has no %s status (ADR 0004)", preset, required)
		}
	}
}
