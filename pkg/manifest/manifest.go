// Package manifest defines the canonical manifest-v1 provenance, freshness,
// publication authorization, and immutable edition contract for RIRDB.
//
// Specification invariants:
//   - A-01: Content identity (dataset_id, edition_id) is cryptographically
//     separated from execution metadata (build_id, generated_at, fetched_at).
//   - A-03: Acquisition mode (PRIMARY/MIRROR/CACHE), freshness
//     (CURRENT/STALE/UNKNOWN), and validation (VALID/INVALID/INCOMPLETE) are
//     independent enumerations; MIRROR + CURRENT is valid.
//   - A-06: Public distribution enforces publication_status == PUBLICATION_ALLOWED.
//   - A-07: Intelligence editions are immutable and content-addressed:
//     intel-YYYY-MM-DD-<12-hex-edition-id-prefix>.
package manifest

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const CurrentSchemaVersion = 1

// ReleaseType distinguishes authoritative RIR allocation releases from
// immutable intelligence releases.
type ReleaseType string

const (
	ReleaseRIR   ReleaseType = "rir"
	ReleaseIntel ReleaseType = "intel"
)

// AcquisitionMode describes how an upstream dataset was acquired (A-03).
type AcquisitionMode string

const (
	AcquisitionPrimary AcquisitionMode = "PRIMARY"
	AcquisitionMirror  AcquisitionMode = "MIRROR"
	AcquisitionCache   AcquisitionMode = "CACHE"
)

// Freshness describes whether the observed dataset is current or stale (A-03).
type Freshness string

const (
	FreshnessCurrent Freshness = "CURRENT"
	FreshnessStale   Freshness = "STALE"
	FreshnessUnknown Freshness = "UNKNOWN"
)

// ValidationStatus describes input validation outcome (A-03).
type ValidationStatus string

const (
	ValidationValid      ValidationStatus = "VALID"
	ValidationInvalid    ValidationStatus = "INVALID"
	ValidationIncomplete ValidationStatus = "INCOMPLETE"
)

// PublicationStatus gates whether a source may be included in publicly
// redistributed artifacts (A-06).
type PublicationStatus string

const (
	PublicationAllowed    PublicationStatus = "PUBLICATION_ALLOWED"
	PublicationRestricted PublicationStatus = "PUBLICATION_RESTRICTED"
	PublicationUnreviewed PublicationStatus = "PUBLICATION_UNREVIEWED"
)

// PublicationTarget selects whether public redistribution terms are enforced.
type PublicationTarget string

const (
	TargetPublic   PublicationTarget = "PUBLIC"
	TargetInternal PublicationTarget = "INTERNAL"
)

// ExecutionMetadata holds non-deterministic per-run execution fields (A-01).
// None of these fields participate in dataset_id or edition_id calculation.
type ExecutionMetadata struct {
	BuildID     string `json:"build_id"`
	GeneratedAt string `json:"generated_at"`
}

// SourceProvenance records exact origin, acquisition mode, freshness,
// validation, integrity, and redistribution authorization for one input.
type SourceProvenance struct {
	SourceID            string            `json:"source_id"`
	Kind                string            `json:"kind"`
	URL                 string            `json:"url"`
	AcquisitionMode     AcquisitionMode   `json:"acquisition_mode"`
	Freshness           Freshness         `json:"freshness"`
	Validation          ValidationStatus  `json:"validation"`
	ObservedAt          string            `json:"observed_at"`
	UpstreamSerial      string            `json:"upstream_serial,omitempty"`
	FetchedAt           string            `json:"fetched_at"`
	SHA256              string            `json:"sha256"`
	RecordCount         int64             `json:"record_count"`
	StaleReason         string            `json:"stale_reason,omitempty"`
	OriginalSnapshotID  string            `json:"original_snapshot_id,omitempty"`
	PublicationStatus   PublicationStatus `json:"publication_status"`
	LicenseTerms        string            `json:"license_terms,omitempty"`
	AttributionRequired bool              `json:"attribution_required"`
	AttributionNotice   string            `json:"attribution_notice,omitempty"`
	Notes               []string          `json:"notes,omitempty"`
}

// IsStale reports whether this source represents cached or stale data.
func (s SourceProvenance) IsStale() bool {
	return s.Freshness == FreshnessStale || s.AcquisitionMode == AcquisitionCache
}

