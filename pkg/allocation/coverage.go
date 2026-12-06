package allocation

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"net/netip"
	"sort"
	"strconv"
)

// Uint128 represents an unsigned 128-bit integer used for exact IPv4, IPv6,
// and ASN closed interval arithmetic without heap allocations per comparison.
type Uint128 struct {
	Hi uint64
	Lo uint64
}

func u128From64(v uint64) Uint128 { return Uint128{Lo: v} }

// Compare returns -1 if a < b, 0 if a == b, and +1 if a > b.
func (a Uint128) Compare(b Uint128) int {
	if a.Hi < b.Hi {
		return -1
	}
	if a.Hi > b.Hi {
		return 1
	}
	if a.Lo < b.Lo {
		return -1
	}
	if a.Lo > b.Lo {
		return 1
	}
	return 0
}

func (a Uint128) AddOne() (Uint128, bool) {
	if a.Lo == ^uint64(0) {
		if a.Hi == ^uint64(0) {
			return Uint128{}, false
		}
		return Uint128{Hi: a.Hi + 1, Lo: 0}, true
	}
	return Uint128{Hi: a.Hi, Lo: a.Lo + 1}, true
}

func (a Uint128) SubOne() (Uint128, bool) {
	if a.Lo == 0 {
		if a.Hi == 0 {
			return Uint128{}, false
		}
		return Uint128{Hi: a.Hi - 1, Lo: ^uint64(0)}, true
	}
	return Uint128{Hi: a.Hi, Lo: a.Lo - 1}, true
}

func (a Uint128) Sub(b Uint128) Uint128 {
	lo := a.Lo - b.Lo
	borrow := uint64(0)
	if a.Lo < b.Lo {
		borrow = 1
	}
	hi := a.Hi - b.Hi - borrow
	return Uint128{Hi: hi, Lo: lo}
}

func (a Uint128) BigInt() *big.Int {
	v := new(big.Int).SetUint64(a.Hi)
	v.Lsh(v, 64)
	v.Or(v, new(big.Int).SetUint64(a.Lo))
	return v
}

// Interval represents a closed [Start, End] range in IPv4, IPv6, or ASN space.
type Interval struct {
	Start Uint128
	End   Uint128
}

// Size returns End - Start + 1 as an exact arbitrary-precision integer.
func (iv Interval) Size() *big.Int {
	diff := iv.End.Sub(iv.Start).BigInt()
	return diff.Add(diff, big.NewInt(1))
}

// RecordInterval converts a delegated RIR record into its exact closed
// address/ASN interval.
func RecordInterval(rec Record) (Interval, error) {
	switch rec.Type {
	case "ipv4":
		addr, err := netip.ParseAddr(rec.Start)
		if err != nil || !addr.Is4() {
			return Interval{}, fmt.Errorf("invalid ipv4 start %q", rec.Start)
		}
		count, err := strconv.ParseUint(rec.Value, 10, 64)
		if err != nil || count == 0 {
			return Interval{}, fmt.Errorf("invalid ipv4 count %q", rec.Value)
		}
		b4 := addr.As4()
		start := uint64(binary.BigEndian.Uint32(b4[:]))
		end := start + count - 1
		if end > 0xffffffff {
			return Interval{}, fmt.Errorf("ipv4 range overflow: %s + %d", rec.Start, count)
		}
		return Interval{Start: u128From64(start), End: u128From64(end)}, nil

	case "ipv6":
		addr, err := netip.ParseAddr(rec.Start)
		if err != nil || !addr.Is6() {
			return Interval{}, fmt.Errorf("invalid ipv6 start %q", rec.Start)
		}
		bits, err := strconv.Atoi(rec.Value)
		if err != nil || bits < 0 || bits > 128 {
			return Interval{}, fmt.Errorf("invalid ipv6 prefix length %q", rec.Value)
		}
		p := netip.PrefixFrom(addr, bits).Masked()
		b16 := p.Addr().As16()
		start := Uint128{
			Hi: binary.BigEndian.Uint64(b16[0:8]),
			Lo: binary.BigEndian.Uint64(b16[8:16]),
		}
		var maskHi, maskLo uint64
		switch {
		case bits == 0:
			maskHi, maskLo = ^uint64(0), ^uint64(0)
		case bits < 64:
			maskHi = (^uint64(0)) >> uint(bits)
			maskLo = ^uint64(0)
		case bits == 64:
			maskHi = 0
			maskLo = ^uint64(0)
		case bits < 128:
			maskHi = 0
			maskLo = (^uint64(0)) >> uint(bits-64)
		default:
			maskHi, maskLo = 0, 0
		}
		end := Uint128{Hi: start.Hi | maskHi, Lo: start.Lo | maskLo}
		return Interval{Start: start, End: end}, nil

	case "asn":
		start, err := strconv.ParseUint(rec.Start, 10, 64)
		if err != nil {
			return Interval{}, fmt.Errorf("invalid asn start %q", rec.Start)
		}
		count, err := strconv.ParseUint(rec.Value, 10, 64)
		if err != nil || count == 0 {
			return Interval{}, fmt.Errorf("invalid asn count %q", rec.Value)
		}
		end := start + count - 1
		if end > 0xffffffff {
			return Interval{}, fmt.Errorf("asn range overflow: %s + %d", rec.Start, count)
		}
		return Interval{Start: u128From64(start), End: u128From64(end)}, nil

	default:
		return Interval{}, fmt.Errorf("unsupported record type %q", rec.Type)
	}
}

