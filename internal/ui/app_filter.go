package ui

import (
	"fmt"
	"slices"
	"strings"

	"shihen/internal/domain"
	"shihen/internal/locales"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

type comparedApp struct{ id, name string }

// Foreground applications and process samplers can use different IDs.
func (p comparedApp) matches(name, id string) bool {
	if id != "" && id == p.id {
		return true
	}
	if !strings.EqualFold(name, p.name) {
		return false
	}
	// Keep distinct executables apart, even when their names coincide.
	return id == "" || p.id == "" || resourceID(id) != resourceID(p.id)
}

func resourceID(id string) bool {
	return strings.HasPrefix(id, "app:") || strings.HasPrefix(id, "proc:") || strings.HasPrefix(id, "exe:")
}

type appFilter struct {
	query  *ui.Signal[string]
	pinned *ui.Signal[[]comparedApp]
	colors map[string]int
}

func newAppFilter() appFilter {
	return appFilter{ui.NewSignal(""), ui.NewSignalFunc[[]comparedApp](nil, slices.Equal), make(map[string]int)}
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

func (st *appState) comparison(metric domain.ResourceMask) {
	f := st.appFilter
	ui.Dynamic(func() {
		pins := f.pinned.Get()
		if len(pins) == 0 {
			return
		}
		ui.Row().Style(s.Width(s.Fill), s.Wrap(true), s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Text(locales.Comparing()).Style(stMuted)
			for _, p := range pins {
				label := p.name
				number, total := 1, 0
				for _, other := range pins {
					if p.name == other.name {
						total++
						if other.id < p.id {
							number++
						}
					}
				}
				if total > 1 {
					label += fmt.Sprintf(" (%d)", number)
				}
				ui.Text(label+"  ×").Label(locales.RemoveCompare(label)).Style(stRangeTab, stRangeTabActive, s.MaxWidth(220), s.SingleLine(true)).Tooltip(label).OnClick(func() { f.toggle(p) })
			}
			ui.Text(locales.ClearCompare()).Style(stInlineLink).OnClick(func() {
				f.pinned.Set(nil)
				f.query.Set("")
			})
		})
	})
	st.appTrendPanel(metric)
}
