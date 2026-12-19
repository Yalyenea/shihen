package collector

import (
	"reflect"
	"testing"
	"time"
	"unsafe"

	"shihen/internal/domain"
)

func TestWindowsKeyPacket(t *testing.T) {
	var packet keyPacket
	if unsafe.Offsetof(packet.flags) != unsafe.Sizeof(packet.header)+2 {
		t.Fatal("wrong RAWKEYBOARD flag offset")
	}
	if packet.pressed() {
		t.Fatal("non-keyboard input counted")
	}
	packet.header.kind = 1
	for _, flags := range []uint16{0, 2, 4} {
		packet.flags = flags
		if !packet.pressed() {
			t.Fatalf("missed press, flags=%d", flags)
		}
		packet.flags++
		if packet.pressed() {
			t.Fatalf("release counted, flags=%d", packet.flags)
		}
	}
}

func TestWindowsKeyTotals(t *testing.T) {
	var counter windowsKeyCounter
	var got []domain.KeyMinute
	emit := func(e domain.Event) error {
		got = append(got, *e.Keys)
		return nil
	}
	sample := func(ms int64, paused, down bool) {
		t.Helper()
		if down && !paused {
			var packet keyPacket
			packet.header.kind = 1
			counter.advance(ms)
			counter.tally(&packet)
		}
		if err := counter.sample(time.UnixMilli(ms), paused, 0, emit); err != nil {
			t.Fatal(err)
		}
	}
	sample(119800, false, true)
	sample(119900, false, false)
	sample(120100, false, true)
	sample(120200, false, true)
	sample(120300, true, true)
	sample(140000, true, true)
	sample(180000, false, true)
	sample(181000, false, false)
	want := []domain.KeyMinute{
		{MinuteMS: 60000, ObservedMS: 200, Counts: domain.KeyCounts{Other: 1}},
		{MinuteMS: 120000, ObservedMS: 100, Counts: domain.KeyCounts{Other: 1}},
		{MinuteMS: 120000, ObservedMS: 100, Counts: domain.KeyCounts{Other: 1}},
		{MinuteMS: 180000, ObservedMS: 1000, Counts: domain.KeyCounts{Other: 1}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("unexpected keyboard aggregates: %+v", got)
	}
}

func TestWindowsHeatmap(t *testing.T) {
	var c windowsKeyCounter
	var p keyPacket
	p.header.kind = 1
	p.position, p.flags = 29, 2
	c.tally(&p)
	p.position, p.flags = 46, 0
	c.tally(&p)
	c.tally(&p)
	p.flags = 1
	c.tally(&p)
	p.position, p.flags = 29, 3
	c.tally(&p)
	p.position, p.flags = 46, 0
	c.tally(&p)
	p.position, p.flags = 75, 2
	c.tally(&p)
	k := c.current
	if k.Counts.Total() != 4 || k.Counts.Arrow != 1 || k.Counts.Alpha != 1 || k.Counts.Modifier != 1 || k.KeyCodes[62] != 1 || k.KeyCodes[8] != 2 || k.Chords[0] != 1 || k.Combos["Ctrl+C"] != 1 {
		t.Fatalf("repeat or modifier mismatch: %+v", k)
	}
}
