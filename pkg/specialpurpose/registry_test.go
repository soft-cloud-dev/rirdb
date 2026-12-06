package specialpurpose

import (
	"net/netip"
	"testing"
)

func TestAC008_SpecialPurposeAndMulticastLookup(t *testing.T) {
	policy := DefaultShortCircuitPolicy()

	cases := []struct {
		ip               string
		wantAddrType     AddressType
		wantCat          Category
		wantPrefix       string
		wantGlobal       bool
		wantShortCircuit bool
	}{
		// Documentation ranges (non-globally-reachable -> short-circuit)
		{"192.0.2.10", AddressSpecialPurpose, CategoryDocumentation, "192.0.2.0/24", false, true},
		{"198.51.100.42", AddressSpecialPurpose, CategoryDocumentation, "198.51.100.0/24", false, true},
		{"203.0.113.1", AddressSpecialPurpose, CategoryDocumentation, "203.0.113.0/24", false, true},
		{"2001:db8::1", AddressSpecialPurpose, CategoryDocumentation, "2001:db8::/32", false, true},
		{"3fff:0fff::1", AddressSpecialPurpose, CategoryDocumentation, "3fff::/20", false, true},
		{"3fff:1000::1", AddressUnicast, "", "", false, false},
		// Private, CGNAT, Loopback, ULA, Link-Local
		{"10.1.2.3", AddressSpecialPurpose, CategoryPrivateUse, "10.0.0.0/8", false, true},
		{"100.64.0.1", AddressSpecialPurpose, CategorySharedAddressSpace, "100.64.0.0/10", false, true},
		{"127.0.0.1", AddressSpecialPurpose, CategoryLoopback, "127.0.0.0/8", false, true},
		{"::1", AddressSpecialPurpose, CategoryLoopback, "::1/128", false, true},
		{"fc00::1", AddressSpecialPurpose, CategoryUniqueLocal, "fc00::/7", false, true},
		{"fe80::1", AddressSpecialPurpose, CategoryLinkLocal, "fe80::/10", false, true},
		// Multicast separated from SPECIAL_PURPOSE (A-05)
		{"224.0.0.1", AddressMulticast, CategoryMulticast, "224.0.0.0/4", false, true},
		{"ff02::1", AddressMulticast, CategoryMulticast, "ff00::/8", false, true},
		// Globally reachable special-purpose (A-05: NOT assumed unroutable under default policy)
		{"192.31.196.1", AddressSpecialPurpose, CategoryAS112, "192.31.196.0/24", true, false},
		{"2001:0:4136:e378::1", AddressSpecialPurpose, CategoryTeredo, "2001::/32", true, false},
		// Longest-prefix specificity within 192.0.0.0/24
		{"192.0.0.170", AddressSpecialPurpose, CategoryTranslation, "192.0.0.170/32", false, true},
		// IPv4-mapped IPv6
		{"::ffff:192.0.2.10", AddressSpecialPurpose, CategoryIPv4Mapped, "::ffff:0.0.0.0/96", false, true},
		// Ordinary globally routable unicast IPs
		{"8.8.8.8", AddressUnicast, "", "", false, false},
		{"2606:4700:4700::1111", AddressUnicast, "", "", false, false},
	}

	for _, tc := range cases {
		addr := netip.MustParseAddr(tc.ip)
		insp := Inspect(addr)
		if insp.AddressType != tc.wantAddrType {
			t.Errorf("Inspect(%s): AddressType=%s, want %s", tc.ip, insp.AddressType, tc.wantAddrType)
			continue
		}
		if policy.ShouldShortCircuit(insp) != tc.wantShortCircuit {
			t.Errorf("Inspect(%s): ShouldShortCircuit=%v, want %v", tc.ip, policy.ShouldShortCircuit(insp), tc.wantShortCircuit)
		}
		if tc.wantAddrType == AddressUnicast {
			if insp.Entry != nil {
				t.Errorf("Inspect(%s): expected nil Entry for UNICAST", tc.ip)
			}
			continue
		}
		if insp.Entry == nil {
			t.Errorf("Inspect(%s): expected non-nil Entry", tc.ip)
			continue
		}
		if insp.Entry.Category != tc.wantCat || insp.Entry.Prefix.String() != tc.wantPrefix || insp.Entry.GloballyReachable != tc.wantGlobal {
			t.Errorf("Inspect(%s): got (%s, %s, global=%v), want (%s, %s, global=%v)",
				tc.ip, insp.Entry.Category, insp.Entry.Prefix, insp.Entry.GloballyReachable,
				tc.wantCat, tc.wantPrefix, tc.wantGlobal)
		}
	}
}
