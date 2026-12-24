package billing

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"shihen/internal/domain"
)

var (
	publicHost  = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)
	balancePath = regexp.MustCompile(`^(/[a-zA-Z][a-zA-Z0-9._-]{0,23})*/(balance|api/usage/token)/?$`)
	secretPart  = regexp.MustCompile(`(?i)(^|[./])(sk[-_]|key[-_]|bearer|api[-_]?key)`)
)

// ValidEndpoint checks what can be persisted without making a network request.
// Only accept explicit balance or quota paths, never an inference base URL.
func ValidEndpoint(endpoint string) bool {
	if len(endpoint) > 512 || strings.ContainsAny(endpoint, "?#%") || secretPart.MatchString(endpoint) {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || !balancePath.MatchString(u.Path) || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return false
		}
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || !publicHost.MatchString(host) {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		switch label {
		case "metadata", "localhost", "localdomain", "local", "internal", "lan", "home", "arpa", "onion":
			return false
		}
	}
	return true
}

// IsGlobalUnicast includes private and special-use addresses. Be conservative
// about IPv6 translation/tunnel prefixes that can route to private IPv4.
var globalIPv6 = netip.MustParsePrefix("2000::/3")
var specialNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("168.63.129.16/32"), // Azure platform services
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" {
		return false
	}
	if ip.Is6() && !globalIPv6.Contains(ip) {
		return false
	}
	for _, p := range specialNetworks {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

type publicDialer struct {
	lookup func(context.Context, string, string) ([]netip.Addr, error)
	dial   func(context.Context, string, string) (net.Conn, error)
}

func (d publicDialer) connect(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, domain.ErrAccountInvalid
	}
	// Fully qualify the host to avoid resolving a local search-domain suffix.
	ips, err := d.lookup(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		return nil, domain.ErrAccountNetwork
	}
	for _, ip := range ips {
		if !publicAddress(ip) {
			return nil, domain.ErrAccountInvalid
		}
	}
	// Pin the validated IP, not the hostname, at connect time. TLS still
	// authenticates the original request hostname.
	for _, ip := range ips {
		conn, err := d.dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			return conn, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}
	return nil, domain.ErrAccountNetwork
}

func (c *client) custom(ctx context.Context, a domain.APIAccount, _ time.Time) (domain.APIReport, error) {
	if !ValidEndpoint(a.Endpoint) || strings.Contains(a.Endpoint, c.key) {
		return domain.APIReport{}, domain.ErrAccountInvalid
	}
	custom := newCustomClient(c.key)
	return custom.readCustom(ctx, a.Endpoint)
}

func newCustomClient(key string) *client {
	dialer := net.Dialer{Timeout: 8 * time.Second}
	d := publicDialer{lookup: net.DefaultResolver.LookupNetIP, dial: dialer.DialContext}
	// A dedicated transport does not inherit proxy settings or pooled sockets.
	return &client{key: key, http: http.Client{
		Transport:     &http.Transport{DialContext: d.connect, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

func (c *client) readCustom(ctx context.Context, endpoint string) (domain.APIReport, error) {
	if strings.HasSuffix(strings.TrimSuffix(endpoint, "/"), "/balance") {
		var reply deepSeekResponse
		if err := c.get(ctx, endpoint, &reply); err != nil {
			return domain.APIReport{}, err
		}
		return reply.report()
	}
	// New API /api/usage/token/ reports the key's raw quota units. Neither
	// currency nor a conversion factor is part of this response.
	var reply struct {
		Code bool `json:"code"`
		Data struct {
			Object    string `json:"object"`
			Used      *int64 `json:"total_used"`
			Granted   *int64 `json:"total_granted"`
			Available *int64 `json:"total_available"`
			Unlimited *bool  `json:"unlimited_quota"`
		} `json:"data"`
	}
	if err := c.get(ctx, endpoint, &reply); err != nil {
		return domain.APIReport{}, err
	}
	v := reply.Data
	if !reply.Code || v.Object != "token_usage" || v.Used == nil || *v.Used < 0 || v.Unlimited == nil {
		return domain.APIReport{}, domain.ErrAccountResponse
	}
	w := domain.APIWindow{Label: "API Key", Unit: "credits", Used: new(float64(*v.Used))}
	if !*v.Unlimited {
		if v.Granted == nil || v.Available == nil || *v.Granted < 0 {
			return domain.APIReport{}, domain.ErrAccountResponse
		}
		w.Limit = new(float64(*v.Granted))
		w.Remaining = new(float64(*v.Available))
	}
	return domain.APIReport{Windows: []domain.APIWindow{w}}, nil
}
