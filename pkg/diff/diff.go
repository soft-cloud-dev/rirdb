// Package diff computes both legacy full-line diffs and semantic categorized
// diffs (ALLOCATION_CHANGE, METADATA_CHANGE, IDENTIFIER_CHANGE) alongside
// exact address-space coverage deltas so prefix splits/merges are never
// misclassified as resource transfers.
package diff

import (
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"

	"github.com/soft-cloud-dev/rirdb/pkg/allocation"
)

// ChangeCategory classifies the semantic nature of a record-level change.
type ChangeCategory string

const (
	// ChangeAllocation indicates a resource record tuple (registry|type|start|value)
	// was added or removed between snapshots. Consult CoverageSummary to determine
	// whether underlying address-space coverage actually changed (e.g., vs a
	// prefix split or merge).
	ChangeAllocation ChangeCategory = "ALLOCATION_CHANGE"

	// ChangeMetadata indicates the exact same resource tuple persisted across
	// snapshots while cc, date, status, or extension fields changed.
	ChangeMetadata ChangeCategory = "METADATA_CHANGE"

	// ChangeIdentifier indicates the exact same resource tuple persisted with
	// identical cc, date, and status, differing ONLY in opaque-id. Must never
	// be interpreted as a resource transfer without independent evidence.
	ChangeIdentifier ChangeCategory = "IDENTIFIER_CHANGE"
)

// ChangeOp indicates how a record changed between snapshots.
type ChangeOp string

const (
	OpAdded    ChangeOp = "+"
	OpRemoved  ChangeOp = "-"
	OpModified ChangeOp = "~"
)

// RawChange preserves the legacy set-based full-line diff format (-|+).
type RawChange struct {
	Operation ChangeOp
	Record    allocation.Record
	Line      string
}

// SemanticChange records a categorized resource-level change.
type SemanticChange struct {
	Category      ChangeCategory
	Operation     ChangeOp
	Key           allocation.ResourceKey
	ChangedFields []string
	Before        *allocation.Record
	After         *allocation.Record
}

// Summary contains legacy line counts, semantic record counts, conflict counts,
// and net address-space coverage counts.
type Summary struct {
	// Legacy line-level counts (preserved for changes-counts.txt compatibility).
	Added       int
	Removed     int
	AddedIPv4   int
	RemovedIPv4 int
	AddedIPv6   int
	RemovedIPv6 int
	AddedASN    int
	RemovedASN  int

	// Semantic record-level change counts.
	AllocationChanges int
	AllocationAdded   int
	AllocationRemoved int
	MetadataChanges   int
	IdentifierChanges int

	AllocationIPv4 int
	AllocationIPv6 int
	AllocationASN  int
	MetadataIPv4   int
	MetadataIPv6   int
	MetadataASN    int
	IdentifierIPv4 int
	IdentifierIPv6 int
	IdentifierASN  int

	IdentifierByRegistry map[string]int

	// Conflict counts detected within each input snapshot.
	PrevConflicts int
	CurrConflicts int

	// Exact address/ASN coverage deltas (allocated/assigned space).
	AllocatedCoverageIPv4Added   string
	AllocatedCoverageIPv4Removed string
	AllocatedCoverageIPv6Added   string
	AllocatedCoverageIPv6Removed string
	AllocatedCoverageASNAdded    string
	AllocatedCoverageASNRemoved  string

	// True when allocation records changed (split/merge) with zero net coverage delta.
	IPv4RepartitionOnly bool
	IPv6RepartitionOnly bool
	ASNRepartitionOnly  bool
}

// Result holds the deterministic raw diff, semantic diff, snapshot conflicts,
// and exact coverage summary.
type Result struct {
	Raw           []RawChange
	Semantic      []SemanticChange
	PrevConflicts []allocation.Conflict
	CurrConflicts []allocation.Conflict
	Coverage      allocation.CoverageSummary
	Summary       Summary
}

