package audit

import (
	"bytes"
	"encoding/json"
	"reflect"
	"sort"
)

var jsonNull = json.RawMessage("null")

// Explain turns the rows of whole transactions into entries, newest first,
// for viewer v. The rows of one transaction (one Xact; a row with no Xact
// alone) that touch one subject make one entry: a subject's own row and its
// children, such as an order with its items and payments. Rows of tables
// not in the catalogue, columns it does not list, and cost columns for a
// viewer who does not see costs are dropped; an entry left with no change
// is dropped (ADR 0034). Only rows of v.Store are read.
func Explain(rows []Row, v Viewer) []Entry {
	var own []Row
	for _, r := range rows {
		if !v.Store.IsZero() && r.Tenant == v.Store {
			own = append(own, r)
		}
	}
	var out []Entry
	for _, group := range byTransaction(own) {
		out = append(out, explainTransaction(group, v)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.At.Equal(b.At) {
			return a.At.After(b.At)
		}
		if a.Xact != b.Xact {
			return a.Xact > b.Xact
		}
		return a.FirstRow < b.FirstRow
	})
	return out
}

// txKey groups rows: by transaction, or by row for a row written before
// 0023, which carries no transaction.
type txKey struct {
	xact uint64
	row  int64
}

// byTransaction splits rows by transaction, each group in row order.
func byTransaction(rows []Row) [][]Row {
	index := map[txKey]int{}
	var groups [][]Row
	for _, r := range rows {
		k := txKey{xact: r.Xact}
		if r.Xact == 0 {
			k.row = r.ID
		}
		i, ok := index[k]
		if !ok {
			i = len(groups)
			index[k] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], r)
	}
	for _, g := range groups {
		sort.Slice(g, func(i, j int) bool { return g[i].ID < g[j].ID })
	}
	return groups
}

// draft is an entry being built, and whether its subject's own row was seen.
type draft struct {
	entry   Entry
	hasRoot bool
}

// explainTransaction builds one entry per subject the rows touch, in the
// order the subjects first appear.
func explainTransaction(rows []Row, v Viewer) []Entry {
	drafts := map[Subject]*draft{}
	var order []Subject
	for _, r := range rows {
		t, ok := tableNamed(r.Table)
		if !ok {
			continue
		}
		data := r.New
		if r.Action == RowDelete {
			data = r.Old
		}
		subject, root := subjectOf(t, data)
		d, ok := drafts[subject]
		if !ok {
			d = newDraft(r, t, subject)
			drafts[subject] = d
			order = append(order, subject)
		}
		d.add(t, r, data, root, v)
	}
	var out []Entry
	for _, s := range order {
		if d := drafts[s]; len(d.entry.Changes) > 0 {
			out = append(out, d.entry)
		}
	}
	return out
}

func newDraft(r Row, t Table, subject Subject) *draft {
	return &draft{entry: Entry{
		Xact: r.Xact, FirstRow: r.ID, At: r.At, Actor: r.Actor, ActorKind: r.ActorKind,
		Action: ActionChanged, Area: t.Area, Subject: subject,
	}}
}

// add puts row r of table t into the entry. The subject's own row, the
// first time, gives the entry its action, area and label.
func (d *draft) add(t Table, r Row, data RowData, root bool, v Viewer) {
	if r.At.After(d.entry.At) {
		d.entry.At = r.At
	}
	if root && !d.hasRoot {
		d.hasRoot = true
		d.entry.Action = actionOf(r.Action)
		d.entry.Area = t.Area
		if t.Label != nil {
			d.entry.Subject.Label = t.Label(data)
		}
	}
	part := ""
	if t.Part != nil && (!root || t.IDColumn == "") {
		part = t.Part(data)
	}
	d.entry.Changes = append(d.entry.Changes, changesOf(t, r, data, part, v)...)
}

