// Package sensors keeps component assignments consistent on local and SSH hosts.
package sensors

import "strings"

type AppleKeys struct {
	CPU, GPU, Memory, BaseGPU, OtherGPU string
}

// AppleSMC can reuse the same key for different sensors in different generations.
// CPU/GPU assignments follow Stats. iSMC identifies Tm0B as Memory B only
// on the base M3, M4 and M5.
var Apple = map[string]AppleKeys{
	"Apple M1": {CPU: "Tp09 Tp0T Tp01 Tp05 Tp0D Tp0H Tp0L Tp0P Tp0X Tp0b", GPU: "Tg05 Tg0D Tg0L Tg0T"},
	"Apple M2": {CPU: "Tp1h Tp1t Tp1p Tp1l Tp01 Tp05 Tp09 Tp0D Tp0X Tp0b Tp0f Tp0j", GPU: "Tg0f Tg0j"},
	"Apple M3": {CPU: "Te05 Te0L Te0P Te0S Tf04 Tf09 Tf0A Tf0B Tf0D Tf0E Tf44 Tf49 Tf4A Tf4B Tf4D Tf4E", GPU: "Tf14 Tf18 Tf19 Tf1A Tf24 Tf28 Tf29 Tf2A", Memory: "Tm0B"},
	"Apple M4": {CPU: "Te05 Te0S Te09 Te0H Tp01 Tp05 Tp09 Tp0D Tp0V Tp0Y Tp0b Tp0e", GPU: "Tg0K Tg0L Tg0d Tg0e Tg0j Tg0k", BaseGPU: "Tg0G Tg0H", OtherGPU: "Tg1U Tg1k", Memory: "Tm0B"},
	"Apple M5": {CPU: "Tp00 Tp04 Tp08 Tp0C Tp0G Tp0K Tp0O Tp0R Tp0U Tp0X Tp0a Tp0d Tp0g Tp0j Tp0m Tp0p Tp0u Tp0y", GPU: "Tg0U Tg0X Tg0d Tg0g Tg0j Tg1Y Tg1c Tg1g", Memory: "Tm0B"},
	"Intel":    {CPU: "TC0D TC0E TC0F TC0P", GPU: "TG0D"},
}

func SMC(brand string) [3][]string {
	for model, keys := range Apple {
		if brand == model {
			keys.GPU += " " + keys.BaseGPU
		} else if strings.HasPrefix(brand, model+" ") || model == "Intel" && strings.Contains(brand, model) {
			keys.GPU += " " + keys.OtherGPU
			keys.Memory = ""
		} else {
			continue
		}
		return [3][]string{strings.Fields(keys.CPU), strings.Fields(keys.GPU), strings.Fields(keys.Memory)}
	}
	return [3][]string{}
}

var HWMon = map[string]string{
	"jc42": "Memory", "spd5118": "Memory",
	"coretemp": "CPU", "k10temp": "CPU", "zenpower": "CPU", "cpu_thermal": "CPU", "x86_pkg_temp": "CPU",
	"amdgpu": "GPU", "nouveau": "GPU", "i915": "GPU", "xe": "GPU", "nvidia": "GPU", "gpu_thermal": "GPU",
}
