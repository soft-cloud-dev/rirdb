// Package specialpurpose implements IANA IPv4 and IPv6 Special-Purpose Address
// Registries (RFC 6890, RFC 8190, RFC 9637) and Multicast address space checks,
// cleanly separating address_type (UNICAST / MULTICAST / SPECIAL_PURPOSE) from
// routing reachability and network classification (A-05).
package specialpurpose

import "net/netip"

// AddressType identifies the fundamental IANA address space class (A-05).
type AddressType string

const (
	AddressUnicast        AddressType = "UNICAST"
	AddressMulticast      AddressType = "MULTICAST"
	AddressSpecialPurpose AddressType = "SPECIAL_PURPOSE"
)

// Category classifies the role of a special-purpose or multicast address block.
type Category string

const (
	CategoryUnspecified        Category = "UNSPECIFIED"
	CategoryPrivateUse         Category = "PRIVATE_USE"
	CategorySharedAddressSpace Category = "SHARED_ADDRESS_SPACE"
	CategoryLoopback           Category = "LOOPBACK"
	CategoryLinkLocal          Category = "LINK_LOCAL"
	CategoryDocumentation      Category = "DOCUMENTATION"
	CategoryBenchmarking       Category = "BENCHMARKING"
	CategoryMulticast          Category = "MULTICAST"
	CategoryReserved           Category = "RESERVED"
	CategoryBroadcast          Category = "LIMITED_BROADCAST"
	CategoryProtocolAssignment Category = "IETF_PROTOCOL_ASSIGNMENTS"
	CategoryDiscardOnly        Category = "DISCARD_ONLY"
	CategoryTranslation        Category = "IPV4_IPV6_TRANSLATION"
	CategoryIPv4Mapped         Category = "IPV4_MAPPED"
	CategoryUniqueLocal        Category = "UNIQUE_LOCAL"
	CategoryTeredo             Category = "TEREDO"
	Category6to4               Category = "6TO4"
	CategoryAS112              Category = "AS112"
	CategoryAMT                Category = "AMT"
	CategoryORCHID             Category = "ORCHID"
	CategorySegmentRouting     Category = "SEGMENT_ROUTING"
	CategoryDroneRemoteID      Category = "DRONE_REMOTE_ID"
)

// Entry describes one IANA Special-Purpose or Multicast registry block.
type Entry struct {
	Prefix            netip.Prefix
	AddressType       AddressType
	Category          Category
	Name              string
	RFC               string
	GloballyReachable bool
}

// ShortCircuitPolicy makes classification short-circuiting an explicit RIRDB
// policy rather than assuming all special-purpose ranges are unroutable (A-05).
type ShortCircuitPolicy struct {
	ShortCircuitMulticast        bool
	ShortCircuitNonGlobalSpecial bool
	ShortCircuitGlobalSpecial    bool
}

// DefaultShortCircuitPolicy short-circuits multicast and non-globally-reachable
// special-purpose ranges (e.g., RFC 1918, RFC 5737 documentation, RFC 6598,
// loopback) while allowing globally reachable special-purpose blocks (e.g.,
// AS112, AMT, Teredo) to be annotated with address_type=SPECIAL_PURPOSE without
// assuming they are unroutable.
func DefaultShortCircuitPolicy() ShortCircuitPolicy {
	return ShortCircuitPolicy{
		ShortCircuitMulticast:        true,
		ShortCircuitNonGlobalSpecial: true,
		ShortCircuitGlobalSpecial:    false,
	}
}

// ShouldShortCircuit evaluates whether an inspected address should bypass
// regular network classification under this policy.
func (p ShortCircuitPolicy) ShouldShortCircuit(res Inspection) bool {
	switch res.AddressType {
	case AddressMulticast:
		return p.ShortCircuitMulticast
	case AddressSpecialPurpose:
		if res.Entry != nil && res.Entry.GloballyReachable {
			return p.ShortCircuitGlobalSpecial
		}
		return p.ShortCircuitNonGlobalSpecial
	default:
		return false
	}
}

// Inspection is the result of checking an address against IANA multicast and
// special-purpose registries.
type Inspection struct {
	AddressType AddressType
	Entry       *Entry
}