// MergeIntervals computes the minimal sorted union of overlapping or adjacent
// closed intervals.
func MergeIntervals(in []Interval) []Interval {
	if len(in) == 0 {
		return nil
	}
	sorted := make([]Interval, len(in))
	copy(sorted, in)
	sort.Slice(sorted, func(i, j int) bool {
		if c := sorted[i].Start.Compare(sorted[j].Start); c != 0 {
			return c < 0
		}
		return sorted[i].End.Compare(sorted[j].End) < 0
	})

	out := make([]Interval, 0, len(sorted))
	cur := sorted[0]
	for i := 1; i < len(sorted); i++ {
		next := sorted[i]
		adjEnd, ok := cur.End.AddOne()
		if next.Start.Compare(cur.End) <= 0 || (ok && next.Start.Compare(adjEnd) <= 0) {
			if next.End.Compare(cur.End) > 0 {
				cur.End = next.End
			}
		} else {
			out = append(out, cur)
			cur = next
		}
	}
	out = append(out, cur)
	return out
}

// SubtractIntervals returns the exact set difference (A \ B) for two already
// merged, sorted interval slices.
func SubtractIntervals(a, b []Interval) []Interval {
	if len(a) == 0 || len(b) == 0 {
		if len(a) == 0 {
			return nil
		}
		cp := make([]Interval, len(a))
		copy(cp, a)
		return cp
	}
	var out []Interval
	j := 0
	for _, iv := range a {
		curStart := iv.Start
		curEnd := iv.End
		exhausted := false

		for j < len(b) && b[j].End.Compare(curStart) < 0 {
			j++
		}
		k := j
		for k < len(b) && b[k].Start.Compare(curEnd) <= 0 {
			sub := b[k]
			if sub.Start.Compare(curStart) > 0 {
				leftEnd, ok := sub.Start.SubOne()
				if ok {
					out = append(out, Interval{Start: curStart, End: leftEnd})
				}
			}
			if sub.End.Compare(curEnd) >= 0 {
				exhausted = true
				break
			}
			nextStart, ok := sub.End.AddOne()
			if !ok {
				exhausted = true
				break
			}
			curStart = nextStart
			k++
		}
		if !exhausted && curStart.Compare(curEnd) <= 0 {
			out = append(out, Interval{Start: curStart, End: curEnd})
		}
	}
	return out
}

// TypeCoverageDelta summarizes net address-space (or ASN-space) coverage
// changes for one resource type, independent of prefix splits or merges.
type TypeCoverageDelta struct {
	AddedIntervals   []Interval
	RemovedIntervals []Interval
	AddedCount       *big.Int // exact IPv4 addresses, IPv6 addresses, or ASNs added
	RemovedCount     *big.Int // exact IPv4 addresses, IPv6 addresses, or ASNs removed
}

// Changed reports whether any address or ASN entered or left the covered set.
func (d TypeCoverageDelta) Changed() bool {
	return len(d.AddedIntervals) > 0 || len(d.RemovedIntervals) > 0
}

// CoverageSummary captures net address-space coverage differences across
// IPv4, IPv6, and ASN (allocated/assigned records only, plus all records).
type CoverageSummary struct {
	IPv4 TypeCoverageDelta
	IPv6 TypeCoverageDelta
	ASN  TypeCoverageDelta
}

// ComputeCoverageDelta computes exact address/ASN coverage differences between
// two record slices. If allocatedOnly is true, only status=="allocated" or
// status=="assigned" records are included in coverage.
func ComputeCoverageDelta(prev, curr []Record, allocatedOnly bool) CoverageSummary {
	collect := func(recs []Record) (v4, v6, asn []Interval) {
		for _, rec := range recs {
			if allocatedOnly && rec.Status != "allocated" && rec.Status != "assigned" {
				continue
			}
			iv, err := RecordInterval(rec)
			if err != nil {
				continue
			}
			switch rec.Type {
			case "ipv4":
				v4 = append(v4, iv)
			case "ipv6":
				v6 = append(v6, iv)
			case "asn":
				asn = append(asn, iv)
			}
		}
		return MergeIntervals(v4), MergeIntervals(v6), MergeIntervals(asn)
	}

	p4, p6, pa := collect(prev)
	c4, c6, ca := collect(curr)

	delta := func(p, c []Interval) TypeCoverageDelta {
		added := SubtractIntervals(c, p)
		removed := SubtractIntervals(p, c)
		addSum := big.NewInt(0)
		for _, iv := range added {
			addSum.Add(addSum, iv.Size())
		}
		remSum := big.NewInt(0)
		for _, iv := range removed {
			remSum.Add(remSum, iv.Size())
		}
		return TypeCoverageDelta{
			AddedIntervals:   added,
			RemovedIntervals: removed,
			AddedCount:       addSum,
			RemovedCount:     remSum,
		}
	}

	return CoverageSummary{
		IPv4: delta(p4, c4),
		IPv6: delta(p6, c6),
		ASN:  delta(pa, ca),
	}
}