// Compute calculates the complete deterministic diff between prev and curr.
func Compute(prev, curr []allocation.Record) *Result {
	prevConflicts := allocation.DetectConflicts(prev)
	currConflicts := allocation.DetectConflicts(curr)

	prevLines := uniqueByCanonicalLine(prev)
	currLines := uniqueByCanonicalLine(curr)

	res := &Result{
		PrevConflicts: prevConflicts,
		CurrConflicts: currConflicts,
		Coverage:      allocation.ComputeCoverageDelta(prev, curr, true),
		Summary: Summary{
			IdentifierByRegistry: make(map[string]int),
			PrevConflicts:        len(prevConflicts),
			CurrConflicts:        len(currConflicts),
		},
	}

	// 1. Legacy set-based raw diff.
	var removedRaw, addedRaw []RawChange
	for line, rec := range prevLines {
		if _, ok := currLines[line]; !ok {
			removedRaw = append(removedRaw, RawChange{Operation: OpRemoved, Record: rec, Line: line})
			res.Summary.Removed++
			switch rec.Type {
			case "ipv4":
				res.Summary.RemovedIPv4++
			case "ipv6":
				res.Summary.RemovedIPv6++
			case "asn":
				res.Summary.RemovedASN++
			}
		}
	}
	for line, rec := range currLines {
		if _, ok := prevLines[line]; !ok {
			addedRaw = append(addedRaw, RawChange{Operation: OpAdded, Record: rec, Line: line})
			res.Summary.Added++
			switch rec.Type {
			case "ipv4":
				res.Summary.AddedIPv4++
			case "ipv6":
				res.Summary.AddedIPv6++
			case "asn":
				res.Summary.AddedASN++
			}
		}
	}

	sort.Slice(removedRaw, func(i, j int) bool { return removedRaw[i].Line < removedRaw[j].Line })
	sort.Slice(addedRaw, func(i, j int) bool { return addedRaw[i].Line < addedRaw[j].Line })
	res.Raw = make([]RawChange, 0, len(removedRaw)+len(addedRaw))
	res.Raw = append(res.Raw, removedRaw...)
	res.Raw = append(res.Raw, addedRaw...)

	// 2. Semantic categorization grouped by ResourceKey.
	prevByKey := groupByKey(prevLines)
	currByKey := groupByKey(currLines)

	allKeys := make([]allocation.ResourceKey, 0, len(prevByKey)+len(currByKey))
	seenKeys := make(map[allocation.ResourceKey]struct{}, len(prevByKey)+len(currByKey))
	for k := range prevByKey {
		seenKeys[k] = struct{}{}
		allKeys = append(allKeys, k)
	}
	for k := range currByKey {
		if _, ok := seenKeys[k]; !ok {
			seenKeys[k] = struct{}{}
			allKeys = append(allKeys, k)
		}
	}
	sort.Slice(allKeys, func(i, j int) bool { return allKeys[i].Compare(allKeys[j]) < 0 })

	for _, key := range allKeys {
		pList := prevByKey[key]
		cList := currByKey[key]

		switch {
		case len(pList) == 1 && len(cList) == 1:
			before := pList[0]
			after := cList[0]
			if before.CanonicalLine() == after.CanonicalLine() {
				continue
			}
			fields := diffFields(before, after)
			cat := ChangeMetadata
			if len(fields) == 1 && fields[0] == "opaque_id" {
				cat = ChangeIdentifier
			}
			bCopy := before
			aCopy := after
			res.Semantic = append(res.Semantic, SemanticChange{
				Category:      cat,
				Operation:     OpModified,
				Key:           key,
				ChangedFields: fields,
				Before:        &bCopy,
				After:         &aCopy,
			})
			recordSemanticCount(&res.Summary, cat, OpModified, key)

		case len(pList) == 0:
			for i := range cList {
				aCopy := cList[i]
				res.Semantic = append(res.Semantic, SemanticChange{
					Category:  ChangeAllocation,
					Operation: OpAdded,
					Key:       key,
					After:     &aCopy,
				})
				recordSemanticCount(&res.Summary, ChangeAllocation, OpAdded, key)
			}

		case len(cList) == 0:
			for i := range pList {
				bCopy := pList[i]
				res.Semantic = append(res.Semantic, SemanticChange{
					Category:  ChangeAllocation,
					Operation: OpRemoved,
					Key:       key,
					Before:    &bCopy,
				})
				recordSemanticCount(&res.Summary, ChangeAllocation, OpRemoved, key)
			}

		default:
			cSet := make(map[string]struct{}, len(cList))
			for _, rec := range cList {
				cSet[rec.CanonicalLine()] = struct{}{}
			}
			pSet := make(map[string]struct{}, len(pList))
			for _, rec := range pList {
				pSet[rec.CanonicalLine()] = struct{}{}
			}
			for i := range pList {
				if _, ok := cSet[pList[i].CanonicalLine()]; !ok {
					bCopy := pList[i]
					res.Semantic = append(res.Semantic, SemanticChange{
						Category:  ChangeAllocation,
						Operation: OpRemoved,
						Key:       key,
						Before:    &bCopy,
					})
					recordSemanticCount(&res.Summary, ChangeAllocation, OpRemoved, key)
				}
			}
			for i := range cList {
				if _, ok := pSet[cList[i].CanonicalLine()]; !ok {
					aCopy := cList[i]
					res.Semantic = append(res.Semantic, SemanticChange{
						Category:  ChangeAllocation,
						Operation: OpAdded,
						Key:       key,
						After:     &aCopy,
					})
					recordSemanticCount(&res.Summary, ChangeAllocation, OpAdded, key)
				}
			}
		}
	}

	// 3. Populate address-space coverage summary (A-02 / AC-006).
	res.Summary.AllocatedCoverageIPv4Added = res.Coverage.IPv4.AddedCount.String()
	res.Summary.AllocatedCoverageIPv4Removed = res.Coverage.IPv4.RemovedCount.String()
	res.Summary.AllocatedCoverageIPv6Added = res.Coverage.IPv6.AddedCount.String()
	res.Summary.AllocatedCoverageIPv6Removed = res.Coverage.IPv6.RemovedCount.String()
	res.Summary.AllocatedCoverageASNAdded = res.Coverage.ASN.AddedCount.String()
	res.Summary.AllocatedCoverageASNRemoved = res.Coverage.ASN.RemovedCount.String()

	res.Summary.IPv4RepartitionOnly = res.Summary.AllocationIPv4 > 0 && !res.Coverage.IPv4.Changed()
	res.Summary.IPv6RepartitionOnly = res.Summary.AllocationIPv6 > 0 && !res.Coverage.IPv6.Changed()
	res.Summary.ASNRepartitionOnly = res.Summary.AllocationASN > 0 && !res.Coverage.ASN.Changed()

	return res
}

