//go:build darwin && !ios

package collector

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var poolClass = sync.OnceValue(func() objc.Class {
	if framework("Foundation") == 0 {
		return 0
	}
	return objc.GetClass("NSAutoreleasePool")
})

func withAutoreleasePool(fn func()) {
	// Cocoa keeps a separate pool stack on each thread. Drain before unlocking.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objc.ID(poolClass()).Send(objc.RegisterName("new"))
	defer pool.Send(objc.RegisterName("drain"))
	fn()
}

func framework(name string) uintptr {
	lib, _ := purego.Dlopen("/System/Library/Frameworks/"+name+".framework/"+name, purego.RTLD_LAZY|purego.RTLD_LOCAL)
	return lib
}

func bind(lib uintptr, functions map[string]any) bool {
	if lib == 0 {
		return false
	}
	for name, fn := range functions {
		addr, err := purego.Dlsym(lib, name)
		if err != nil {
			return false
		}
		purego.RegisterFunc(fn, addr)
	}
	return true
}

var cf struct {
	release  func(uintptr)
	create   func(uintptr, string, uint32) uintptr
	get      func(uintptr, *byte, int64, uint32) bool
	typeID   func(uintptr) uintptr
	stringID func() uintptr
}
var coreFoundation = sync.OnceValue(func() uintptr {
	lib := framework("CoreFoundation")
	if !bind(lib, map[string]any{"CFRelease": &cf.release, "CFStringCreateWithCString": &cf.create, "CFStringGetCString": &cf.get, "CFGetTypeID": &cf.typeID, "CFStringGetTypeID": &cf.stringID}) {
		return 0
	}
	return lib
})

const utf8Encoding = 0x08000100

func cfString(s string) uintptr { return cf.create(0, s, utf8Encoding) }
func text(v uintptr) string {
	var buf [4096]byte
	return readText(v, buf[:])
}

func readText(v uintptr, b []byte) string {
	if v == 0 || cf.typeID(v) != cf.stringID() {
		return ""
	}
	if cf.get(v, &b[0], int64(len(b)), utf8Encoding) {
		for n := range b {
			if b[n] == 0 {
				return string(b[:n])
			}
		}
	}
	return ""
}