// ArtifactEntry records integrity metadata for one published release artifact.
type ArtifactEntry struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Manifest is the canonical manifest.json published with every rir-* and
// intel-* release.
type Manifest struct {
	SchemaVersion   int                `json:"schema_version"`
	ReleaseType     ReleaseType        `json:"release_type"`
	SnapshotID      string             `json:"snapshot_id"`
	DatasetID       string             `json:"dataset_id"`
	EditionID       string             `json:"edition_id"`
	RulesetVersion  string             `json:"ruleset_version,omitempty"`
	BaseRIRSnapshot string             `json:"base_rir_snapshot,omitempty"`
	HasStaleSource  bool               `json:"has_stale_source"`
	Execution       ExecutionMetadata  `json:"execution"`
	Sources         []SourceProvenance `json:"sources"`
	Artifacts       []ArtifactEntry    `json:"artifacts"`
}

var intelEditionTagRE = regexp.MustCompile(`^intel-\d{4}-\d{2}-\d{2}-([0-9a-f]{12})$`)

// FormatIntelEditionTag formats an immutable, content-addressed intelligence
// edition tag: intel-YYYY-MM-DD-<12-hex-edition-id-prefix> (A-07).
func FormatIntelEditionTag(day, editionID string) (string, error) {
	if _, err := time.Parse("2006-01-02", day); err != nil {
		return "", fmt.Errorf("invalid edition date %q: %w", day, err)
	}
	if !isValidSHA256Hex(editionID) {
		return "", fmt.Errorf("invalid edition_id %q", editionID)
	}
	return fmt.Sprintf("intel-%s-%s", day, editionID[:12]), nil
}

// canonicalInputEntry is the execution-independent input projection hashed to
// derive dataset_id (A-01).
type canonicalInputEntry struct {
	SourceID          string            `json:"source_id"`
	Kind              string            `json:"kind"`
	ObservedAt        string            `json:"observed_at"`
	UpstreamSerial    string            `json:"upstream_serial,omitempty"`
	SHA256            string            `json:"sha256"`
	RecordCount       int64             `json:"record_count"`
	Freshness         Freshness         `json:"freshness"`
	Validation        ValidationStatus  `json:"validation"`
	PublicationStatus PublicationStatus `json:"publication_status"`
}

type canonicalInputManifest struct {
	SchemaVersion   int                   `json:"schema_version"`
	ReleaseType     ReleaseType           `json:"release_type"`
	RulesetVersion  string                `json:"ruleset_version,omitempty"`
	BaseRIRSnapshot string                `json:"base_rir_snapshot,omitempty"`
	Sources         []canonicalInputEntry `json:"sources"`
}

type canonicalArtifactManifest struct {
	SchemaVersion  int             `json:"schema_version"`
	ReleaseType    ReleaseType     `json:"release_type"`
	DatasetID      string          `json:"dataset_id"`
	RulesetVersion string          `json:"ruleset_version,omitempty"`
	Artifacts      []ArtifactEntry `json:"artifacts"`
}

