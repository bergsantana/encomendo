package mefake

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/bergsantana/encomendo/backend/internal/adapter/melhorenvio"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// The status words of a label, as Melhor Envio writes them.
const (
	statusPending     = "pending"
	statusReleased    = "released"
	statusGenerated   = "generated"
	statusPosted      = "posted"
	statusDelivered   = "delivered"
	statusUndelivered = "undelivered"
	statusCanceled    = "canceled"
)

// order is a label: in the cart while pending, then paid (released),
// generated, posted and delivered.
type order struct {
	id, protocol         string
	acc                  *account
	service              int
	price                int64
	status               string
	tags                 []string
	tracking, meTracking string

	paidAt, generatedAt, postedAt, deliveredAt, canceledAt time.Time
}

type person struct {
	Name            string `json:"name"`
	Document        string `json:"document"`
	CompanyDocument string `json:"company_document"`
	Address         string `json:"address"`
	PostalCode      string `json:"postal_code"`
}

type cartRequest struct {
	Service json.Number `json:"service"`
	From    person      `json:"from"`
	To      person      `json:"to"`
	Volumes []struct {
		Height json.Number `json:"height"`
		Width  json.Number `json:"width"`
		Length json.Number `json:"length"`
		Weight json.Number `json:"weight"`
	} `json:"volumes"`
	Options struct {
		Tags []struct {
			Tag string `json:"tag"`
		} `json:"tags"`
	} `json:"options"`
}

// addToCart makes a pending label. It never looks for the same tag twice:
// like Melhor Envio, a second call makes a second item.
func (s *Server) addToCart(w http.ResponseWriter, r *http.Request, acc *account) {
	var in cartRequest
	if !readJSON(w, r, &in) {
		return
	}
	sv, fields := checkCart(in)
	if len(fields) > 0 {
		refuse(w, "The given data was invalid.", fields)
		return
	}
	grams := 0
	for _, v := range in.Volumes {
		g, _ := melhorenvio.KgToGrams(v.Weight.String()) // checked by checkCart
		grams += g
	}
	from, _ := shared.NormalizeCEP(in.From.PostalCode) // checked by checkCart
	to, _ := shared.NormalizeCEP(in.To.PostalCode)
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.next()
	o := &order{
		id: s.uuid(), protocol: "ORD-" + strconv.FormatUint(n, 10), acc: acc, service: sv.id,
		price: sv.priceCents(from, to, grams), status: statusPending,
	}
	for _, t := range in.Options.Tags {
		o.tags = append(o.tags, t.Tag)
	}
	if why := sv.unavailable(to, grams); why != "" {
		refuse(w, "The given data was invalid.", map[string][]string{"service": {why}})
		return
	}
	s.orders[o.id] = o
	writeJSON(w, http.StatusCreated, s.cartJSON(o))
}

// checkCart validates the request the way Melhor Envio does for the fields
// the adapter fills, and returns the service. Jadlog asks for the recipient's
// CPF, as ADR 0038 assumes.
func checkCart(in cartRequest) (service, map[string][]string) {
	fields := map[string][]string{}
	add := func(field, msg string) { fields[field] = append(fields[field], msg) }
	id, err := strconv.Atoi(in.Service.String())
	sv, ok := serviceByID(id)
	if err != nil || !ok {
		add("service", "O serviço informado não existe.")
	}
	if in.From.Name == "" {
		add("from.name", "O nome do remetente é obrigatório.")
	}
	if in.To.Name == "" {
		add("to.name", "O nome do destinatário é obrigatório.")
	}
	if in.To.Address == "" {
		add("to.address", "O endereço do destinatário é obrigatório.")
	}
	if _, ok := shared.NormalizeCEP(in.From.PostalCode); !ok {
		add("from.postal_code", "O CEP do remetente é inválido.")
	}
	if _, ok := shared.NormalizeCEP(in.To.PostalCode); !ok {
		add("to.postal_code", "O CEP do destinatário é inválido.")
	}
	if len(in.Volumes) == 0 {
		add("volumes", "Informe ao menos um volume.")
	}
	for _, v := range in.Volumes {
		if g, err := melhorenvio.KgToGrams(v.Weight.String()); err != nil || g < 1 {
			add("volumes.weight", "O peso do volume é inválido.")
		}
	}
	if ok && sv.needsDocument && len(shared.Digits(in.To.Document)) != 11 {
		add("to.document", "O CPF do destinatário é obrigatório para esta transportadora.")
	}
	return sv, fields
}

