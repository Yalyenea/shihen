package collector

import (
	"context"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"shihen/internal/domain"
)

var (
	keyUser32          = windows.NewLazySystemDLL("user32.dll")
	keyCreateWindow    = keyUser32.NewProc("CreateWindowExW")
	keyDestroyWindow   = keyUser32.NewProc("DestroyWindow")
	keyRegisterInput   = keyUser32.NewProc("RegisterRawInputDevices")
	keyGetInput        = keyUser32.NewProc("GetRawInputData")
	keyGetMessage      = keyUser32.NewProc("GetMessageW")
	keyDispatchMessage = keyUser32.NewProc("DispatchMessageW")
	keySetTimer        = keyUser32.NewProc("SetTimer")
)

// Mirror MSG and RAWINPUT. Only the physical position and make/break flags
// participate in the histogram. Never translate layout, characters or text.
type keyMessage struct {
	_    uintptr
	id   uint32
	_    uintptr
	data uintptr
	_    [4]uint32
}

type keyPacket struct {
	header struct {
		kind uint32
		_    uint32
		_    [2]uintptr
	}
	position uint16
	flags    uint16
	_        [20]byte
}

func (p *keyPacket) pressed() bool {
	const rimKeyboard, keyBreak = 1, 1
	return p.header.kind == rimKeyboard && p.flags&keyBreak == 0
}

func (c *windowsKeyCounter) addInput(input uintptr) error {
	const ridInput = 0x10000003
	var packet keyPacket
	size := uint32(unsafe.Sizeof(packet))
	n, _, err := keyGetInput.Call(input, ridInput, uintptr(unsafe.Pointer(&packet)), uintptr(unsafe.Pointer(&size)), unsafe.Sizeof(packet.header))
	if uint32(n) == ^uint32(0) {
		return err
	}
	if n >= unsafe.Sizeof(packet.header)+16 {
		c.tally(&packet)
	}
	return nil
}

func registerKeyCounter(hwnd uintptr) error {
	const inputSink, remove = 0x100, 1
	device := struct {
		page, usage uint16
		flags       uint32
		window      uintptr
	}{1, 6, inputSink, hwnd}
	if hwnd == 0 {
		device.flags = remove
	}
	if ok, _, err := keyRegisterInput.Call(uintptr(unsafe.Pointer(&device)), 1, unsafe.Sizeof(device)); ok == 0 {
		return err
	}
	return nil
}

type windowsKeyCounter struct {
	keyWindow
	last time.Time
	held [128]bool
}

// Enhanced positions share scan numbers with the numeric keypad and left
// modifiers. Normalize them before de-duplicating auto-repeat.
var extendedCells = [128]uint8{
	28: 96, 29: 97, 53: 98, 56: 100, 71: 102, 72: 103, 73: 104, 75: 105, 77: 106,
	79: 107, 80: 108, 81: 109, 82: 110, 83: 111, 91: 125, 92: 126,
}

func (c *windowsKeyCounter) tally(p *keyPacket) {
	if p.header.kind != 1 {
		return
	}
	cell := int(p.position)
	if cell >= len(c.held) || p.flags&4 != 0 {
		cell = 0
	} else if p.flags&2 != 0 {
		cell = int(extendedCells[cell])
	}
	if cell == 0 {
		if p.pressed() {
			c.current.Counts.Other++
		}
		return
	}
	if !p.pressed() {
		c.held[cell] = false
		return
	}
	if c.held[cell] {
		return
	}
	c.held[cell] = true
	bin := cell
	for i, pair := range pcModifiers {
		if c.held[pair[0]] || c.held[pair[1]] {
			bin |= 128 << i
		}
	}
	addPCBucket(&c.current, bin, 1)
}

func (c *windowsKeyCounter) sample(now time.Time, paused bool, input uintptr, emit func(domain.Event) error) error {
	if paused {
		if c.since == 0 {
			return nil
		}
		err := c.flush(time.UnixMilli(c.since), emit)
		*c = windowsKeyCounter{}
		return err
	}
	if c.last.IsZero() {
		c.last = now
	}
	c.advance(now.UnixMilli())
	if input != 0 {
		if err := c.addInput(input); err != nil {
			return err
		}
	}
	if now.Sub(c.last) >= time.Second || c.closed.ObservedMS != 0 {
		c.last = now
		return c.flush(now, emit)
	}
	return nil
}

func (d *desktop) runKeys(ctx context.Context, _ []domain.Cursor, emit func(domain.Event) error) error {
	// Own a separate message-only window. Never intercept MyGo's input or
	// change legacy keyboard delivery. Destruction also removes the timer.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const hwndMessage = ^uintptr(2)
	class, _ := windows.UTF16PtrFromString("STATIC")
	hwnd, _, err := keyCreateWindow.Call(0, uintptr(unsafe.Pointer(class)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		return err
	}
	defer keyDestroyWindow.Call(hwnd)
	// Bound cancellation latency even when no input arrives.
	if timer, _, err := keySetTimer.Call(hwnd, 1, 500, 0); timer == 0 {
		return err
	}
	if err := registerKeyCounter(hwnd); err != nil {
		return err
	}
	defer registerKeyCounter(0)
	if err := (health{}).report(emit, status("key_stats", "keyboard", domain.Active)); err != nil {
		return err
	}

	const wmInput = 0xff
	var counter windowsKeyCounter
	if err := counter.sample(time.Now(), d.paused.Load() != 0, 0, emit); err != nil {
		return err
	}
	var msg keyMessage
	for ctx.Err() == nil {
		ret, _, err := keyGetMessage.Call(uintptr(unsafe.Pointer(&msg)), hwnd, 0, 0)
		if int32(ret) == -1 {
			return err
		}
		if ret == 0 {
			return windows.ERROR_OPERATION_ABORTED
		}
		paused := d.paused.Load() != 0
		var input uintptr
		if msg.id == wmInput && !paused && ctx.Err() == nil {
			input = msg.data
		}
		sampleErr := counter.sample(time.Now(), paused, input, emit)
		// Let the native control release the input message, including on error.
		keyDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
		if sampleErr != nil {
			return sampleErr
		}
	}
	return counter.flush(time.Now(), emit)
}
