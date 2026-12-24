package billing

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"

	"shihen/internal/domain"
)

func TestValidEndpoint(t *testing.T) {
	for _, s := range []string{
		"https://gateway.example/user/balance",
		"https://api.example.com:8443/api/usage/token/",
		"https://proxy.example/v2/user/balance/",
		"https://api2.example/balance",
	} {
		if !ValidEndpoint(s) {
			t.Errorf("rejected %s", s)
		}
	}
	for _, s := range []string{
		"http://gateway.example/user/balance",
		"https://localhost/balance", "https://localtest/balance", "https://host.local/balance", "https://host.localhost/balance",
		"https://metadata.google.internal/balance", "https://127.0.0.1/balance", "https://127.1/balance", "https://8.8.8.8/balance", "https://[::1]/balance",
		"https://example.com:0/balance", "https://example.com:65536/balance", "https://example.com:/balance", "https://example.com./balance",
		"https://user:password@example.com/balance", "https://user@example.com/balance",
		"https://api.example/balance?token=example", "https://api.example/balance#", "https://api.example/balance?",
		"https://api.example/sk-example/balance", "https://api.example/secret%2fpath/balance",
		"https://api.example/v1", "https://api.example/v1/chat/completions", "https://api.example/../balance", "https://api.example//balance",
	} {
		if ValidEndpoint(s) {
			t.Errorf("accepted %s", s)
		}
	}
}

func TestCustomPublicAddresses(t *testing.T) {
	for _, ip := range []string{"::ffff:10.1.2.3", "0.0.0.0", "127.0.0.1", "169.254.169.254", "100.100.100.200", "168.63.129.16", "192.168.0.1", "198.18.1.2", "::1", "fe80::1", "fd00:ec2::254", "64:ff9b::7f00:1", "2002:7f00:0001::1", "2001:db8::1"} {
		if publicAddress(netip.MustParseAddr(ip)) {
			t.Error(ip)
		}
	}
	for _, ip := range []string{"8.8.8.8", "2606:4700:4700::1111"} {
		if !publicAddress(netip.MustParseAddr(ip)) {
			t.Error(ip)
		}
	}
}

func TestCustomDialPinsDNS(t *testing.T) {
	var lookups, dials int
	d := publicDialer{
		lookup: func(_ context.Context, network, name string) ([]netip.Addr, error) {
			lookups++
			if network != "ip" || name != "host.example." {
				t.Fatal("not a fully qualified lookup")
			}
			ips := []netip.Addr{netip.MustParseAddr("8.8.8.8")}
			if lookups > 1 {
				ips = append(ips, netip.MustParseAddr("127.0.0.1"))
			}
			return ips, nil
		},
		dial: func(_ context.Context, network, address string) (net.Conn, error) {
			dials++
			if address != "8.8.8.8:8443" || network != "tcp" {
				t.Fatal("socket did not use pinned address")
			}
			return nil, errors.New("test dial")
		},
	}
	if _, err := d.connect(t.Context(), "tcp", "host.example:8443"); err != domain.ErrAccountNetwork || dials != 1 || lookups != 1 {
		t.Fatal(err, dials, lookups)
	}
	if _, err := d.connect(t.Context(), "tcp", "host.example:8443"); err != domain.ErrAccountInvalid || dials != 1 || lookups != 2 {
		t.Fatal(err, dials, lookups)
	}
}

func TestCustomNoRedirects(t *testing.T) {
	c := newCustomClient(token)
	tr := c.http.Transport.(*http.Transport)
	if tr.Proxy != nil || tr.DialContext == nil || !tr.DisableKeepAlives {
		t.Fatal("unprotected transport")
	}
	count := 0
	c.http.Transport = mockTransport(func(req *http.Request) (*http.Response, error) {
		count++
		r, _ := response(307, "")
		r.Header.Set("Location", "https://other.example/user/balance")
		return r, nil
	})
	if _, err := c.readCustom(t.Context(), "https://provider.example/balance"); err != domain.ErrAccountResponse || count != 1 {
		t.Fatal(err, count)
	}
}

func TestCustomMetrics(t *testing.T) {
	const deepSeek = "https://provider.example/user/balance"
	const newAPI = "https://provider.example/api/usage/token/"
	query := func(endpoint, body string) (domain.APIReport, error) {
		c := newCustomClient(token)
		c.http.Transport = mockTransport(func(req *http.Request) (*http.Response, error) {
			if req.Header.Get("Authorization") != "Bearer "+token || req.URL.String() != endpoint || req.Method != "GET" {
				t.Fatal("unexpected request")
			}
			return response(200, body)
		})
		return c.readCustom(t.Context(), endpoint)
	}
	r, err := query(deepSeek, `{"balance_infos":[{"currency":"CNY","total_balance":"0.12"}]}`)
	if err != nil || len(r.Balances) != 1 || r.Balances[0].TotalMicros != 120000 || r.Balances[0].Currency != "CNY" {
		t.Fatal(r, err)
	}
	r, err = query(newAPI, `{"code":true,"data":{"object":"token_usage","total_granted":200,"total_used":50,"total_available":150,"unlimited_quota":false}}`)
	if err != nil || len(r.Balances) != 0 || len(r.Windows) != 1 || r.Windows[0].Unit != "credits" || *r.Windows[0].Used != 50 || *r.Windows[0].Remaining != 150 || *r.Windows[0].Limit != 200 {
		t.Fatal(r, err)
	}
	r, err = query(newAPI, `{"code":true,"data":{"object":"token_usage","total_granted":0,"total_used":50,"total_available":0,"unlimited_quota":true}}`)
	if err != nil || len(r.Windows) != 1 || r.Windows[0].Remaining != nil || r.Windows[0].Limit != nil || *r.Windows[0].Used != 50 {
		t.Fatal(r, err)
	}
	if _, err = query(newAPI, `{"code":true,"data":{"object":"token_usage","total_used":1,"unlimited_quota":false}}`); err != domain.ErrAccountResponse {
		t.Fatal("expected rejection for incomplete quota", err)
	}
	if _, err = query(deepSeek, `{"balance":"12.34"}`); err != domain.ErrAccountResponse {
		t.Fatal("expected rejection for unknown currency", err)
	}
}
