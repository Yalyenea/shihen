package remote

import (
	"context"
	"strings"

	"github.com/yusufpapurcu/wmi"
)

func platformInfo(_ context.Context, v *DeviceInfo) {
	var systems []struct{ Model string }
	if wmi.Query("SELECT Model FROM Win32_ComputerSystem", &systems) == nil && len(systems) > 0 {
		v.Model = systems[0].Model
	}
	var cards []struct{ Name string }
	if wmi.Query("SELECT Name FROM Win32_VideoController", &cards) == nil {
		var names []string
		for _, card := range cards {
			names = append(names, card.Name)
		}
		v.GPU = strings.Join(names, " · ")
	}
}
