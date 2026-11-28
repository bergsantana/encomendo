package production

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

func inputs(names ...string) []StageInput {
	in := make([]StageInput, len(names))
	for i, n := range names {
		in[i] = StageInput{Name: n}
	}
	return in
}

func TestDefaultStages(t *testing.T) {
	t.Parallel()

	l := DefaultStages()
	stages := l.Stages()
	if len(stages) != 1 || stages[0].Name != "Em produção" || stages[0].ID != DefaultStageID() {
		t.Fatalf("DefaultStages = %+v", stages)
	}
	if l.Version() != 0 {
		t.Errorf("Version = %d, want 0", l.Version())
	}
	if DefaultStageID().IsZero() {
		t.Error("DefaultStageID is zero")
	}
	if _, err := shared.ParseStageID(DefaultStageID().String()); err != nil {
		t.Errorf("DefaultStageID does not round-trip: %v", err)
	}
}

func TestNewStageList_Limits(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		in        []StageInput
		wantField string
		wantMsg   string
	}{
		{"one stage is enough", inputs("Corte"), "", ""},
		{"ten stages are enough", inputs("1", "2", "3", "4", "5", "6", "7", "8", "9", "10"), "", ""},
		{"none", nil, "stages", "Use de 1 a 10 etapas."},
		{"eleven", inputs("1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11"), "stages", "Use de 1 a 10 etapas."},
		{"empty name", inputs("Corte", ""), "stages[1].name", "Informe o nome da etapa."},
		{"blank name", inputs("   "), "stages[0].name", "Informe o nome da etapa."},
		{"40 characters", inputs(strings.Repeat("é", 40)), "", ""},
		{"41 characters", inputs(strings.Repeat("é", 41)), "stages[0].name", "Use um nome de até 40 caracteres."},
		{"same name", inputs("Corte", "Corte"), "stages[1].name", "Já existe uma etapa com este nome."},
		{"same name, case and accents", inputs("Montagem", "MONTÁGEM "), "stages[1].name", "Já existe uma etapa com este nome."},
		{"same name, decomposed accent", inputs("Pintura", "Revisão", "Revisa\u0303o"), "stages[2].name", "Já existe uma etapa com este nome."},
		{"cedilla and tilde fold", inputs("Ação", "ACAO"), "stages[1].name", "Já existe uma etapa com este nome."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := NewStageList(DefaultStages(), tt.in, nil, &seqIDs{})
			if tt.wantField == "" {
				if err != nil {
					t.Fatalf("NewStageList: %v", err)
				}
				if len(got.Stages()) != len(tt.in) || got.Version() != 1 {
					t.Errorf("got %d stages at version %d", len(got.Stages()), got.Version())
				}
				return
			}
			if !errors.Is(err, shared.ErrInvalid) {
				t.Fatalf("err = %v, want ErrInvalid", err)
			}
			if msg := fieldsOf(t, err)[tt.wantField]; msg != tt.wantMsg {
				t.Errorf("field %s = %q, want %q", tt.wantField, msg, tt.wantMsg)
			}
		})
	}
}

func TestNewStageList_ReportsEveryField(t *testing.T) {
	t.Parallel()

	_, err := NewStageList(DefaultStages(), inputs("", "A", "a"), nil, &seqIDs{})
	fields := fieldsOf(t, err)
	if len(fields) != 2 || fields["stages[0].name"] == "" || fields["stages[2].name"] == "" {
		t.Errorf("fields = %v", fields)
	}
}

func TestNewStageList_TrimsNames(t *testing.T) {
	t.Parallel()

	got, err := NewStageList(DefaultStages(), inputs("  Corte  "), nil, &seqIDs{})
	if err != nil {
		t.Fatalf("NewStageList: %v", err)
	}
	if name := got.First().Name; name != "Corte" {
		t.Errorf("name = %q, want Corte", name)
	}
}

func TestNewStageList_NeedsIDSource(t *testing.T) {
	t.Parallel()

	if _, err := NewStageList(DefaultStages(), inputs("A"), nil, nil); err == nil {
		t.Fatal("NewStageList with no id source: want an error")
	}
}