var ipv4Entries = []Entry{
	{mustPrefix("0.0.0.0/8"), AddressSpecialPurpose, CategoryUnspecified, "This network", "RFC 791", false},
	{mustPrefix("0.0.0.0/32"), AddressSpecialPurpose, CategoryUnspecified, "This host on this network", "RFC 1122", false},
	{mustPrefix("10.0.0.0/8"), AddressSpecialPurpose, CategoryPrivateUse, "Private-Use", "RFC 1918", false},
	{mustPrefix("100.64.0.0/10"), AddressSpecialPurpose, CategorySharedAddressSpace, "Shared Address Space", "RFC 6598", false},
	{mustPrefix("127.0.0.0/8"), AddressSpecialPurpose, CategoryLoopback, "Loopback", "RFC 1122", false},
	{mustPrefix("169.254.0.0/16"), AddressSpecialPurpose, CategoryLinkLocal, "Link Local", "RFC 3927", false},
	{mustPrefix("172.16.0.0/12"), AddressSpecialPurpose, CategoryPrivateUse, "Private-Use", "RFC 1918", false},
	{mustPrefix("192.0.0.0/24"), AddressSpecialPurpose, CategoryProtocolAssignment, "IETF Protocol Assignments", "RFC 6890", false},
	{mustPrefix("192.0.0.8/32"), AddressSpecialPurpose, CategoryProtocolAssignment, "IPv4 dummy address", "RFC 7600", false},
	{mustPrefix("192.0.0.9/32"), AddressSpecialPurpose, CategoryProtocolAssignment, "Port Control Protocol Anycast", "RFC 7723", true},
	{mustPrefix("192.0.0.10/32"), AddressSpecialPurpose, CategoryProtocolAssignment, "Traversal Using Relays around NAT Anycast", "RFC 8155", true},
	{mustPrefix("192.0.0.170/32"), AddressSpecialPurpose, CategoryTranslation, "NAT64/DNS64 Discovery", "RFC 8880", false},
	{mustPrefix("192.0.0.171/32"), AddressSpecialPurpose, CategoryTranslation, "NAT64/DNS64 Discovery", "RFC 8880", false},
	{mustPrefix("192.0.2.0/24"), AddressSpecialPurpose, CategoryDocumentation, "Documentation (TEST-NET-1)", "RFC 5737", false},
	{mustPrefix("192.31.196.0/24"), AddressSpecialPurpose, CategoryAS112, "AS112-v4", "RFC 7535", true},
	{mustPrefix("192.52.193.0/24"), AddressSpecialPurpose, CategoryAMT, "AMT", "RFC 7450", true},
	{mustPrefix("192.88.99.0/24"), AddressSpecialPurpose, Category6to4, "Deprecated (6to4 Relay Anycast)", "RFC 7526", false},
	{mustPrefix("192.168.0.0/16"), AddressSpecialPurpose, CategoryPrivateUse, "Private-Use", "RFC 1918", false},
	{mustPrefix("192.175.48.0/24"), AddressSpecialPurpose, CategoryAS112, "Direct Delegation AS112 Service", "RFC 7534", true},
	{mustPrefix("198.18.0.0/15"), AddressSpecialPurpose, CategoryBenchmarking, "Benchmarking", "RFC 2544", false},
	{mustPrefix("198.51.100.0/24"), AddressSpecialPurpose, CategoryDocumentation, "Documentation (TEST-NET-2)", "RFC 5737", false},
	{mustPrefix("203.0.113.0/24"), AddressSpecialPurpose, CategoryDocumentation, "Documentation (TEST-NET-3)", "RFC 5737", false},
	{mustPrefix("224.0.0.0/4"), AddressMulticast, CategoryMulticast, "IPv4 Multicast Address Space", "RFC 5771", false},
	{mustPrefix("240.0.0.0/4"), AddressSpecialPurpose, CategoryReserved, "Reserved", "RFC 1112", false},
	{mustPrefix("255.255.255.255/32"), AddressSpecialPurpose, CategoryBroadcast, "Limited Broadcast", "RFC 919", false},
}