func (s *Server) cartJSON(o *order) map[string]any {
	tags := make([]map[string]any, 0, len(o.tags))
	for _, t := range o.tags {
		tags = append(tags, map[string]any{"tag": t, "url": nil})
	}
	return map[string]any{
		"id": o.id, "protocol": o.protocol, "status": o.status, "service_id": o.service,
		"price": json.Number(reais(o.price)), "tags": tags,
	}
}

// listCart lists the account's unpaid labels, one page.
func (s *Server) listCart(w http.ResponseWriter, _ *http.Request, acc *account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := []map[string]any{}
	for _, o := range s.sortedOrders(acc) {
		if o.status == statusPending {
			data = append(data, s.cartJSON(o))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"current_page": 1, "last_page": 1, "data": data})
}

// sortedOrders lists the account's labels in creation order; the caller holds
// mu.
func (s *Server) sortedOrders(acc *account) []*order {
	var out []*order
	for _, o := range s.orders {
		if o.acc == acc {
			out = append(out, o)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].id < out[j].id })
	return out
}

// find returns the account's label; the caller holds mu.
func (s *Server) find(acc *account, id string) *order {
	if o := s.orders[id]; o != nil && o.acc == acc {
		return o
	}
	return nil
}

func (s *Server) removeFromCart(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.find(acc, r.PathValue("id"))
	switch {
	case o == nil:
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not found."})
	case o.status != statusPending:
		refuse(w, "Só é possível remover do carrinho uma etiqueta que ainda não foi paga.", nil)
	default:
		delete(s.orders, o.id)
		writeJSON(w, http.StatusOK, map[string]any{})
	}
}

// orderJSON is a label as /orders and /tracking show it.
func (s *Server) orderJSON(o *order) map[string]any {
	return map[string]any{
		"id": o.id, "protocol": o.protocol, "status": o.status, "service_id": o.service,
		"tracking": o.tracking, "melhorenvio_tracking": o.meTracking,
		"created_at": nil, "paid_at": s.stamp(o.paidAt), "generated_at": s.stamp(o.generatedAt),
		"posted_at": s.stamp(o.postedAt), "delivered_at": s.stamp(o.deliveredAt),
		"canceled_at": s.stamp(o.canceledAt), "expired_at": nil,
	}
}

func (s *Server) getOrder(w http.ResponseWriter, r *http.Request, acc *account) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.find(acc, r.PathValue("id"))
	if o == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not found."})
		return
	}
	writeJSON(w, http.StatusOK, s.orderJSON(o))
}

type idsBody struct {
	Orders []string `json:"orders"`
}

// labelsOf returns the account's labels named by ids, or false after writing
// the 404 for the first missing one; the caller holds mu.
func (s *Server) labelsOf(w http.ResponseWriter, acc *account, ids []string) ([]*order, bool) {
	out := make([]*order, 0, len(ids))
	for _, id := range ids {
		o := s.find(acc, id)
		if o == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not found."})
			return nil, false
		}
		out = append(out, o)
	}
	return out, len(out) > 0
}

