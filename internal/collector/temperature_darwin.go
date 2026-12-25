package collector

import (
	"encoding/binary"
	"math"
	"strings"
	"sync"

	"shihen/internal/domain"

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

// SMC assignments vary by generation, even for the same four-character
// key. Sensor reference: github.com/exelban/stats, Modules/Sensors/values.swift.
var temperatureKeys = sync.OnceValue(func() [3][]string {
	brand, _ := unix.Sysctl("machdep.cpu.brand_string")
	var cpu, gpu string
	switch {
	case strings.HasPrefix(brand, "Apple M1"):
		cpu = "Tp09 Tp0T Tp01 Tp05 Tp0D Tp0H Tp0L Tp0P Tp0X Tp0b"
		gpu = "Tg05 Tg0D Tg0L Tg0T"
	case strings.HasPrefix(brand, "Apple M2"):
		cpu = "Tp1h Tp1t Tp1p Tp1l Tp01 Tp05 Tp09 Tp0D Tp0X Tp0b Tp0f Tp0j"
		gpu = "Tg0f Tg0j"
	case strings.HasPrefix(brand, "Apple M3"):
		cpu = "Te05 Te0L Te0P Te0S Tf04 Tf09 Tf0A Tf0B Tf0D Tf0E Tf44 Tf49 Tf4A Tf4B Tf4D Tf4E"
		gpu = "Tf14 Tf18 Tf19 Tf1A Tf24 Tf28 Tf29 Tf2A"
	case strings.HasPrefix(brand, "Apple M4"):
		cpu = "Te05 Te0S Te09 Te0H Tp01 Tp05 Tp09 Tp0D Tp0V Tp0Y Tp0b Tp0e"
		gpu = "Tg0K Tg0L Tg0d Tg0e Tg0j Tg0k"
		if brand == "Apple M4" {
			gpu += " Tg0G Tg0H"
		} else {
			gpu += " Tg1U Tg1k"
		}
	case strings.HasPrefix(brand, "Apple M5"):
		cpu = "Tp00 Tp04 Tp08 Tp0C Tp0G Tp0K Tp0O Tp0R Tp0U Tp0X Tp0a Tp0d Tp0g Tp0j Tp0m Tp0p Tp0u Tp0y"
		gpu = "Tg0U Tg0X Tg0d Tg0g Tg0j Tg1Y Tg1c Tg1g"
	case strings.Contains(brand, "Intel"):
		cpu, gpu = "TC0D TC0E TC0F TC0P", "TG0D"
	}
	// iSMC identifies Tm0B as Memory B on the base M3, M4 and M5.
	var memory []string
	switch brand {
	case "Apple M3", "Apple M4", "Apple M5":
		memory = []string{"Tm0B"}
	}
	return [3][]string{strings.Fields(cpu), strings.Fields(gpu), memory}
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
