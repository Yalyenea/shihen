//go:build darwin && !ios

package collector

import (
	"bytes"
	"strings"
	"sync"
	"unsafe"
)

type processIdentity struct {
	appID, appName    string
	processName       string
	bundle, container string
	parent            int32
}

var bundleCF struct {
	fileURL func(uintptr, *byte, int64, bool) uintptr
	info    func(uintptr) uintptr
	get     func(uintptr, uintptr) uintptr
	key     uintptr
}
var hasBundleInfo = sync.OnceValue(func() bool {
	if !bind(coreFoundation(), map[string]any{
		"CFURLCreateFromFileSystemRepresentation": &bundleCF.fileURL,
		"CFBundleCopyInfoDictionaryForURL":        &bundleCF.info,
		"CFDictionaryGetValue":                    &bundleCF.get,
	}) {
		return false
	}
	bundleCF.key = cfString("CFBundleIdentifier")
	return bundleCF.key != 0
})

func bundleIdentifier(path string) string {
	if path == "" || !hasBundleInfo() {
		return ""
	}
	url := bundleCF.fileURL(0, unsafe.StringData(path), int64(len(path)), true)
	if url == 0 {
		return ""
	}
	defer cf.release(url)
	info := bundleCF.info(url)
	if info == 0 {
		return ""
	}
	defer cf.release(info)
	return text(bundleCF.get(info, bundleCF.key))
}

// proc_bsdshortinfo in <sys/proc_info.h>.
type shortBSDInfo struct {
	pid, parent int32
	_           [2]uint32
	comm        [16]byte
	_           [8]uint32
}

func shortProcessInfo(pid int32) shortBSDInfo {
	var info shortBSDInfo
	const size = int32(unsafe.Sizeof(info))
	if libproc.pidInfo(pid, 13, 0, unsafe.Pointer(&info), size) != size || info.pid != pid {
		return shortBSDInfo{}
	}
	return info
}

func resolveAppIdentity(pid int32, fallback string, bundles map[string]string) processIdentity {
	bsd := shortProcessInfo(pid)
	p := processIdentity{parent: bsd.parent}
	var buf [procPidPathMaxSize]byte
	if n := libproc.pidPath(pid, &buf[0], uint32(len(buf))); n > 0 {
		path := string(buf[:n])
		p.appID, p.appName = appIdentityFromPath(path, fallback)
		p.processName = processExecutableName(path, string(bytes.TrimRight(bsd.comm[:], "\x00")))
		if bundle, ok := strings.CutPrefix(p.appID, "app:"); ok {
			var found bool
			p.bundle, found = bundles[bundle]
			if !found {
				p.bundle = bundleIdentifier(bundle)
				bundles[bundle] = p.bundle
			}
			if _, rest, ok := strings.Cut(bundle, "/Library/Application Support/"); ok {
				p.container, _, _ = strings.Cut(rest, "/")
			}
		}
		return p
	}
	if n := libproc.procName(pid, &buf[0], uint32(len(buf))); n > 0 {
		fallback = string(buf[:n])
	}
	p.appID, p.appName = appIdentityFromPath("", fallback)
	p.processName = p.appName
	return p
}

// Never attach arbitrary subprocesses (for example, a terminal's shell) by
// parentage alone. A separately packaged helper also needs bundle evidence.
func processOwner(p pidState, live map[int32]pidState, owner map[string]processIdentity) processIdentity {
	// Each parent must have a strictly shorter bundle namespace.
	for p.bundle != "" && p.parent > 1 {
		parent, ok := live[p.parent]
		if !ok || parent.bundle == "" || parent.startAbstime == 0 || parent.startAbstime > p.startAbstime || !strings.HasPrefix(p.bundle, parent.bundle+".") {
			break
		}
		p = parent
	}
	// Background services may be launched by launchd. Only accept a unique
	// live application matching both the data container and bundle namespace.
	if p.container != "" && strings.HasPrefix(p.bundle, p.container+".") {
		if host := owner[p.container]; host.appID != "" {
			return host
		}
	}
	return p.processIdentity
}