// checkout pays the unpaid labels from the balance, all or none. A balance
// that falls short is the 422 the adapter reads as "saldo insuficiente".
func (s *Server) checkout(w http.ResponseWriter, r *http.Request, acc *account) {
	var in idsBody
	if !readJSON(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, ok := s.labelsOf(w, acc, in.Orders)
	if !ok {
		return
	}
	var total int64
	for _, o := range list {
		if o.status != statusPending {
			refuse(w, "A etiqueta já foi paga ou cancelada.", nil)
			return
		}
		total += o.price
	}
	if total > acc.balance {
		refuse(w, "Saldo insuficiente. Adicione saldo na sua conta do Melhor Envio para continuar.", nil)
		return
	}
	acc.balance -= total
	now := s.opts.Now().UTC()
	for _, o := range list {
		o.status, o.paidAt = statusReleased, now
	}
	writeJSON(w, http.StatusOK, map[string]any{"purchase": map[string]any{
		"id": s.uuid(), "total": json.Number(reais(total)), "status": "paid", "orders": in.Orders,
	}})
}

// generate makes paid labels printable and gives each Melhor Envio's own
// tracking code; the carrier's code comes when it is posted.
func (s *Server) generate(w http.ResponseWriter, r *http.Request, acc *account) {
	var in idsBody
	if !readJSON(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, ok := s.labelsOf(w, acc, in.Orders)
	if !ok {
		return
	}
	for _, o := range list {
		if o.status != statusReleased {
			refuse(w, "A etiqueta não está paga.", nil)
			return
		}
	}
	now := s.opts.Now().UTC()
	out := map[string]any{}
	for _, o := range list {
		o.status, o.generatedAt, o.meTracking = statusGenerated, now, "ME"+strings.ToUpper(strings.ReplaceAll(o.protocol, "ORD-", ""))+"BR"
		out[o.id] = map[string]any{"status": true, "message": nil}
	}
	writeJSON(w, http.StatusOK, out)
}

// print answers with the address of the labels' PDF, which the fake serves.
func (s *Server) print(w http.ResponseWriter, r *http.Request, acc *account) {
	var in struct {
		Mode   string   `json:"mode"`
		Orders []string `json:"orders"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, ok := s.labelsOf(w, acc, in.Orders)
	if !ok {
		return
	}
	for _, o := range list {
		if o.generatedAt.IsZero() {
			refuse(w, "A etiqueta ainda não foi gerada.", nil)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": s.publicURL(r) + "/labels/" + strings.Join(in.Orders, ",") + ".pdf"})
}

// tracking answers a map by order id; a label the account does not have is
// missing from it.
func (s *Server) tracking(w http.ResponseWriter, r *http.Request, acc *account) {
	var in idsBody
	if !readJSON(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]any{}
	for _, id := range in.Orders {
		if o := s.find(acc, id); o != nil {
			out[id] = s.orderJSON(o)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// cancel cancels a paid or generated label and gives its price back. A label
// already posted is answered with canceled false, a 200, as Melhor Envio does.
func (s *Server) cancel(w http.ResponseWriter, r *http.Request, acc *account) {
	var in struct {
		Order struct {
			ID string `json:"id"`
		} `json:"order"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	o := s.find(acc, in.Order.ID)
	if o == nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"message": "Not found."})
		return
	}
	if o.status != statusReleased && o.status != statusGenerated {
		writeJSON(w, http.StatusOK, map[string]any{o.id: map[string]any{"canceled": false, "message": "A etiqueta não pode mais ser cancelada."}})
		return
	}
	acc.balance += o.price
	o.status, o.canceledAt = statusCanceled, s.opts.Now().UTC()
	writeJSON(w, http.StatusOK, map[string]any{o.id: map[string]any{"canceled": true, "message": nil}})
}

// label serves a PDF stand-in so a "Imprimir etiqueta" link opens something.
func (s *Server) label(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/pdf")
	_, _ = w.Write(minimalPDF(r.PathValue("name"))) // the client went away; nothing to do
}

// minimalPDF is a one-page PDF that says it is a fake label.
func minimalPDF(name string) []byte {
	text := strings.NewReplacer("(", "", ")", "", "\\", "").Replace("FAKE MELHOR ENVIO LABEL " + name)
	if len(text) > 120 {
		text = text[:120]
	}
	stream := "BT /F1 12 Tf 40 700 Td (" + text + ") Tj ET"
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 420 595] /Contents 4 0 R /Resources << /Font << /F1 5 0 R >> >> >>",
		"<< /Length " + strconv.Itoa(len(stream)) + " >>\nstream\n" + stream + "\nendstream",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
	}
	var b strings.Builder
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		b.WriteString(strconv.Itoa(i+1) + " 0 obj\n" + o + "\nendobj\n")
	}
	xref := b.Len()
	b.WriteString("xref\n0 " + strconv.Itoa(len(objs)+1) + "\n0000000000 65535 f \n")
	for _, off := range offsets {
		b.WriteString(pad10(off) + " 00000 n \n")
	}
	b.WriteString("trailer\n<< /Size " + strconv.Itoa(len(objs)+1) + " /Root 1 0 R >>\nstartxref\n" + strconv.Itoa(xref) + "\n%%EOF\n")
	return []byte(b.String())
}

func pad10(n int) string {
	s := strconv.Itoa(n)
	return strings.Repeat("0", 10-len(s)) + s
}
