package collector

import (
	"strings"
	"time"

	"shihen/internal/domain"
)

const (
	shift   = 1 << 17
	control = 1 << 18
	option  = 1 << 19
	command = 1 << 20
)

var keyCodeLabels = map[int64]string{
	0: "A", 1: "S", 2: "D", 3: "F", 4: "H", 5: "G", 6: "Z", 7: "X", 8: "C", 9: "V",
	11: "B", 12: "Q", 13: "W", 14: "E", 15: "R", 16: "Y", 17: "T",
	18: "1", 19: "2", 20: "3", 21: "4", 22: "6", 23: "5", 24: "=", 25: "9", 26: "7",
	27: "-", 28: "8", 29: "0", 30: "]", 31: "O", 32: "U", 33: "[", 34: "I", 35: "P",
	36: "↩", 37: "L", 38: "J", 39: "'", 40: "K", 41: ";", 42: "\\", 43: ",", 44: "/",
	45: "N", 46: "M", 47: ".", 48: "Tab", 49: "Space", 50: "`", 51: "⌫", 53: "Esc",
	76: "↩",
	96: "F5", 97: "F6", 98: "F7", 99: "F3", 100: "F8", 101: "F9",
	103: "F11", 109: "F10", 111: "F12", 115: "Home", 116: "PgUp", 117: "⌦",
	118: "F4", 119: "End", 120: "F2", 121: "PgDn", 122: "F1",
	123: "←", 124: "→", 125: "↓", 126: "↑",
}

func formatCombo(code int64, flags uint64) string {
	key, ok := keyCodeLabels[code]
	if !ok {
		return ""
	}
	var b strings.Builder
	if flags&control != 0 {
		b.WriteString("⌃")
	}
	if flags&option != 0 {
		b.WriteString("⌥")
	}
	if flags&shift != 0 {
		b.WriteString("⇧")
	}
	if flags&command != 0 {
		b.WriteString("⌘")
	}
	b.WriteString(key)
	return b.String()
}

func recordKeyCode(m *domain.KeyMinute, code int64) {
	addKeyHits(m, code, 1)
}

func addKeyHits(m *domain.KeyMinute, code, hits int64) {
	if code < 0 || code > 255 {
		return
	}
	if m.KeyCodes == nil {
		m.KeyCodes = make(map[int]int64, 32)
	}
	m.KeyCodes[int(code)] += hits
}

// Virtual positions, independent of keyboard layout. No character conversion.
func countKey(m *domain.KeyMinute, code int64, flags uint64) {
	addKeyBucket(m, code, flags, 1, command, formatCombo)
}

func addKeyBucket(m *domain.KeyMinute, code int64, flags uint64, hits int64, primary uint64, comboLabel func(int64, uint64) string) {
	addKeyHits(m, code, hits)
	c := &m.Counts
	if code >= 54 && code <= 63 {
		c.Modifier += hits
		return
	}
	if flags&(command|control|option) != 0 {
		c.Shortcut += hits
		if combo := comboLabel(code, flags); combo != "" {
			if m.Combos == nil {
				m.Combos = make(map[string]int64, 8)
			}
			m.Combos[combo] += hits
		}
		if flags&(command|control|option|shift) == primary {
			for i, k := range [...]int64{8, 9, 7, 6, 1, 3} {
				if code == k {
					m.Chords[i] += hits
					break
				}
			}
		}
		return
	}
	switch code {
	case 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16, 17, 31, 32, 34, 35, 37, 38, 40, 45, 46:
		c.Alpha += hits
	case 18, 19, 20, 21, 22, 23, 25, 26, 28, 29, 82, 83, 84, 85, 86, 87, 88, 89, 91, 92:
		c.Digit += hits
	case 36, 76:
		c.Enter += hits
	case 51:
		c.Backspace += hits
	case 123, 124, 125, 126:
		c.Arrow += hits
	case 49:
		c.Space += hits
	default:
		c.Other += hits
	}
}

type keyWindow struct {
	since           int64
	current, closed domain.KeyMinute
}

func (w *keyWindow) advance(now int64) {
	minute := now - now%60000
	if w.since == 0 || now < w.since || now-w.since > 5000 {
		w.closed = w.current
		w.current = domain.KeyMinute{MinuteMS: minute}
		w.since = now
	}
	if minute != w.current.MinuteMS {
		w.current.ObservedMS += minute - w.since
		w.closed = w.current
		w.current = domain.KeyMinute{MinuteMS: minute}
		w.since = minute
	}
	w.current.ObservedMS += now - w.since
	w.since = now
}

func (w *keyWindow) flush(now time.Time, emit func(domain.Event) error) error {
	w.advance(now.UnixMilli())
	for _, m := range []domain.KeyMinute{w.closed, w.current} {
		if m.ObservedMS != 0 || m.Counts.Total() != 0 {
			// A press and a flush can land in the same millisecond.
			m.ObservedMS = max(m.ObservedMS, 1)
			if err := emit(domain.Event{Keys: &m}); err != nil {
				return err
			}
		}
	}
	w.closed = domain.KeyMinute{}
	w.current = domain.KeyMinute{MinuteMS: w.current.MinuteMS}
	return nil
}
