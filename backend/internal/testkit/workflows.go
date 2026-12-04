package testkit

import (
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
	"github.com/bergsantana/encomendo/backend/internal/domain/workflow"
)

// The seeded preset keys, as migration 0003_workflows names them.
const (
	PresetEncomendaMontagem = "encomenda_montagem"
	PresetOrcamentoPrimeiro = "orcamento_primeiro"
	PresetProducaoPropria   = "producao_propria"
	PresetProntaEntrega     = "pronta_entrega"
)

// PresetSpec is one launch preset exactly as the migrations seed it:
// version 1 by 0003_workflows, version 2, with "Enviado" before the last
// status, by 0033_shipped_phase (ADR 0041). domain/workflow keeps its own
// copy in presets_test.go (it cannot import this package without a cycle);
// the Postgres integration test checks this one against the database, so a
// drifting seed fails there.
type PresetSpec struct {
	ID       string
	Version  int
	Key      string
	Name     string
	Statuses []workflow.Status
}

// ShippedStatus is the status 0033 puts right before each preset's
// handed-over status: "Enviado", phase shipped.
func ShippedStatus() workflow.Status {
	return st("shipped", "Enviado", "Enviado", workflow.PhaseShipped)
}

func st(key, label, clientLabel string, phase workflow.Phase) workflow.Status {
	return workflow.Status{Key: workflow.StatusKey(key), Label: label, ClientLabel: clientLabel, Phase: phase}
}

// PresetSpecs returns the four launch presets at their latest version, 2,
// in the seed's order: the version new orders take.
func PresetSpecs() []PresetSpec {
	out := LegacyPresetSpecs()
	for i := range out {
		last := len(out[i].Statuses) - 1
		out[i].Version = 2
		out[i].Statuses = append(out[i].Statuses[:last:last], ShippedStatus(), out[i].Statuses[last])
	}
	return out
}

// LegacyPresetSpecs returns the four launch presets at version 1, as
// 0003_workflows seeds them: orders made before ADR 0041 keep them, with
// no shipped status.
func LegacyPresetSpecs() []PresetSpec {
	return []PresetSpec{
		{
			ID: "01a20ada-2c00-7000-8000-000000000001", Version: 1, Key: PresetEncomendaMontagem, Name: "Encomenda com montagem",
			Statuses: []workflow.Status{
				st("draft", "Rascunho", "Pedido recebido", workflow.PhaseDraft),
				st("awaiting_deposit", "Aguardando sinal", "Aguardando o sinal", workflow.PhaseAwaitingDeposit),
				st("purchasing", "Compras", "Pedido confirmado", workflow.PhaseSourcing),
				st("items_arriving", "Itens chegando", "Itens a caminho", workflow.PhaseSourcing),
				st("assembling", "Em montagem", "Em montagem", workflow.PhaseAssembling),
				st("ready", "Pronto", "Pronto", workflow.PhaseReady),
				st("delivered", "Entregue", "Entregue", workflow.PhaseHandedOver),
			},
		},
		{
			ID: "01a20ada-2c00-7000-8000-000000000002", Version: 1, Key: PresetOrcamentoPrimeiro, Name: "Orçamento primeiro",
			Statuses: []workflow.Status{
				st("quote", "Orçamento", "Orçamento", workflow.PhaseDraft),
				st("awaiting_deposit", "Aguardando sinal", "Aguardando o sinal", workflow.PhaseAwaitingDeposit),
				st("approved", "Aprovado", "Pedido aprovado", workflow.PhaseConfirmed),
				st("preparing", "Em preparação", "Em preparação", workflow.PhaseSourcing),
				st("ready", "Pronto", "Pronto", workflow.PhaseReady),
				st("delivered", "Entregue", "Entregue", workflow.PhaseHandedOver),
			},
		},
		{
			ID: "01a20ada-2c00-7000-8000-000000000003", Version: 1, Key: PresetProducaoPropria, Name: "Produção própria",
			Statuses: []workflow.Status{
				st("draft", "Rascunho", "Pedido recebido", workflow.PhaseDraft),
				st("awaiting_deposit", "Aguardando sinal", "Aguardando o sinal", workflow.PhaseAwaitingDeposit),
				st("queued", "Na fila", "Na fila de produção", workflow.PhaseSourcing),
				st("in_production", "Em produção", "Em produção", workflow.PhaseSourcing),
				st("finishing", "Acabamento", "Acabamento", workflow.PhaseAssembling),
				st("ready", "Pronto", "Pronto", workflow.PhaseReady),
				st("delivered", "Entregue", "Entregue", workflow.PhaseHandedOver),
			},
		},
		{
			ID: "01a20ada-2c00-7000-8000-000000000004", Version: 1, Key: PresetProntaEntrega, Name: "Pronta entrega",
			Statuses: []workflow.Status{
				st("draft", "Rascunho", "Pedido recebido", workflow.PhaseDraft),
				st("awaiting_deposit", "Aguardando sinal", "Aguardando o sinal", workflow.PhaseAwaitingDeposit),
				st("picking", "Separando", "Separando seu pedido", workflow.PhaseSourcing),
				st("ready_for_pickup", "Pronto para retirada", "Pronto para retirada", workflow.PhaseReady),
				st("picked_up", "Retirado", "Retirado", workflow.PhaseHandedOver),
			},
		},
	}
}

// Presets returns the four launch presets at their latest version as
// workflows, in the seed's order, failing t if one does not build.
func Presets(t testing.TB) []workflow.Workflow {
	t.Helper()
	return build(t, PresetSpecs())
}

// LegacyPresets returns the four launch presets at version 1, the
// workflows of orders made before ADR 0041.
func LegacyPresets(t testing.TB) []workflow.Workflow {
	t.Helper()
	return build(t, LegacyPresetSpecs())
}

// AllPresets returns every seeded version: the latest, then version 1.
func AllPresets(t testing.TB) []workflow.Workflow {
	t.Helper()
	return append(Presets(t), LegacyPresets(t)...)
}

func build(t testing.TB, specs []PresetSpec) []workflow.Workflow {
	t.Helper()
	out := make([]workflow.Workflow, 0, len(specs))
	for _, s := range specs {
		id, err := shared.ParseWorkflowID(s.ID)
		if err != nil {
			t.Fatalf("preset %s: %v", s.Key, err)
		}
		w, err := workflow.New(id, s.Version, s.Key, s.Name, s.Statuses)
		if err != nil {
			t.Fatalf("preset %s: %v", s.Key, err)
		}
		out = append(out, w)
	}
	return out
}

// Preset returns the launch preset with key at its latest version, failing
// t when there is none.
func Preset(t testing.TB, key string) workflow.Workflow {
	t.Helper()
	return presetIn(t, Presets(t), key)
}

// LegacyPreset returns the launch preset with key at version 1, without
// "Enviado", failing t when there is none.
func LegacyPreset(t testing.TB, key string) workflow.Workflow {
	t.Helper()
	return presetIn(t, LegacyPresets(t), key)
}

func presetIn(t testing.TB, list []workflow.Workflow, key string) workflow.Workflow {
	t.Helper()
	for _, w := range list {
		if w.Key() == key {
			return w
		}
	}
	t.Fatalf("no preset %q", key)
	return workflow.Workflow{}
}
