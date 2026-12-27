package ui

import (
	"context"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"time"

	"shihen/internal/locales"
	"shihen/internal/remote"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func desktopAddresses() {
	c := ui.Current()
	hidden := c.WindowHidden()
	entries := ui.NewSignalFunc([]remote.Address(nil), slices.Equal[[]remote.Address])
	ui.Show(func() bool { return !hidden.Get() }, func() {
		ctx, cancel := context.WithCancel(context.Background())
		ui.OnCleanup(cancel)
		go func() {
			ticker := time.NewTicker(5 * time.Second)
			defer ticker.Stop()
			for ctx.Err() == nil {
				addresses := remote.InterfaceAddresses()
				c.Post(func() {
					if ctx.Err() == nil {
						entries.Set(addresses)
					}
				})
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	})
	ui.Dynamic(func() { addressList(remote.NetworkDetails{Addresses: entries.Get()}, false) })
}

func addressList(n remote.NetworkDetails, phone bool) {
	if len(n.Addresses) == 0 && n.Gateway == "" && n.DNS == "" {
		return
	}
	size := float32(13)
	if phone {
		size = 15
	}
	ui.Column().Style(s.Width(s.Fill), s.Gap(13)).Children(func() {
		ui.Text(locales.NetworkAddresses()).Style(stSecTitle, s.FontSize(size+2))
		entry := func(label, value string) {
			if value == "" {
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(10)).Children(func() {
				ui.Text(label).Style(s.Width(96), s.FontSize(size), s.TextColor(colMuted))
				ui.Text(value).Style(s.MinWidth(0), s.Grow(1), s.FontSize(size), s.TextColor(colInk)).Selectable()
			})
		}
		for _, addr := range n.Addresses {
			ip, err := netip.ParseAddr(addr.IP)
			if err != nil || !ip.IsGlobalUnicast() {
				continue
			}
			name := addr.Name
			if addr.IsTailscale() {
				name = "Tailscale"
			}
			raw := ip.String()
			if addr.Prefix > 0 && addr.Prefix != ip.BitLen() {
				raw = fmt.Sprintf("%s/%d", raw, addr.Prefix)
			}
			entry(name, raw)
		}
		entry(locales.NetworkGateway(), n.Gateway)
		entry("DNS", strings.ReplaceAll(n.DNS, ", ", "\n"))
	})
}

func (a *mobileDevices) network(current func() remote.Row) {
	if current().ID == remote.LocalID {
		network := ui.NewMemoFunc(func() remote.NetworkDetails {
			a.view.Get()
			return a.monitor.PhoneNetwork()
		}, func(x, y remote.NetworkDetails) bool {
			return x.Gateway == y.Gateway && x.DNS == y.DNS && slices.Equal(x.Addresses, y.Addresses)
		})
		ui.Dynamic(func() { addressList(network.Get(), true) })
	} else if r := current(); r.Direct {
		addressList(remote.NetworkDetails{Addresses: []remote.Address{{Name: deviceName(r), IP: r.Address}}}, true)
	}
	ui.Show(func() bool {
		p := current().Latest()
		return p != nil && (p.RxBPS != nil || p.TxBPS != nil)
	}, func() {
		snap := phoneSnapshot(current)
		phoneRates(snap, locales.Throughput(), locales.Download(), locales.Upload(), netDown, netUp, true)
	})
}