var ipv6Entries = []Entry{
	{mustPrefix("::/128"), AddressSpecialPurpose, CategoryUnspecified, "Unspecified Address", "RFC 4291", false},
	{mustPrefix("::1/128"), AddressSpecialPurpose, CategoryLoopback, "Loopback Address", "RFC 4291", false},
	{mustPrefix("::ffff:0:0/96"), AddressSpecialPurpose, CategoryIPv4Mapped, "IPv4-Mapped Address", "RFC 4291", false},
	{mustPrefix("64:ff9b::/96"), AddressSpecialPurpose, CategoryTranslation, "IPv4-IPv6 Translation", "RFC 6052", true},
	{mustPrefix("64:ff9b:1::/48"), AddressSpecialPurpose, CategoryTranslation, "IPv4-IPv6 Translation (Local-Use)", "RFC 8215", false},
	{mustPrefix("100::/64"), AddressSpecialPurpose, CategoryDiscardOnly, "Discard-Only Address Block", "RFC 6666", false},
	{mustPrefix("100:0:0:1::/64"), AddressSpecialPurpose, CategoryProtocolAssignment, "Dummy IPv6 Prefix", "RFC 9780", false},
	{mustPrefix("2001::/23"), AddressSpecialPurpose, CategoryProtocolAssignment, "IETF Protocol Assignments", "RFC 2928", false},
	{mustPrefix("2001::/32"), AddressSpecialPurpose, CategoryTeredo, "TEREDO", "RFC 4380", true},
	{mustPrefix("2001:1::1/128"), AddressSpecialPurpose, CategoryProtocolAssignment, "Port Control Protocol Anycast", "RFC 7723", true},
	{mustPrefix("2001:1::2/128"), AddressSpecialPurpose, CategoryProtocolAssignment, "Traversal Using Relays around NAT Anycast", "RFC 8155", true},
	{mustPrefix("2001:2::/48"), AddressSpecialPurpose, CategoryBenchmarking, "Benchmarking", "RFC 5180", false},
	{mustPrefix("2001:3::/32"), AddressSpecialPurpose, CategoryAMT, "AMT", "RFC 7450", true},
	{mustPrefix("2001:4:112::/48"), AddressSpecialPurpose, CategoryAS112, "AS112-v6", "RFC 7535", true},
	{mustPrefix("2001:10::/28"), AddressSpecialPurpose, CategoryORCHID, "Deprecated (ORCHID)", "RFC 4843", false},
	{mustPrefix("2001:20::/28"), AddressSpecialPurpose, CategoryORCHID, "ORCHIDv2", "RFC 7343", true},
	{mustPrefix("2001:30::/28"), AddressSpecialPurpose, CategoryDroneRemoteID, "Drone Remote ID Protocol Entity Tags", "RFC 9374", false},
	{mustPrefix("2001:db8::/32"), AddressSpecialPurpose, CategoryDocumentation, "Documentation", "RFC 3849", false},
	{mustPrefix("2002::/16"), AddressSpecialPurpose, Category6to4, "6to4", "RFC 3056", true},
	{mustPrefix("2620:4f:8000::/48"), AddressSpecialPurpose, CategoryAS112, "Direct Delegation AS112 Service", "RFC 7534", true},
	{mustPrefix("3fff::/20"), AddressSpecialPurpose, CategoryDocumentation, "Documentation", "RFC 9637", false},
	{mustPrefix("5f00::/16"), AddressSpecialPurpose, CategorySegmentRouting, "Segment Routing (SRv6) SIDs", "RFC 9602", false},
	{mustPrefix("fc00::/7"), AddressSpecialPurpose, CategoryUniqueLocal, "Unique-Local", "RFC 4193", false},
	{mustPrefix("fe80::/10"), AddressSpecialPurpose, CategoryLinkLocal, "Link-Local Unicast", "RFC 4291", false},
	{mustPrefix("ff00::/8"), AddressMulticast, CategoryMulticast, "IPv6 Multicast Address Space", "RFC 4291", false},
}

func mustPrefix(s string) netip.Prefix {
	p, err := netip.ParsePrefix(s)
	if err != nil {
		panic(err)
	}
	return p
}

// Inspect determines address_type (UNICAST, MULTICAST, SPECIAL_PURPOSE) and
// returns the most-specific matching IANA registry entry, if any.
func Inspect(addr netip.Addr) Inspection {
	if !addr.IsValid() {
		return Inspection{AddressType: AddressUnicast}
	}
	entries := ipv6Entries
	if addr.Is4() {
		entries = ipv4Entries
	}

	var best Entry
	found := false
	for _, e := range entries {
		if e.Prefix.Contains(addr) {
			if !found || e.Prefix.Bits() > best.Prefix.Bits() {
				best = e
				found = true
			}
		}
	}
	if !found {
		return Inspection{AddressType: AddressUnicast}
	}
	return Inspection{
		AddressType: best.AddressType,
		Entry:       &best,
	}
}

// Lookup returns the most-specific special-purpose or multicast entry matching
// addr, if any.
func Lookup(addr netip.Addr) (Entry, bool) {
	res := Inspect(addr)
	if res.Entry == nil {
		return Entry{}, false
	}
	return *res.Entry, true
}
