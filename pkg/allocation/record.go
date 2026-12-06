// Package allocation implements snapshot-scoped RIR holder identities,
// delegated-extended record parsing, duplicate/conflict detection, and exact
// address-space coverage arithmetic for IPv4, IPv6, and ASN allocations.
//
// Per the NRO extended statistics specification, opaque-id values are NOT
// guaranteed to remain constant between snapshot versions. Holder identity is
// always scoped to a single snapshot:
//
//	registry + ":" + source_snapshot_id + ":" + opaque_id
//
// Records with an empty or missing opaque-id are never grouped into a common
// holder.
package allocation

import (
	"bufio"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// ResourceKey uniquely identifies a delegated statistics record tuple
// independent of mutable metadata (cc, date, status) or opaque-id.
type ResourceKey struct {
	Registry string
	Type     string // ipv4, ipv6, asn
	Start    string
	Value    string
}

// String returns the canonical pipe-delimited resource key.
func (k ResourceKey) String() string {
	return k.Registry + "|" + k.Type + "|" + k.Start + "|" + k.Value
}

// Compare orders two ResourceKeys strictly bytewise (LC_ALL=C).
func (k ResourceKey) Compare(other ResourceKey) int {
	if c := strings.Compare(k.Registry, other.Registry); c != 0 {
		return c
	}
	if c := strings.Compare(k.Type, other.Type); c != 0 {
		return c
	}
	if c := strings.Compare(k.Start, other.Start); c != 0 {
		return c
	}
	return strings.Compare(k.Value, other.Value)
}

// HolderID is a composite, snapshot-scoped identifier for an RIR opaque-id.
// Two HolderIDs from different snapshots are never considered equal, and empty
// opaque-id values never compare equal.
type HolderID struct {
	Registry   string
	SnapshotID string
	OpaqueID   string
}

// IsEmpty reports whether the record had a missing or empty opaque-id.
func (h HolderID) IsEmpty() bool {
	return strings.TrimSpace(h.OpaqueID) == ""
}

// String formats the composite identity as registry:source_snapshot_id:opaque_id,
// or "" when no opaque-id is present.
func (h HolderID) String() string {
	if h.IsEmpty() {
		return ""
	}
	return h.Registry + ":" + h.SnapshotID + ":" + h.OpaqueID
}

// Equal reports whether two HolderIDs refer to the exact same non-empty holder
// within the same registry and snapshot.
func (h HolderID) Equal(other HolderID) bool {
	if h.IsEmpty() || other.IsEmpty() {
		return false
	}
	return h.Registry == other.Registry &&
		h.SnapshotID == other.SnapshotID &&
		h.OpaqueID == other.OpaqueID
}

// ParseHolderID parses a composite "registry:source_snapshot_id:opaque_id" string.
func ParseHolderID(s string) (HolderID, error) {
	if s == "" {
		return HolderID{}, nil
	}
	parts := strings.SplitN(s, ":", 3)
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || strings.TrimSpace(parts[2]) == "" {
		return HolderID{}, fmt.Errorf("invalid composite holder id %q: expected registry:source_snapshot_id:opaque_id", s)
	}
	return HolderID{
		Registry:   parts[0],
		SnapshotID: parts[1],
		OpaqueID:   parts[2],
	}, nil
}

// Record represents a single delegated-rir-extended record belonging to a
// specific snapshot.
type Record struct {
	Registry   string
	CC         string
	Type       string // ipv4, ipv6, asn
	Start      string
	Value      string
	Date       string
	Status     string
	OpaqueID   string
	Extra      []string
	SnapshotID string
	LineNumber int
}

// Key returns the natural resource tuple (registry, type, start, value).
func (r Record) Key() ResourceKey {
	return ResourceKey{
		Registry: r.Registry,
		Type:     r.Type,
		Start:    r.Start,
		Value:    r.Value,
	}
}

// Holder returns the snapshot-scoped composite holder identity.
func (r Record) Holder() HolderID {
	return HolderID{
		Registry:   r.Registry,
		SnapshotID: r.SnapshotID,
		OpaqueID:   strings.TrimSpace(r.OpaqueID),
	}
}

// CanonicalLine returns the exact pipe-delimited delegated statistics line.
func (r Record) CanonicalLine() string {
	var b strings.Builder
	b.Grow(96)
	b.WriteString(r.Registry)
	b.WriteByte('|')
	b.WriteString(r.CC)
	b.WriteByte('|')
	b.WriteString(r.Type)
	b.WriteByte('|')
	b.WriteString(r.Start)
	b.WriteByte('|')
	b.WriteString(r.Value)
	b.WriteByte('|')
	b.WriteString(r.Date)
	b.WriteByte('|')
	b.WriteString(r.Status)
	if r.OpaqueID != "" || len(r.Extra) > 0 {
		b.WriteByte('|')
		b.WriteString(r.OpaqueID)
		for _, ext := range r.Extra {
			b.WriteByte('|')
			b.WriteString(ext)
		}
	}
	return b.String()
}

// GroupByHolder groups records by their snapshot-scoped HolderID.
// Per A-02, records with an empty or missing opaque-id are NEVER grouped into a
// common holder and are returned separately in ungrouped.
func GroupByHolder(records []Record) (grouped map[HolderID][]Record, ungrouped []Record) {
	grouped = make(map[HolderID][]Record)
	for _, rec := range records {
		h := rec.Holder()
		if h.IsEmpty() {
			ungrouped = append(ungrouped, rec)
			continue
		}
		grouped[h] = append(grouped[h], rec)
	}
	return grouped, ungrouped
}

// ConflictKind categorizes duplicate or conflicting records within a snapshot.
type ConflictKind string

const (
	ConflictDuplicateRecord   ConflictKind = "DUPLICATE_RECORD"
	ConflictConflictingRecord ConflictKind = "CONFLICTING_RECORD"
	ConflictOverlap           ConflictKind = "OVERLAPPING_INTERVAL"
)

// Conflict describes a duplicate, conflicting, or overlapping record detected
// within a single delegated snapshot.
type Conflict struct {
	Kind    ConflictKind `json:"kind"`
	Key     string       `json:"key"`
	Details string       `json:"details"`
	First   string       `json:"first"`
	Second  string       `json:"second"`
}

// DetectConflicts inspects a snapshot for exact duplicate lines, identical
// resource keys with conflicting metadata/opaque-id, and overlapping resource
// intervals within the same registry and resource type.
func DetectConflicts(records []Record) []Conflict {
	var conflicts []Conflict

	seenLine := make(map[string]Record, len(records))
	seenKey := make(map[ResourceKey]Record, len(records))

	for _, rec := range records {
		line := rec.CanonicalLine()
		if prev, dup := seenLine[line]; dup {
			conflicts = append(conflicts, Conflict{
				Kind:    ConflictDuplicateRecord,
				Key:     rec.Key().String(),
				Details: "exact duplicate delegated record",
				First:   prev.CanonicalLine(),
				Second:  line,
			})
			continue
		}
		seenLine[line] = rec

		k := rec.Key()
		if prev, exists := seenKey[k]; exists {
			conflicts = append(conflicts, Conflict{
				Kind:    ConflictConflictingRecord,
				Key:     k.String(),
				Details: "same (registry,type,start,value) with conflicting metadata or opaque-id",
				First:   prev.CanonicalLine(),
				Second:  line,
			})
		} else {
			seenKey[k] = rec
		}
	}

	// Check for overlapping intervals within the same (registry, type).
	type regType struct {
		registry string
		typ      string
	}
	type ivRec struct {
		iv  Interval
		rec Record
	}
	buckets := make(map[regType][]ivRec)
	for _, rec := range seenKey {
		iv, err := RecordInterval(rec)
		if err != nil {
			continue
		}
		rt := regType{registry: rec.Registry, typ: rec.Type}
		buckets[rt] = append(buckets[rt], ivRec{iv: iv, rec: rec})
	}
	for _, list := range buckets {
		if len(list) < 2 {
			continue
		}
		sort.Slice(list, func(i, j int) bool {
			if c := list[i].iv.Start.Compare(list[j].iv.Start); c != 0 {
				return c < 0
			}
			return list[i].iv.End.Compare(list[j].iv.End) < 0
		})
		cur := list[0]
		for i := 1; i < len(list); i++ {
			next := list[i]
			if next.iv.Start.Compare(cur.iv.End) <= 0 {
				conflicts = append(conflicts, Conflict{
					Kind:    ConflictOverlap,
					Key:     next.rec.Key().String(),
					Details: fmt.Sprintf("interval overlaps %s", cur.rec.Key().String()),
					First:   cur.rec.CanonicalLine(),
					Second:  next.rec.CanonicalLine(),
				})
				if next.iv.End.Compare(cur.iv.End) > 0 {
					cur = next
				}
			} else {
				cur = next
			}
		}
	}

	sort.Slice(conflicts, func(i, j int) bool {
		if conflicts[i].Kind != conflicts[j].Kind {
			return conflicts[i].Kind < conflicts[j].Kind
		}
		if conflicts[i].Key != conflicts[j].Key {
			return conflicts[i].Key < conflicts[j].Key
		}
		return conflicts[i].Second < conflicts[j].Second
	})
	return conflicts
}

// ParseRecord parses one line from delegated-rir-extended.txt.
// Returns (record, true, nil) for data records and (zero, false, nil) for
// comment or blank lines.
func ParseRecord(line, snapshotID string, lineNo int) (Record, bool, error) {
	line = strings.TrimRight(line, "\r\n")
	if line == "" || strings.HasPrefix(line, "#") {
		return Record{}, false, nil
	}

	fields := strings.Split(line, "|")
	if len(fields) < 7 {
		return Record{}, false, fmt.Errorf("expected at least 7 pipe-delimited fields, got %d: %q", len(fields), line)
	}

	recType := fields[2]
	if recType != "ipv4" && recType != "ipv6" && recType != "asn" {
		return Record{}, false, fmt.Errorf("unsupported resource type %q in line %q", recType, line)
	}

	rec := Record{
		Registry:   fields[0],
		CC:         fields[1],
		Type:       recType,
		Start:      fields[3],
		Value:      fields[4],
		Date:       fields[5],
		Status:     fields[6],
		SnapshotID: snapshotID,
		LineNumber: lineNo,
	}
	if len(fields) >= 8 {
		rec.OpaqueID = fields[7]
	}
	if len(fields) > 8 {
		rec.Extra = make([]string, len(fields)-8)
		copy(rec.Extra, fields[8:])
	}
	return rec, true, nil
}

// ReadRecords parses all delegated records from r under snapshotID.
func ReadRecords(r io.Reader, snapshotID string) ([]Record, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var records []Record
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		rec, ok, err := ParseRecord(scanner.Text(), snapshotID, lineNo)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		if ok {
			records = append(records, rec)
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read records: %w", err)
	}
	return records, nil
}

// ReadFile opens a plain .txt or gzip-compressed .txt.gz delegated snapshot.
func ReadFile(path, snapshotID string) ([]Record, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		gz, err := gzip.NewReader(f)
		if err != nil {
			return nil, fmt.Errorf("open gzip %s: %w", path, err)
		}
		defer gz.Close()
		r = gz
	}
	return ReadRecords(r, snapshotID)
}