func TestNewStageList_IDs(t *testing.T) {
	t.Parallel()

	t.Run("the default stage and new stages get new ids", func(t *testing.T) {
		t.Parallel()
		ids := &seqIDs{}
		in := []StageInput{{ID: DefaultStageID(), Name: "Corte"}, {Name: "Pintura"}}
		got, err := NewStageList(DefaultStages(), in, nil, ids)
		if err != nil {
			t.Fatalf("NewStageList: %v", err)
		}
		stages := got.Stages()
		if stages[0].ID == DefaultStageID() || stages[0].ID.IsZero() {
			t.Errorf("kept default stage still has the default id: %v", stages[0].ID)
		}
		if stages[0].Name != "Corte" || stages[1].Name != "Pintura" || stages[0].ID == stages[1].ID {
			t.Errorf("stages = %+v", stages)
		}
	})

	t.Run("kept stages keep their ids and may be renamed and reordered", func(t *testing.T) {
		t.Parallel()
		current := listOf(t, "Corte", "Pintura")
		in := []StageInput{{ID: stageID(2), Name: "Pintar"}, {ID: stageID(1), Name: "Corte"}, {Name: "Embalar"}}
		got, err := NewStageList(current, in, nil, &seqIDs{})
		if err != nil {
			t.Fatalf("NewStageList: %v", err)
		}
		stages := got.Stages()
		if stages[0].ID != stageID(2) || stages[0].Name != "Pintar" || stages[1].ID != stageID(1) {
			t.Errorf("stages = %+v", stages)
		}
		if stages[2].ID != shared.StageID(shared.ID{0xa0, 15: 1}) {
			t.Errorf("new stage id = %v, want the first id of the source", stages[2].ID)
		}
		if got.Version() != 2 {
			t.Errorf("Version = %d, want 2", got.Version())
		}
	})

	t.Run("an id of another list is a field error", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: stageID(9), Name: "Corte"}}
		_, err := NewStageList(listOf(t, "Corte"), in, nil, &seqIDs{})
		if got := fieldsOf(t, err)["stages[0].id"]; got != "Esta etapa não existe mais. Recarregue." {
			t.Errorf("stages[0].id = %q", got)
		}
	})

	t.Run("an id sent twice is a field error", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: stageID(1), Name: "A"}, {ID: stageID(1), Name: "B"}}
		_, err := NewStageList(listOf(t, "A"), in, nil, &seqIDs{})
		if got := fieldsOf(t, err)["stages[1].id"]; got != "Esta etapa já está na lista." {
			t.Errorf("stages[1].id = %q", got)
		}
	})

	t.Run("the default id is refused once a list was saved", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: DefaultStageID(), Name: "Corte"}}
		_, err := NewStageList(listOf(t, "Corte"), in, nil, &seqIDs{})
		if !errors.Is(err, shared.ErrInvalid) {
			t.Fatalf("err = %v, want ErrInvalid", err)
		}
	})
}

func TestNewStageList_InUseCannotGo(t *testing.T) {
	t.Parallel()

	current := listOf(t, "Corte", "Pintura", "Embalagem")
	inUse := map[shared.StageID]bool{stageID(2): true}
	keepAll := []StageInput{{ID: stageID(1), Name: "Corte"}, {ID: stageID(2), Name: "Pintura"}, {ID: stageID(3), Name: "Embalagem"}}

	t.Run("removing a stage with jobs is refused", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: stageID(1), Name: "Corte"}, {ID: stageID(3), Name: "Embalagem"}}
		_, err := NewStageList(current, in, inUse, &seqIDs{})
		var inUse *StageInUseError
		if !errors.Is(err, ErrStageInUse) || !errors.Is(err, shared.ErrInvalid) || !errors.As(err, &inUse) || inUse.Name == "" || inUse.Stage.IsZero() {
			t.Fatalf("err = %v, want ErrStageInUse", err)
		}
		want := "A etapa Pintura tem trabalhos. Mova-os antes de remover a etapa."
		if got := fieldsOf(t, err)["stages"]; got != want {
			t.Errorf("message = %q, want %q", got, want)
		}
	})

	t.Run("removing an empty stage is fine", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: stageID(2), Name: "Pintura"}}
		got, err := NewStageList(current, in, inUse, &seqIDs{})
		if err != nil || len(got.Stages()) != 1 {
			t.Fatalf("NewStageList = %v, %v", got, err)
		}
	})

	t.Run("renaming or moving a stage with jobs is fine", func(t *testing.T) {
		t.Parallel()
		in := []StageInput{{ID: stageID(2), Name: "Tinta"}, {ID: stageID(1), Name: "Corte"}, {ID: stageID(3), Name: "Embalagem"}}
		if _, err := NewStageList(current, in, inUse, &seqIDs{}); err != nil {
			t.Fatalf("NewStageList: %v", err)
		}
	})

	t.Run("the default stage cannot go while it has jobs", func(t *testing.T) {
		t.Parallel()
		_, err := NewStageList(DefaultStages(), inputs("Corte"), map[shared.StageID]bool{DefaultStageID(): true}, &seqIDs{})
		if !errors.Is(err, ErrStageInUse) {
			t.Fatalf("err = %v, want ErrStageInUse", err)
		}
	})

	t.Run("nothing removed, nothing refused", func(t *testing.T) {
		t.Parallel()
		if _, err := NewStageList(current, keepAll, inUse, &seqIDs{}); err != nil {
			t.Fatalf("NewStageList: %v", err)
		}
	})
}

