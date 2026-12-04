package leads

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/domain/leads"
	"github.com/bergsantana/encomendo/backend/internal/domain/order"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// MaxEntries is how many history entries a lead's view shows, newest first.
const MaxEntries = 100

// Source is where a lead first came from; Ad is set for a form of an ad
// made in Encomendo.
type Source struct {
	Kind leads.SourceKind
	Ad   *Ref
}

// Summary is one row of "Interessados". Name, Phone and WhatsAppURL are
// empty once the data were erased.
type Summary struct {
	ID             shared.ID
	Status         leads.Status
	Anonymized     bool
	Name           string
	Phone          string
	WhatsAppURL    string
	Source         Source
	LastActivityAt time.Time
	CreatedAt      time.Time
	Version        int
}

// OrderRef is an order with its number as shown ("P-0231").
type OrderRef struct {
	ID     shared.OrderID
	Number string
}

// Actor is the staff member who made an entry.
type Actor struct {
	ID   shared.UserID
	Name string
}

// AnswerView is one answer of a form, with the label the screen shows.
type AnswerView struct {
	Key, Label, Value string
}

// EntryView is one event of the history.
type EntryView struct {
	Kind    leads.EntryKind
	At      time.Time
	By      *Actor
	Ad      *Ref
	Answers []AnswerView
	OptIn   *bool
	From    leads.Status
	To      leads.Status
	Order   *OrderRef
	Text    string
}

// View is one Interessado with its history.
type View struct {
	Summary
	Email    string
	Customer *Ref
	Order    *OrderRef
	// AnonymizesOn is when the daily job erases the data; nil for "Virou
	// pedido" and once erased.
	AnonymizesOn     *shared.CivilDate
	AnonymizedAt     *time.Time
	Entries          []EntryView
	EntriesTruncated bool
}

// TodayView is Hoje's "Novos interessados" entry.
type TodayView struct{ NewCount int }

// The "Chamar no WhatsApp" texts (docs/product/design-document.md).
const (
	greetForm  = "Olá, %s! Aqui é da %s. Recebemos o seu contato pelo nosso anúncio. Como podemos ajudar?"
	greetStaff = "Olá, %s! Aqui é da %s. Como podemos ajudar?"
)

// answerLabels are the fixed questions' labels; a custom question shows its
// key, as Meta gives no label with the answers.
var answerLabels = map[string]string{
	"full_name": "Nome", "first_name": "Nome", "last_name": "Sobrenome", "phone_number": "WhatsApp", "email": "E-mail",
}

// viewer builds views for one store, with the names it read.
type viewer struct {
	s     *Service
	store StoreFacts
	ads   map[shared.ID]string
	names map[shared.UserID]string
}

// newViewer reads the store and the names of the ads and actors of ls and
// entries.
func (s *Service) newViewer(ctx context.Context, ls []*leads.Lead, entries []leads.Entry) (viewer, error) {
	store, err := s.d.Store.Facts(ctx)
	if err != nil {
		return viewer{}, fmt.Errorf("read the store: %w", err)
	}
	var adIDs []shared.ID
	var users []shared.UserID
	for _, l := range ls {
		if !l.SourceAd().IsZero() {
			adIDs = append(adIDs, l.SourceAd())
		}
	}
	for _, e := range entries {
		if !e.AdID.IsZero() {
			adIDs = append(adIDs, e.AdID)
		}
		if !e.Actor.IsZero() {
			users = append(users, e.Actor)
		}
	}
	v := viewer{s: s, store: store, ads: map[shared.ID]string{}, names: map[shared.UserID]string{}}
	if len(adIDs) > 0 {
		if v.ads, err = s.d.Refs.AdNames(ctx, adIDs); err != nil {
			return viewer{}, fmt.Errorf("read the ads' names: %w", err)
		}
	}
	if len(users) > 0 {
		if v.names, err = s.d.Names.Members(ctx, users); err != nil {
			return viewer{}, fmt.Errorf("read the members' names: %w", err)
		}
	}
	return v, nil
}

func (v viewer) ad(id shared.ID) *Ref {
	name, ok := v.ads[id]
	if id.IsZero() || !ok {
		return nil
	}
	return &Ref{ID: id, Name: name}
}

// summary is the row of l; the person's data only while not erased.
func (v viewer) summary(l *leads.Lead) (Summary, error) {
	out := Summary{
		ID: l.ID(), Status: l.Status(), Anonymized: l.Anonymized(), Source: Source{Kind: l.Source(), Ad: v.ad(l.SourceAd())},
		LastActivityAt: l.LastActivity(), CreatedAt: l.CreatedAt(), Version: l.Version(),
	}
	if l.Anonymized() {
		return out, nil
	}
	text := greetStaff
	if l.Source() == leads.SourceMetaForm {
		text = greetForm
	}
	link, err := v.s.d.WhatsApp.Link(l.Phone(), fmt.Sprintf(text, firstName(l.Name()), v.store.Name))
	if err != nil {
		return Summary{}, fmt.Errorf("the lead's WhatsApp link: %w", err)
	}
	out.Name, out.Phone, out.WhatsAppURL = l.Name(), l.Phone(), link
	return out, nil
}

// view is the page of l with its newest entries (at most MaxEntries + 1 to
// tell a longer history) and the customer with the same WhatsApp.
func (v viewer) view(l *leads.Lead, entries []leads.Entry, customer *Ref) (View, error) {
	sum, err := v.summary(l)
	if err != nil {
		return View{}, err
	}
	out := View{Summary: sum, Email: l.Email(), Customer: customer, EntriesTruncated: len(entries) > MaxEntries}
	if id, n := l.Order(); !id.IsZero() {
		out.Order = &OrderRef{ID: id, Number: order.Number(n).String()}
	}
	if at := l.AnonymizedAt(); !at.IsZero() {
		out.AnonymizedAt, out.Customer = &at, nil
	} else if l.Status() != leads.StatusConverted {
		day := shared.DateOf(l.ErasesAt(), v.store.Location)
		out.AnonymizesOn = &day
	}
	entries = entries[:min(len(entries), MaxEntries)]
	out.Entries = make([]EntryView, 0, len(entries))
	for _, e := range entries {
		out.Entries = append(out.Entries, v.entry(e))
	}
	return out, nil
}

func (v viewer) entry(e leads.Entry) EntryView {
	out := EntryView{Kind: e.Kind, At: e.At, Ad: v.ad(e.AdID), OptIn: e.OptIn, From: e.From, To: e.To, Text: e.Text}
	if name, ok := v.names[e.Actor]; ok && !e.Actor.IsZero() {
		out.By = &Actor{ID: e.Actor, Name: name}
	}
	if !e.Order.IsZero() {
		out.Order = &OrderRef{ID: e.Order, Number: order.Number(e.OrderNumber).String()}
	}
	for _, a := range e.Answers {
		label, ok := answerLabels[a.Key]
		if !ok {
			label = a.Key
		}
		out.Answers = append(out.Answers, AnswerView{Key: a.Key, Label: label, Value: a.Value})
	}
	return out
}

// firstName is the first word of a name, for the WhatsApp greeting.
func firstName(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return name
}