// ComputeDatasetID derives SHA256(canonical_input_manifest), strictly
// excluding execution timestamps, build_id, and mirror URLs (A-01).
func (m *Manifest) ComputeDatasetID() (string, error) {
	sv := m.SchemaVersion
	if sv == 0 {
		sv = CurrentSchemaVersion
	}
	sortedSources := append([]SourceProvenance(nil), m.Sources...)
	sort.Slice(sortedSources, func(i, j int) bool {
		return sortedSources[i].SourceID < sortedSources[j].SourceID
	})

	entries := make([]canonicalInputEntry, len(sortedSources))
	for i, s := range sortedSources {
		entries[i] = canonicalInputEntry{
			SourceID:          s.SourceID,
			Kind:              s.Kind,
			ObservedAt:        s.ObservedAt,
			UpstreamSerial:    s.UpstreamSerial,
			SHA256:            s.SHA256,
			RecordCount:       s.RecordCount,
			Freshness:         s.Freshness,
			Validation:        s.Validation,
			PublicationStatus: s.PublicationStatus,
		}
	}
	payload := canonicalInputManifest{
		SchemaVersion:   sv,
		ReleaseType:     m.ReleaseType,
		RulesetVersion:  m.RulesetVersion,
		BaseRIRSnapshot: m.BaseRIRSnapshot,
		Sources:         entries,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// ComputeEditionID derives SHA256(canonical_artifact_manifest) from dataset_id
// and sorted artifact hashes/sizes, independent of execution metadata (A-01).
func (m *Manifest) ComputeEditionID(datasetID string) (string, error) {
	sv := m.SchemaVersion
	if sv == 0 {
		sv = CurrentSchemaVersion
	}
	sortedArtifacts := append([]ArtifactEntry(nil), m.Artifacts...)
	sort.Slice(sortedArtifacts, func(i, j int) bool {
		return sortedArtifacts[i].Name < sortedArtifacts[j].Name
	})

	payload := canonicalArtifactManifest{
		SchemaVersion:  sv,
		ReleaseType:    m.ReleaseType,
		DatasetID:      datasetID,
		RulesetVersion: m.RulesetVersion,
		Artifacts:      sortedArtifacts,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// Finalize sorts Sources/Artifacts, updates HasStaleSource, and computes
// deterministic DatasetID and EditionID.
func (m *Manifest) Finalize() error {
	if m.SchemaVersion == 0 {
		m.SchemaVersion = CurrentSchemaVersion
	}
	sort.Slice(m.Sources, func(i, j int) bool {
		return m.Sources[i].SourceID < m.Sources[j].SourceID
	})
	sort.Slice(m.Artifacts, func(i, j int) bool {
		return m.Artifacts[i].Name < m.Artifacts[j].Name
	})

	anyStale := false
	for _, s := range m.Sources {
		if s.IsStale() {
			anyStale = true
			break
		}
	}
	m.HasStaleSource = anyStale

	dsID, err := m.ComputeDatasetID()
	if err != nil {
		return err
	}
	edID, err := m.ComputeEditionID(dsID)
	if err != nil {
		return err
	}
	m.DatasetID = dsID
	m.EditionID = edID
	return nil
}

// Validate enforces structural validity, deterministic identity integrity
// (A-01), independent freshness/acquisition/validation rules (A-03),
// attribution completeness, and immutable intel edition tag rules (A-07).
func (m *Manifest) Validate() error {
	if m.SchemaVersion != CurrentSchemaVersion {
		return fmt.Errorf("manifest: unsupported schema_version %d (want %d)", m.SchemaVersion, CurrentSchemaVersion)
	}
	if m.ReleaseType != ReleaseRIR && m.ReleaseType != ReleaseIntel {
		return fmt.Errorf("manifest: unsupported release_type %q", m.ReleaseType)
	}
	if strings.TrimSpace(m.SnapshotID) == "" {
		return errors.New("manifest: snapshot_id is required")
	}
	if strings.TrimSpace(m.Execution.BuildID) == "" {
		return errors.New("manifest: execution.build_id is required")
	}
	if _, err := time.Parse(time.RFC3339, m.Execution.GeneratedAt); err != nil {
		return fmt.Errorf("manifest: execution.generated_at must be RFC3339: %w", err)
	}
	if m.ReleaseType == ReleaseIntel {
		if strings.TrimSpace(m.BaseRIRSnapshot) == "" {
			return errors.New("manifest: intel release must record base_rir_snapshot")
		}
		if strings.TrimSpace(m.RulesetVersion) == "" {
			return errors.New("manifest: intel release must record ruleset_version")
		}
	}
	if len(m.Sources) == 0 {
		return errors.New("manifest: at least one source provenance entry is required")
	}

	seenSources := make(map[string]struct{}, len(m.Sources))
	anyStale := false
	for _, s := range m.Sources {
		if strings.TrimSpace(s.SourceID) == "" {
			return errors.New("manifest: source_id is required")
		}
		if _, dup := seenSources[s.SourceID]; dup {
			return fmt.Errorf("manifest: duplicate source_id %q", s.SourceID)
		}
		seenSources[s.SourceID] = struct{}{}

		if strings.TrimSpace(s.Kind) == "" {
			return fmt.Errorf("manifest: source %q missing kind", s.SourceID)
		}
		if strings.TrimSpace(s.URL) == "" {
			return fmt.Errorf("manifest: source %q missing url", s.SourceID)
		}
		if err := validateAcquisitionMode(s.AcquisitionMode); err != nil {
			return fmt.Errorf("manifest: source %q: %w", s.SourceID, err)
		}
		if err := validateFreshness(s.Freshness); err != nil {
			return fmt.Errorf("manifest: source %q: %w", s.SourceID, err)
		}
		if err := validateValidationStatus(s.Validation); err != nil {
			return fmt.Errorf("manifest: source %q: %w", s.SourceID, err)
		}
		if s.Validation == ValidationInvalid {
			return fmt.Errorf("manifest: source %q failed validation (status=INVALID)", s.SourceID)
		}
		if err := validatePublicationStatus(s.PublicationStatus); err != nil {
			return fmt.Errorf("manifest: source %q: %w", s.SourceID, err)
		}
		if strings.TrimSpace(s.ObservedAt) == "" {
			return fmt.Errorf("manifest: source %q missing observed_at", s.SourceID)
		}
		if _, err := time.Parse(time.RFC3339, s.FetchedAt); err != nil {
			return fmt.Errorf("manifest: source %q fetched_at must be RFC3339: %w", s.SourceID, err)
		}
		if !isValidSHA256Hex(s.SHA256) {
			return fmt.Errorf("manifest: source %q has invalid sha256 %q", s.SourceID, s.SHA256)
		}
		if s.RecordCount < 0 {
			return fmt.Errorf("manifest: source %q has negative record_count %d", s.SourceID, s.RecordCount)
		}
		if s.IsStale() {
			anyStale = true
			if strings.TrimSpace(s.StaleReason) == "" {
				return fmt.Errorf("manifest: stale/cached source %q must set stale_reason", s.SourceID)
			}
			if strings.TrimSpace(s.OriginalSnapshotID) == "" {
				return fmt.Errorf("manifest: stale/cached source %q must set original_snapshot_id", s.SourceID)
			}
		} else if s.StaleReason != "" || s.OriginalSnapshotID != "" {
			return fmt.Errorf("manifest: current non-cached source %q must not set stale_reason or original_snapshot_id", s.SourceID)
		}
		if s.AttributionRequired && strings.TrimSpace(s.AttributionNotice) == "" {
			return fmt.Errorf("manifest: source %q requires attribution but attribution_notice is empty", s.SourceID)
		}
	}

	if anyStale != m.HasStaleSource {
		return fmt.Errorf("manifest: has_stale_source=%v does not match sources (any_stale=%v)", m.HasStaleSource, anyStale)
	}

	seenArtifacts := make(map[string]struct{}, len(m.Artifacts))
	for _, a := range m.Artifacts {
		if strings.TrimSpace(a.Name) == "" {
			return errors.New("manifest: artifact name is required")
		}
		if _, dup := seenArtifacts[a.Name]; dup {
			return fmt.Errorf("manifest: duplicate artifact %q", a.Name)
		}
		seenArtifacts[a.Name] = struct{}{}
		if !isValidSHA256Hex(a.SHA256) {
			return fmt.Errorf("manifest: artifact %q has invalid sha256 %q", a.Name, a.SHA256)
		}
		if a.Bytes < 0 {
			return fmt.Errorf("manifest: artifact %q has negative bytes %d", a.Name, a.Bytes)
		}
	}

	// Verify deterministic content identities (A-01).
	wantDatasetID, err := m.ComputeDatasetID()
	if err != nil {
		return err
	}
	if m.DatasetID != wantDatasetID {
		return fmt.Errorf("manifest: dataset_id mismatch: got %q, want %q", m.DatasetID, wantDatasetID)
	}
	wantEditionID, err := m.ComputeEditionID(wantDatasetID)
	if err != nil {
		return err
	}
	if m.EditionID != wantEditionID {
		return fmt.Errorf("manifest: edition_id mismatch: got %q, want %q", m.EditionID, wantEditionID)
	}

	// Enforce immutable content-addressed edition naming for intel releases (A-07).
	if m.ReleaseType == ReleaseIntel {
		matches := intelEditionTagRE.FindStringSubmatch(m.SnapshotID)
		if matches == nil {
			return fmt.Errorf("manifest: intel snapshot_id %q must match intel-YYYY-MM-DD-<12-hex-edition-id-prefix>", m.SnapshotID)
		}
		if matches[1] != m.EditionID[:12] {
			return fmt.Errorf("manifest: intel snapshot_id hash prefix %q does not match edition_id prefix %q", matches[1], m.EditionID[:12])
		}
	}

	return nil
}

// ValidateForPublication enforces A-06 redistribution permissions.
func (m *Manifest) ValidateForPublication(target PublicationTarget) error {
	if err := m.Validate(); err != nil {
		return err
	}
	if target == TargetInternal {
		return nil
	}
	if target != TargetPublic {
		return fmt.Errorf("manifest: unsupported publication target %q", target)
	}
	for _, s := range m.Sources {
		if s.PublicationStatus != PublicationAllowed {
			return fmt.Errorf("manifest: source %q has publication_status=%s and cannot be included in public artifacts", s.SourceID, s.PublicationStatus)
		}
	}
	return nil
}

// MarshalCanonical finalizes deterministic fields, validates the manifest, and
// returns canonical pretty-printed JSON with a trailing newline.
func (m *Manifest) MarshalCanonical() ([]byte, error) {
	clone := *m
	clone.Sources = append([]SourceProvenance(nil), m.Sources...)
	clone.Artifacts = append([]ArtifactEntry(nil), m.Artifacts...)
	if err := clone.Finalize(); err != nil {
		return nil, err
	}
	if err := clone.Validate(); err != nil {
		return nil, err
	}
	b, err := json.MarshalIndent(&clone, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// ReadManifest loads and validates a manifest.json file from disk.
func ReadManifest(path string) (*Manifest, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("parse manifest %s: %w", path, err)
	}
	if err := m.Validate(); err != nil {
		return nil, err
	}
	return &m, nil
}

// VerifyArtifacts checks that every artifact listed in the manifest exists in
// dir and matches its recorded byte size and SHA-256 digest (AC-011).
func (m *Manifest) VerifyArtifacts(dir string) error {
	for _, a := range m.Artifacts {
		full := filepath.Join(dir, a.Name)
		sum, size, err := HashFile(full)
		if err != nil {
			return fmt.Errorf("verify artifact %s: %w", a.Name, err)
		}
		if size != a.Bytes {
			return fmt.Errorf("artifact %s size mismatch: got %d, want %d", a.Name, size, a.Bytes)
		}
		if sum != a.SHA256 {
			return fmt.Errorf("artifact %s sha256 mismatch: got %s, want %s", a.Name, sum, a.SHA256)
		}
	}
	return nil
}

// HashFile computes the lowercase hex SHA-256 digest and byte size of path.
func HashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()

	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// RIRHeader captures the NRO extended delegated statistics version header.
type RIRHeader struct {
	Version   string
	Registry  string
	Serial    string
	Records   string
	StartDate string
	EndDate   string
	UTCOffset string
}

// ObservedAtRFC3339 converts the RIR header EndDate or Serial prefix into an
// RFC3339 UTC timestamp (YYYY-MM-DDT00:00:00Z).
func (h RIRHeader) ObservedAtRFC3339() string {
	for _, candidate := range []string{h.EndDate, h.Serial} {
		if len(candidate) >= 8 {
			if t, err := time.Parse("20060102", candidate[:8]); err == nil {
				return t.UTC().Format(time.RFC3339)
			}
		}
	}
	return ""
}

// ParseRIRHeader extracts the version header line from a raw RIR delegated file.
func ParseRIRHeader(r io.Reader) (RIRHeader, bool, error) {
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, "|")
		if len(parts) >= 7 && (parts[0] == "2" || strings.HasPrefix(parts[0], "2.")) {
			return RIRHeader{
				Version:   parts[0],
				Registry:  parts[1],
				Serial:    parts[2],
				Records:   parts[3],
				StartDate: parts[4],
				EndDate:   parts[5],
				UTCOffset: parts[6],
			}, true, nil
		}
		return RIRHeader{}, false, nil
	}
	return RIRHeader{}, false, scanner.Err()
}

func validateAcquisitionMode(v AcquisitionMode) error {
	switch v {
	case AcquisitionPrimary, AcquisitionMirror, AcquisitionCache:
		return nil
	default:
		return fmt.Errorf("invalid acquisition_mode %q", v)
	}
}

func validateFreshness(v Freshness) error {
	switch v {
	case FreshnessCurrent, FreshnessStale, FreshnessUnknown:
		return nil
	default:
		return fmt.Errorf("invalid freshness %q", v)
	}
}

func validateValidationStatus(v ValidationStatus) error {
	switch v {
	case ValidationValid, ValidationInvalid, ValidationIncomplete:
		return nil
	default:
		return fmt.Errorf("invalid validation %q", v)
	}
}

func validatePublicationStatus(v PublicationStatus) error {
	switch v {
	case PublicationAllowed, PublicationRestricted, PublicationUnreviewed:
		return nil
	default:
		return fmt.Errorf("invalid publication_status %q", v)
	}
}

func isValidSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}