// subjectOf returns the subject row belongs to, and whether row is the
// subject's own row rather than a child's. The label is left empty here:
// only the subject's own row may carry it.
func subjectOf(t Table, row RowData) (Subject, bool) {
	for _, p := range t.Parents {
		if id := stringOf(row, p.Column); id != "" {
			return Subject{Kind: p.Kind, ID: id}, false
		}
	}
	id := ""
	if t.IDColumn != "" {
		id = stringOf(row, t.IDColumn)
	}
	return Subject{Kind: t.Subject, ID: id}, true
}

func actionOf(a RowAction) Action {
	switch a {
	case RowInsert:
		return ActionCreated
	case RowDelete:
		return ActionDeleted
	default:
		return ActionChanged
	}
}

// changesOf returns the fields of r that the catalogue lists, the viewer may
// see, and the action shows: on an insert the fields with a value, on a
// delete the fields that had one, on an update the fields that changed.
func changesOf(t Table, r Row, data RowData, part string, v Viewer) []Change {
	currency := "BRL"
	if t.CurrencyColumn != "" {
		if c := stringOf(data, t.CurrencyColumn); c != "" {
			currency = c
		}
	}
	var out []Change
	for _, f := range t.Fields {
		if f.Cost && !v.SeesCosts {
			continue
		}
		c, ok := changeOf(f, r)
		if !ok {
			continue
		}
		c.Table, c.Row, c.Part = t.Name, r.Action, part
		if f.Kind == KindMoney {
			c.Currency = currency
		}
		out = append(out, c)
	}
	return out
}

// changeOf returns the change of one field, and false when the field shows
// nothing for r's action or holds a value of the wrong shape.
func changeOf(f Field, r Row) (Change, bool) {
	before, after := valueOf(r.Old, f.Column), valueOf(r.New, f.Column)
	c := Change{Field: f.Column, Label: f.Label, Kind: f.Kind}
	var ok bool
	switch r.Action {
	case RowInsert:
		if isNull(after) {
			return Change{}, false
		}
		c.To, ok = render(f, after)
	case RowDelete:
		if isNull(before) {
			return Change{}, false
		}
		c.From, ok = render(f, before)
	case RowUpdate:
		if sameJSON(before, after) {
			return Change{}, false
		}
		var okFrom, okTo bool
		c.From, okFrom = render(f, before)
		c.To, okTo = render(f, after)
		if f.Opaque != nil && !isNull(before) && !isNull(after) {
			c.To, okTo = marshal(f.Opaque.Changed)
		}
		ok = okFrom && okTo
	}
	return c, ok
}

// valueOf returns a column of row, a JSON null when it is absent.
func valueOf(row RowData, column string) json.RawMessage {
	if raw, ok := row[column]; ok && len(bytes.TrimSpace(raw)) > 0 {
		return raw
	}
	return jsonNull
}

func isNull(raw json.RawMessage) bool { return bytes.Equal(bytes.TrimSpace(raw), jsonNull) }

// sameJSON reports whether two values hold the same JSON, whatever their
// spacing.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	return reflect.DeepEqual(x, y)
}

// render returns a value as the screen shows it: an opaque column's word, a
// coded column's pt-BR name, and otherwise the value itself when it has the
// field's shape. It returns false for a value of another shape, such as an
// object in a column that is not opaque, which never leaves this package.
func render(f Field, raw json.RawMessage) (json.RawMessage, bool) {
	if isNull(raw) {
		if f.Null != "" {
			return marshal(f.Null)
		}
		return jsonNull, true
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil, false
	}
	if f.Opaque != nil {
		return marshal(f.Opaque.Set)
	}
	switch f.Kind {
	case KindText, KindDate, KindDateTime:
		s, ok := v.(string)
		if !ok {
			return nil, false
		}
		if name, coded := f.Values[s]; coded {
			s = name
		}
		return marshal(s)
	case KindMoney, KindNumber, KindPercent:
		n, ok := v.(float64)
		if !ok || n != float64(int64(n)) {
			return nil, false
		}
		return marshal(int64(n))
	case KindBool:
		b, ok := v.(bool)
		if !ok {
			return nil, false
		}
		return marshal(b)
	}
	return nil, false
}

func marshal(v any) (json.RawMessage, bool) {
	b, err := json.Marshal(v)
	return b, err == nil
}