func TestStageList_Navigation(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte", "Pintura", "Embalagem")
	a, b, c := stageID(1), stageID(2), stageID(3)
	lost := stageID(9)

	if got := l.First(); got.ID != a {
		t.Errorf("First = %v", got)
	}
	if got, ok := l.Next(a); !ok || got.ID != b {
		t.Errorf("Next(a) = %v, %v", got, ok)
	}
	if _, ok := l.Next(c); ok {
		t.Error("Next(last) = true, want false")
	}
	if _, ok := l.Next(lost); ok {
		t.Error("Next(unknown) = true, want false")
	}
	if got, ok := l.Previous(c); !ok || got.ID != b {
		t.Errorf("Previous(c) = %v, %v", got, ok)
	}
	if _, ok := l.Previous(a); ok {
		t.Error("Previous(first) = true, want false")
	}
	if got, ok := l.Find(b); !ok || got.Name != "Pintura" {
		t.Errorf("Find(b) = %v, %v", got, ok)
	}
	if got, ok := l.Find(lost); ok || got.ID != a {
		t.Errorf("Find(unknown) = %v, %v, want the first stage and false", got, ok)
	}
	if got := (StageList{}).First(); got != (Stage{}) {
		t.Errorf("zero list First = %v", got)
	}
}

func TestStageList_StagesIsACopy(t *testing.T) {
	t.Parallel()

	l := listOf(t, "Corte")
	l.Stages()[0].Name = "Mudado"
	if got := l.First().Name; got != "Corte" {
		t.Errorf("list changed through Stages(): %q", got)
	}
}

func TestRestoreStageList(t *testing.T) {
	t.Parallel()

	ok := []Stage{{ID: stageID(1), Name: "Corte"}, {ID: stageID(2), Name: "Pintura"}}
	tooMany := make([]Stage, 11)
	for i := range tooMany {
		tooMany[i] = Stage{ID: stageID(byte(i + 1)), Name: fmt.Sprint("E", i)}
	}
	tests := []struct {
		name string
		rec  StageListRecord
		bad  bool
	}{
		{"good", StageListRecord{Stages: ok, Version: 3}, false},
		{"version 0", StageListRecord{Stages: ok}, true},
		{"no stages", StageListRecord{Version: 1}, true},
		{"eleven stages", StageListRecord{Stages: tooMany, Version: 1}, true},
		{"zero id", StageListRecord{Stages: []Stage{{Name: "A"}}, Version: 1}, true},
		{"repeated id", StageListRecord{Stages: []Stage{{ID: stageID(1), Name: "A"}, {ID: stageID(1), Name: "B"}}, Version: 1}, true},
		{"repeated name", StageListRecord{Stages: []Stage{{ID: stageID(1), Name: "A"}, {ID: stageID(2), Name: "a"}}, Version: 1}, true},
		{"padded name", StageListRecord{Stages: []Stage{{ID: stageID(1), Name: " A"}}, Version: 1}, true},
		{"empty name", StageListRecord{Stages: []Stage{{ID: stageID(1)}}, Version: 1}, true},
		{"the default stage's id", StageListRecord{Stages: []Stage{{ID: DefaultStageID(), Name: "Em produção"}}, Version: 1}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			l, err := RestoreStageList(tt.rec)
			if tt.bad {
				if !errors.Is(err, ErrInvalidRecord) || errors.Is(err, shared.ErrInvalid) {
					t.Fatalf("err = %v, want ErrInvalidRecord only", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("RestoreStageList: %v", err)
			}
			rec := l.Record()
			if rec.Version != 3 || len(rec.Stages) != 2 || rec.Stages[1] != ok[1] {
				t.Errorf("Record = %+v", rec)
			}
		})
	}
}
