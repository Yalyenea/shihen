package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"shihen/internal/domain"
)

const sharePort = "47729"
const prefix = "shihen://"

var tailnet = netip.MustParsePrefix("100.64.0.0/10")

func private(ip netip.Addr) bool { return ip.Is4() && (ip.IsPrivate() || tailnet.Contains(ip)) }

type Address struct {
	Name      string
	Prefix    int
	IP        string
	Tailscale bool
}

func (a Address) IsTailscale() bool {
	ip, err := netip.ParseAddr(a.IP)
	return err == nil && (a.Tailscale || a.Name == "VPN") && tailnet.Contains(ip)
}

// The shared address range is also used by ISPs. A physical port with
// a 100.64/10 address must not be presented as a Tailscale tunnel.
func Addresses() []Address { return shareAddresses(InterfaceAddresses()) }

// InterfaceAddresses is local-only. A peer gets the address selected by the
// user in its invitation, never the list of interfaces, gateways or DNS.
func InterfaceAddresses() []Address {
	var list []Address
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !p.Addr().IsGlobalUnicast() {
				continue
			}
			tunnel := strings.HasPrefix(strings.ToLower(iface.Name), "tailscale") || strings.HasPrefix(iface.Name, "utun")
			list = append(list, Address{Name: iface.Name, IP: p.Addr().String(), Prefix: p.Bits(), Tailscale: tunnel && tailnet.Contains(p.Addr())})
		}
	}
	return list
}

func shareAddresses(interfaces []Address) []Address {
	var list []Address
	for _, a := range interfaces {
		ip, err := netip.ParseAddr(a.IP)
		if err != nil || !private(ip) {
			continue
		}
		list = append(list, Address{IP: a.IP, Tailscale: a.IsTailscale()})
	}
	slices.SortFunc(list, func(a, b Address) int {
		if a.Tailscale != b.Tailscale {
			if a.Tailscale {
				return -1
			}
			return 1
		}
		return strings.Compare(a.IP, b.IP)
	})
	return slices.Compact(list)
}

func privateAddress(address string) bool {
	ip, _ := netip.ParseAddr(address)
	return private(ip)
}

type identity struct {
	Seed, Cert   []byte
	Token        string
	IncludeInfo  bool
	IncludeUsage bool
}

func newIdentity(address string) (identity, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return identity{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(now.UnixNano()), NotBefore: now.Add(-24 * time.Hour), NotAfter: now.AddDate(10, 0, 0),
		IPAddresses: []net.IP{net.ParseIP(address)}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	cert, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, pub, key)
	if err != nil {
		return identity{}, err
	}
	return identity{Seed: key.Seed(), Cert: cert, Token: rand.Text(), IncludeInfo: true}, nil
}

func (id identity) link(address string) string {
	return prefix + address + "#" + base64.RawURLEncoding.EncodeToString(id.Cert) + "." + id.Token
}

type invitation struct {
	address, token string
	cert           *x509.Certificate
}

// PairAddress identifies the endpoint for confirmation before saving a scanned link.
func PairAddress(link string) (string, error) {
	inv, err := parseLink(strings.TrimSpace(link))
	return inv.address, err
}

func parseLink(link string) (invitation, error) {
	raw, ok := strings.CutPrefix(link, prefix)
	host, data, _ := strings.Cut(raw, "#")
	der, token, _ := strings.Cut(data, ".")
	ip, err := netip.ParseAddr(host)
	if !ok || err != nil || !private(ip) || len(data) > 2048 || len(token) < 26 || len(token) > 64 || !sshName.MatchString(token) {
		return invitation{}, ErrPair
	}
	b, err := base64.RawURLEncoding.DecodeString(der)
	if err != nil {
		return invitation{}, ErrPair
	}
	cert, err := x509.ParseCertificate(b)
	if err != nil || cert.IsCA || cert.VerifyHostname(host) != nil {
		return invitation{}, ErrPair
	}
	return invitation{host, token, cert}, nil
}

type latestFunc func() (domain.SystemPoint, domain.ResourceMask)

func serve(l net.Listener, id identity, latest latestFunc, info func(domain.ResourceMask, bool) DeviceInfo, read UsageReader) *http.Server {
	key := ed25519.NewKeyFromSeed(id.Seed)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{id.Cert}, PrivateKey: key}}}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		usage := r.URL.Path == "/v1/usage" && id.IncludeUsage && read != nil
		if r.Method != "GET" || (r.URL.Path != "/v1/system" && !usage) || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+id.Token)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if usage {
			ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
			defer cancel()
			u, err := read(ctx)
			if errors.Is(err, ErrUsageUnavailable) {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			if err != nil || !u.valid() {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(u)
			return
		}
		p, off := latest()
		age := time.Since(time.UnixMilli(p.AtMS))
		v := localSample(p, off)
		// Shares created before device information was offered keep their original scope.
		if id.IncludeInfo && info != nil {
			v.Info = info(off, r.URL.Query().Get("temperatures") == "1")
		}
		if age < -5*time.Second || age > p.Refresh.MaxGap() || !v.valid() {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(v)
	})
	srv := &http.Server{Handler: handler, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go srv.Serve(tls.NewListener(l, cfg))
	return srv
}

func (inv invitation) client() *http.Client {
	roots := x509.NewCertPool()
	roots.AddCert(inv.cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}, MaxResponseHeaderBytes: 8192}
	return &http.Client{Transport: transport, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (inv invitation) stream(ctx context.Context, refresh domain.RefreshSeconds, emit receive, temperatures func() bool) error {
	client := inv.client()
	defer client.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+net.JoinHostPort(inv.address, sharePort)+"/v1/system", nil)
	if err != nil {
		return ErrPair
	}
	req.Header.Set("Authorization", "Bearer "+inv.token)
	tick := time.NewTicker(refresh.Duration())
	defer tick.Stop()
	for {
		query := req
		if temperatures() {
			query = req.Clone(ctx)
			query.URL.RawQuery = "temperatures=1"
		}
		res, err := client.Do(query)
		if err != nil {
			var certErr *tls.CertificateVerificationError
			if errors.As(err, &certErr) {
				return ErrPair
			}
			return ErrOffline
		}
		body, err := io.ReadAll(io.LimitReader(res.Body, 8192))
		res.Body.Close()
		if res.StatusCode == http.StatusForbidden {
			return ErrPair
		}
		if res.StatusCode == http.StatusNoContent {
			return ErrTimeout
		}
		var v sample
		if err != nil || res.StatusCode != http.StatusOK || len(body) >= 8192 || json.Unmarshal(body, &v) != nil || !v.valid() {
			return ErrProbe
		}
		if err = emit(v); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
