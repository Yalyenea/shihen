package ui

import (
	"slices"
	"strings"

	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type comparedApp struct{ id, name string }

// Foreground applications and process samplers can use different IDs.
func (p comparedApp) matches(name, id string) bool {
	return (id != "" && id == p.id) || strings.EqualFold(name, p.name)
}

type appFilter struct {
	query  *ui.Signal[string]
	pinned *ui.Signal[[]comparedApp]
}

func newAppFilter() appFilter {
	return appFilter{ui.NewSignal(""), ui.NewSignalFunc[[]comparedApp](nil, slices.Equal)}
}

type appMatch struct {
	terms  []string
	pinned []comparedApp
}

func (f appFilter) current() appMatch {
	terms := strings.FieldsFunc(strings.ToLower(f.query.Get()), func(r rune) bool {
		return strings.ContainsRune(",，、;；|\n", r)
	})
	for i := range terms {
		terms[i] = strings.TrimSpace(terms[i])
	}
	return appMatch{slices.DeleteFunc(terms, func(s string) bool { return s == "" }), f.pinned.Get()}
}

func (m appMatch) active() bool { return len(m.terms)+len(m.pinned) > 0 }

func (m appMatch) matches(name, id string) bool {
	if !m.active() {
		return true
	}
	for _, p := range m.pinned {
		if p.matches(name, id) {
			return true
		}
	}
	if len(m.terms) == 0 {
		return false
	}
	name, id = strings.ToLower(name), strings.ToLower(id)
	for _, q := range m.terms {
		if strings.Contains(name, q) || strings.Contains(id, q) {
			return true
		}
	}
	return false
}

func (f appFilter) toggle(app comparedApp) {
	pins := slices.Clone(f.pinned.Peek())
	if i := slices.IndexFunc(pins, func(p comparedApp) bool { return p.matches(app.name, app.id) }); i >= 0 {
		f.pinned.Set(slices.Delete(pins, i, i+1))
	} else {
		f.pinned.Set(append(pins, app))
		f.query.Set("")
	}
}

func (f appFilter) name(label, detail, name, id string) {
	app := comparedApp{id, name}
	ui.Text(label).Style(stBody, s.FontWeight(s.Medium), s.SingleLine(true), s.Cursor(s.CursorPointer),
		s.Hover(s.TextColor(colAccent))).Tooltip(detail + "\n" + locales.CompareHint()).OnClick(func() { f.toggle(app) })
}

func (st *appState) comparison() {
	f := st.appFilter
	ui.Dynamic(func() {
		pins := f.pinned.Get()
		if len(pins) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.Comparing()).Style(stMuted)
			for _, p := range pins {
				ui.Text(p.name+"  ×").Label(locales.RemoveCompare(p.name)).Style(stRangeTab, stRangeTabActive, s.MaxWidth(220), s.SingleLine(true)).Tooltip(p.id).OnClick(func() { f.toggle(p) })
			}
			ui.Text(locales.ClearCompare()).Style(stInlineLink).OnClick(func() {
				f.pinned.Set(nil)
				f.query.Set("")
			})
		})
	})
}