func uniqueByCanonicalLine(recs []allocation.Record) map[string]allocation.Record {
	m := make(map[string]allocation.Record, len(recs))
	for _, rec := range recs {
		line := rec.CanonicalLine()
		if _, exists := m[line]; !exists {
			m[line] = rec
		}
	}
	return m
}

func groupByKey(lines map[string]allocation.Record) map[allocation.ResourceKey][]allocation.Record {
	grouped := make(map[allocation.ResourceKey][]allocation.Record, len(lines))
	for _, rec := range lines {
		k := rec.Key()
		grouped[k] = append(grouped[k], rec)
	}
	for k, list := range grouped {
		if len(list) > 1 {
			sort.Slice(list, func(i, j int) bool {
				return list[i].CanonicalLine() < list[j].CanonicalLine()
			})
			grouped[k] = list
		}
	}
	return grouped
}

func diffFields(before, after allocation.Record) []string {
	var fields []string
	if before.CC != after.CC {
		fields = append(fields, "cc")
	}
	if before.Date != after.Date {
		fields = append(fields, "date")
	}
	if before.Status != after.Status {
		fields = append(fields, "status")
	}
	if before.OpaqueID != after.OpaqueID {
		fields = append(fields, "opaque_id")
	}
	if !slices.Equal(before.Extra, after.Extra) {
		fields = append(fields, "extra")
	}
	return fields
}

func recordSemanticCount(s *Summary, cat ChangeCategory, op ChangeOp, key allocation.ResourceKey) {
	switch cat {
	case ChangeAllocation:
		s.AllocationChanges++
		if op == OpAdded {
			s.AllocationAdded++
		} else if op == OpRemoved {
			s.AllocationRemoved++
		}
		switch key.Type {
		case "ipv4":
			s.AllocationIPv4++
		case "ipv6":
			s.AllocationIPv6++
		case "asn":
			s.AllocationASN++
		}
	case ChangeMetadata:
		s.MetadataChanges++
		switch key.Type {
		case "ipv4":
			s.MetadataIPv4++
		case "ipv6":
			s.MetadataIPv6++
		case "asn":
			s.MetadataASN++
		}
	case ChangeIdentifier:
		s.IdentifierChanges++
		s.IdentifierByRegistry[key.Registry]++
		switch key.Type {
		case "ipv4":
			s.IdentifierIPv4++
		case "ipv6":
			s.IdentifierIPv6++
		case "asn":
			s.IdentifierASN++
		}
	}
}

// WriteRawChanges writes the legacy changes.txt format.
func (r *Result) WriteRawChanges(w io.Writer, prevLabel, currLabel string) error {
	if _, err := fmt.Fprintf(w, "# previous=%s\n# current=%s\n# format=operation|registry|cc|type|start|value|date|status|opaque-id\n", prevLabel, currLabel); err != nil {
		return err
	}
	for _, ch := range r.Raw {
		if _, err := fmt.Fprintf(w, "%s|%s\n", ch.Operation, ch.Line); err != nil {
			return err
		}
	}
	return nil
}

