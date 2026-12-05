package providerhttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"time"
)

var blockedServicePrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),     // Link-local / AWS / GCP / Azure metadata
	netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud ECS metadata
	netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
	netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IMDSv2 IPv6
}

// AllowedServiceIP permits loopback and LAN auxiliary services (such as a local
// Qishui signer or loudness sidecar) while unconditionally blocking cloud
// metadata, link-local, unspecified, and multicast addresses.
func AllowedServiceIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() {
		return false
	}
	for _, prefix := range blockedServicePrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

// SafeServiceDialContext resolves once, validates every returned IP against
// AllowedServiceIP, and dials the verified IP directly to prevent DNS rebinding
// toward cloud metadata endpoints.
func SafeServiceDialContext(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, errors.New("could not resolve auxiliary service host")
	}
	for _, ip := range ips {
		if !AllowedServiceIP(ip) {
			return nil, errors.New("auxiliary service resolves to a restricted IP")
		}
	}
	dialer := &net.Dialer{Timeout: 4 * time.Second, KeepAlive: 30 * time.Second}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("failed to connect to auxiliary service")
}

// SafeServiceClient returns an HTTP client for auxiliary services (Qishui signer,
// loudness service) that blocks redirects, proxies, and cloud metadata IPs.
func SafeServiceClient(timeout time.Duration) *http.Client {
	transport := &http.Transport{
		DialContext:           SafeServiceDialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          16,
		MaxIdleConnsPerHost:   8,
		MaxConnsPerHost:       32,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: min(timeout, 15*time.Second),
		ExpectContinueTimeout: time.Second,
	}
	return &http.Client{
		Transport:     transport,
		Timeout:       timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
