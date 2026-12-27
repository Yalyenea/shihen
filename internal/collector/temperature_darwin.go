package collector

import (
	"encoding/binary"
	"math"
	"sync"

	"shihen/internal/domain"
	"shihen/internal/sensors"

	"golang.org/x/sys/unix"
)

// AppleSMC's read-only key request (SMCKeyData_t). The version and
// power-limit fields precede the key metadata and aren't used for reads.
type smcRequest struct {
	key                          uint32
	_                            [24]byte
	size, format                 uint32
	_                            [4]byte
	result, status, command, pad byte
	index                        uint32
	data                         [32]byte
}

var smc struct {
	match   func(string) uintptr
	service func(uint32, uintptr) uint32
	release func(uint32) int32
	task    func() uint32
	open    func(uint32, uint32, uint32, *uint32) int32
	close   func(uint32) int32
	call    func(uint32, uint32, *smcRequest, uintptr, *smcRequest, *uintptr) int32
}

var smcReady = sync.OnceValue(func() bool {
	return bind(framework("IOKit"), map[string]any{
		"IOServiceMatching": &smc.match, "IOServiceGetMatchingService": &smc.service,
		"IOObjectRelease": &smc.release, "mach_task_self": &smc.task,
		"IOServiceOpen": &smc.open, "IOServiceClose": &smc.close, "IOConnectCallStructMethod": &smc.call,
	})
})

var temperatureKeys = sync.OnceValue(func() [3][]string {
	brand, _ := unix.Sysctl("machdep.cpu.brand_string")
	return sensors.SMC(brand)
})

func smcTemperature(conn uint32, key string) float64 {
	in := smcRequest{key: binary.BigEndian.Uint32([]byte(key)), command: 9}
	var out smcRequest
	read := func() bool {
		size := uintptr(80)
		return smc.call(conn, 2, &in, 80, &out, &size) == 0 && size == 80 && out.result == 0
	}
	if !read() {
		return 0
	}
	in.command, in.size = 5, out.size
	format := out.format
	if !read() {
		return 0
	}
	switch format {
	case 0x666c7420: // flt
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(out.data[:])))
	case 0x73703738: // sp78
		return float64(int16(binary.BigEndian.Uint16(out.data[:]))) / 256
	}
	return 0
}

func Temperatures(off domain.ResourceMask) (t domain.Temperatures) {
	if !smcReady() {
		return
	}
	service := smc.service(0, smc.match("AppleSMC"))
	if service == 0 {
		return
	}
	defer smc.release(service)
	var conn uint32
	if smc.open(service, smc.task(), 0, &conn) != 0 {
		return
	}
	defer smc.close(conn)
	for i, keys := range temperatureKeys() {
		kind := [...]domain.ResourceMask{domain.CPU, domain.GPU, domain.Memory}[i]
		if off&(domain.Thermal|kind) != 0 {
			continue
		}
		for _, key := range keys {
			recordTemperature(&t, kind, off, smcTemperature(conn, key))
			if kind == domain.Memory && t.Memory > 0 {
				t.MemorySensor = key
			}
		}
	}
	return
}
