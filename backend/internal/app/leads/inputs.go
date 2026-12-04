package leads

import (
	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// ListQuery is listLeads' filter as the screen sends it.
type ListQuery struct {
	Status leads.Status
	// Search is "Buscar por nome ou WhatsApp".
	Search string
	Ad     shared.ID
}

// NewInput is "Novo interessado".
type NewInput struct {
	Name, Phone, Email, Note string
}

// CorrectInput is "Corrigir dados"; Email "" removes it.
type CorrectInput struct {
	ID          shared.ID
	Name, Email string
	Version     int
}

// MoveInput is "Mudar status".
type MoveInput struct {
	ID      shared.ID
	Status  leads.Status
	Version int
}

// NoteInput is "Adicionar observação"; a note takes no version.
type NoteInput struct {
	ID   shared.ID
	Text string
}

// VersionInput names a lead at the version the screen read.
type VersionInput struct {
	ID      shared.ID
	Version int
}

// ConvertInput is "Criar pedido": the lead, and the order just made in the
// same transaction with its number.
type ConvertInput struct {
	Lead   shared.ID
	Order  shared.OrderID
	Number int
}
