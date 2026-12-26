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
	IP        string
	Tailscale bool
}

// The shared address range is also used by ISPs. A physical port with
// a 100.64/10 address must not be presented as a Tailscale tunnel.
func Addresses() []Address {
	var list []Address
	interfaces, _ := net.Interfaces()
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			p, err := netip.ParsePrefix(a.String())
			if err != nil || !private(p.Addr()) {
				continue
			}
			tunnel := strings.HasPrefix(strings.ToLower(iface.Name), "tailscale") || strings.HasPrefix(iface.Name, "utun")
			list = append(list, Address{p.Addr().String(), tunnel && tailnet.Contains(p.Addr())})
		}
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
	Seed, Cert []byte
	Token      string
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
	return identity{Seed: key.Seed(), Cert: cert, Token: rand.Text()}, nil
}

func (id identity) link(address string) string {
	return prefix + address + "#" + base64.RawURLEncoding.EncodeToString(id.Cert) + "." + id.Token
}

type invitation struct {
	address, token string
	cert           *x509.Certificate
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

func serve(l net.Listener, id identity, latest latestFunc) *http.Server {
	key := ed25519.NewKeyFromSeed(id.Seed)
	cfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{id.Cert}, PrivateKey: key}}}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/v1/system" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+id.Token)) != 1 {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		p, off := latest()
		age := time.Since(time.UnixMilli(p.AtMS))
		v := localSample(p, off)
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

func (inv invitation) stream(ctx context.Context, refresh domain.RefreshSeconds, emit receive) error {
	roots := x509.NewCertPool()
	roots.AddCert(inv.cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS13}, MaxResponseHeaderBytes: 8192}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+net.JoinHostPort(inv.address, sharePort)+"/v1/system", nil)
	if err != nil {
		return ErrPair
	}
	req.Header.Set("Authorization", "Bearer "+inv.token)
	tick := time.NewTicker(refresh.Duration())
	defer tick.Stop()
	for {
		res, err := client.Do(req)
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
