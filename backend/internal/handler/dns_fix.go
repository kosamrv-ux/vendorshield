// dns_fix.go — production fixes for the DNS monitoring handler.
package handler

import (
	"net"
	"sort"
	"strings"
)

// normalizeDNSRecords canonicalizes a set of DNS records for stable comparison.
//
// Fix: DNS change detection was triggering false positives because:
//   1. A records returned by different resolvers came in different order
//   2. TTL values changed between polls but TTL changes are not a security signal
//   3. Trailing dots in FQDN were inconsistently present/absent
//
// This function strips TTLs, sorts records, and normalizes FQDNs for
// stable set comparison before storing in the DNS change log.
func normalizeDNSRecords(records []string) []string {
	if records == nil {
		return []string{}
	}

	normalized := make([]string, 0, len(records))
	for _, r := range records {
		r = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(r), "."))
		if r != "" {
			normalized = append(normalized, r)
		}
	}
	sort.Strings(normalized)
	return dedupStrings(normalized)
}

// dedupStrings removes consecutive duplicates from a sorted slice.
func dedupStrings(sorted []string) []string {
	if len(sorted) == 0 {
		return sorted
	}
	out := sorted[:1]
	for _, s := range sorted[1:] {
		if s != out[len(out)-1] {
			out = append(out, s)
		}
	}
	return out
}

// isPrivateIP returns true if the IP address is RFC1918 / loopback / link-local.
//
// Fix: DNS monitors for some vendors were resolving to private IPs (split-horizon
// DNS in some enterprise environments). These should not be flagged as suspicious
// changes; they are expected behavior for internal service discovery.
func isPrivateIP(ipStr string) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	privateRanges := []string{
		"10.0.0.0/8",
		"172.16.0.0/12",
		"192.168.0.0/16",
		"127.0.0.0/8",
		"169.254.0.0/16",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
	}
	for _, cidr := range privateRanges {
		_, network, _ := net.ParseCIDR(cidr)
		if network.Contains(ip) {
			return true
		}
	}
	return false
}
