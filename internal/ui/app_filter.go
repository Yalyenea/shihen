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

type comparedApp struct {
	id, name, resource string
	ambiguous          bool
}

func foregroundApp(a domain.AppTotal) comparedApp {
	id := a.ResourceID
	if path, ok := strings.CutPrefix(a.AppID, "win:"); ok {
		id = domain.ExecutableID(strings.ToLower(path))
	}
	return comparedApp{id: a.AppID, name: a.Name, resource: id, ambiguous: a.ResourceAmbiguous}
}

// Foreground applications and process samplers can use different IDs.
func (p comparedApp) matches(other comparedApp) bool {
	if other.id != "" && other.id == p.id {
		return true
	}
	// Only fall back to the display name when no executable link is known.
	if p.ambiguous || other.ambiguous {
		return false
	}
	if p.resource != "" && resourceID(other.id) {
		return p.resource == other.id
	}
	if other.resource != "" && resourceID(p.id) {
		return other.resource == p.id
	}
	if !strings.EqualFold(other.name, p.name) {
		return false
	}
	// Keep distinct executables apart, even when their names coincide.
	return other.id == "" || p.id == "" || resourceID(other.id) != resourceID(p.id)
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
	return m.includes(comparedApp{id: id, name: name})
}

func (m appMatch) includes(app comparedApp) bool {
	if !m.active() {
		return true
	}
	for _, p := range m.pinned {
		if p.matches(app) {
			return true
		}
	}
	if len(m.terms) == 0 {
		return false
	}
	name, id := strings.ToLower(app.name), strings.ToLower(app.id)
	for _, q := range m.terms {
		if strings.Contains(name, q) || strings.Contains(id, q) {
			return true
		}
	}
	return false
}

func (f appFilter) toggle(app comparedApp) {
	pins := slices.Clone(f.pinned.Peek())
	if i := slices.IndexFunc(pins, func(p comparedApp) bool { return p.matches(app) }); i >= 0 {
		f.pinned.Set(slices.Delete(pins, i, i+1))
	} else {
		f.pinned.Set(append(pins, app))
		f.query.Set("")
	}
}

func (f appFilter) name(label, detail string, app comparedApp) {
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