// WriteSemanticChanges writes the categorized changes-semantic.txt format.
func (r *Result) WriteSemanticChanges(w io.Writer, prevLabel, currLabel string) error {
	if _, err := fmt.Fprintf(w,
		"# previous=%s\n# current=%s\n# format=category|operation|registry|type|start|value|changed_fields|prev_cc|curr_cc|prev_date|curr_date|prev_status|curr_status|prev_opaque_id|curr_opaque_id\n",
		prevLabel, currLabel,
	); err != nil {
		return err
	}
	for _, ch := range r.Semantic {
		var prevCC, currCC, prevDate, currDate, prevStatus, currStatus, prevOID, currOID string
		if ch.Before != nil {
			prevCC = ch.Before.CC
			prevDate = ch.Before.Date
			prevStatus = ch.Before.Status
			prevOID = ch.Before.OpaqueID
		}
		if ch.After != nil {
			currCC = ch.After.CC
			currDate = ch.After.Date
			currStatus = ch.After.Status
			currOID = ch.After.OpaqueID
		}
		if _, err := fmt.Fprintf(w, "%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s|%s\n",
			ch.Category,
			ch.Operation,
			ch.Key.Registry,
			ch.Key.Type,
			ch.Key.Start,
			ch.Key.Value,
			strings.Join(ch.ChangedFields, ","),
			prevCC,
			currCC,
			prevDate,
			currDate,
			prevStatus,
			currStatus,
			prevOID,
			currOID,
		); err != nil {
			return err
		}
	}
	return nil
}

// WriteCounts writes changes-counts.txt preserving the 8 legacy keys first,
// followed by semantic record counts and exact address-space coverage deltas.
func (r *Result) WriteCounts(w io.Writer) error {
	s := r.Summary
	_, err := fmt.Fprintf(w,
		"added=%d\n"+
			"removed=%d\n"+
			"added_ipv4=%d\n"+
			"removed_ipv4=%d\n"+
			"added_ipv6=%d\n"+
			"removed_ipv6=%d\n"+
			"added_asn=%d\n"+
			"removed_asn=%d\n"+
			"allocation_changes=%d\n"+
			"allocation_added=%d\n"+
			"allocation_removed=%d\n"+
			"metadata_changes=%d\n"+
			"identifier_changes=%d\n"+
			"allocation_ipv4=%d\n"+
			"allocation_ipv6=%d\n"+
			"allocation_asn=%d\n"+
			"metadata_ipv4=%d\n"+
			"metadata_ipv6=%d\n"+
			"metadata_asn=%d\n"+
			"identifier_ipv4=%d\n"+
			"identifier_ipv6=%d\n"+
			"identifier_asn=%d\n"+
			"coverage_ipv4_added=%s\n"+
			"coverage_ipv4_removed=%s\n"+
			"coverage_ipv6_added=%s\n"+
			"coverage_ipv6_removed=%s\n"+
			"coverage_asn_added=%s\n"+
			"coverage_asn_removed=%s\n"+
			"ipv4_repartition_only=%t\n"+
			"ipv6_repartition_only=%t\n"+
			"asn_repartition_only=%t\n"+
			"prev_conflicts=%d\n"+
			"curr_conflicts=%d\n",
		s.Added, s.Removed,
		s.AddedIPv4, s.RemovedIPv4,
		s.AddedIPv6, s.RemovedIPv6,
		s.AddedASN, s.RemovedASN,
		s.AllocationChanges, s.AllocationAdded, s.AllocationRemoved,
		s.MetadataChanges, s.IdentifierChanges,
		s.AllocationIPv4, s.AllocationIPv6, s.AllocationASN,
		s.MetadataIPv4, s.MetadataIPv6, s.MetadataASN,
		s.IdentifierIPv4, s.IdentifierIPv6, s.IdentifierASN,
		s.AllocatedCoverageIPv4Added, s.AllocatedCoverageIPv4Removed,
		s.AllocatedCoverageIPv6Added, s.AllocatedCoverageIPv6Removed,
		s.AllocatedCoverageASNAdded, s.AllocatedCoverageASNRemoved,
		s.IPv4RepartitionOnly, s.IPv6RepartitionOnly, s.ASNRepartitionOnly,
		s.PrevConflicts, s.CurrConflicts,
	)
	return err
}
