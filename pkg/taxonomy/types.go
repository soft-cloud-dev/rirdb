// Package taxonomy defines the multi-dimensional IP network classification
// schema with independent per-dimension confidence (A-04), separate address
// and routing status (A-05), and BYOIP verification rules (A-08).
package taxonomy

import (
	"net/netip"

	"github.com/soft-cloud-dev/rirdb/pkg/specialpurpose"
)

// Infrastructure represents the primary network infrastructure dimension.
type Infrastructure string

const (
	InfraDatacenter Infrastructure = "DATACENTER"
	InfraAccess     Infrastructure = "ACCESS"
	InfraBackbone   Infrastructure = "BACKBONE"
	InfraUnknown    Infrastructure = "UNKNOWN"
)

// AccessType represents subscriber access modality when applicable.
type AccessType string

const (
	AccessResidential AccessType = "RESIDENTIAL"
	AccessMobile      AccessType = "MOBILE"
	AccessBusiness    AccessType = "BUSINESS"
	AccessUnknown     AccessType = "UNKNOWN"
)

// OperatorType represents the institutional role of the network operator.
type OperatorType string

const (
	OperatorISP        OperatorType = "ISP"
	OperatorHosting    OperatorType = "HOSTING"
	OperatorEnterprise OperatorType = "ENTERPRISE"
	OperatorEducation  OperatorType = "EDUCATION"
	OperatorGovernment OperatorType = "GOVERNMENT"
	OperatorUnknown    OperatorType = "UNKNOWN"
)

// EndpointRole represents the observed role of the endpoint within its network.
type EndpointRole string

const (
	RoleServer     EndpointRole = "SERVER"
	RoleSubscriber EndpointRole = "SUBSCRIBER"
	RoleRouter     EndpointRole = "ROUTER"
	RoleRelay      EndpointRole = "RELAY"
	RoleUnknown    EndpointRole = "UNKNOWN"
)

// RoutingStatus represents observed BGP routing state separately from
// classification and IANA address type (A-05).
type RoutingStatus string

const (
	RoutingObserved    RoutingStatus = "OBSERVED"
	RoutingNotObserved RoutingStatus = "NOT_OBSERVED"
	RoutingUnknown     RoutingStatus = "UNKNOWN"
)

// Attribute represents orthogonal overlay or routing properties.
type Attribute string

const (
	AttrCloud         Attribute = "CLOUD"
	AttrCDN           Attribute = "CDN"
	AttrVPN           Attribute = "VPN"
	AttrProxy         Attribute = "PROXY"
	AttrTor           Attribute = "TOR"
	AttrAnycast       Attribute = "ANYCAST"
	AttrShared        Attribute = "SHARED"
	AttrPossibleBYOIP Attribute = "POSSIBLE_BYOIP"
	AttrBYOIP         Attribute = "BYOIP"
)

// Confidence indicates evidence strength for a single classification dimension.
type Confidence string

const (
	ConfidenceHigh   Confidence = "HIGH"
	ConfidenceMedium Confidence = "MEDIUM"
	ConfidenceLow    Confidence = "LOW"
)

// DimensionValue binds a single dimension value to its own independent
// confidence (nil when value is UNKNOWN, per A-04).
type DimensionValue[T ~string] struct {
	Value      T           `json:"value"`
	Confidence *Confidence `json:"confidence"`
}

// KnownDimension builds a dimension value with an explicit confidence level.
func KnownDimension[T ~string](val T, conf Confidence) DimensionValue[T] {
	c := conf
	return DimensionValue[T]{Value: val, Confidence: &c}
}

// UnknownDimension builds an UNKNOWN dimension with null confidence.
func UnknownDimension[T ~string](unknownVal T) DimensionValue[T] {
	return DimensionValue[T]{Value: unknownVal, Confidence: nil}
}

// BYOIPConfirmationSource classifies the provenance of a BYOIP assertion (A-08).
type BYOIPConfirmationSource string

const (
	BYOIPSourceOriginMismatch      BYOIPConfirmationSource = "ORIGIN_MISMATCH"
	BYOIPSourceROA                 BYOIPConfirmationSource = "RPKI_ROA" // RFC 9582: routing auth only, NOT commercial BYOIP proof
	BYOIPSourceProviderAttestation BYOIPConfirmationSource = "PROVIDER_ATTESTATION"
	BYOIPSourceHolderAttestation   BYOIPConfirmationSource = "RESOURCE_HOLDER_ATTESTATION"
)

// ResolveBYOIPAttribute enforces A-08: ROAs (RFC 9582) and holder/origin
// mismatches yield POSSIBLE_BYOIP; confirmed BYOIP requires explicit provider
// or resource-holder corroboration.
func ResolveBYOIPAttribute(sources ...BYOIPConfirmationSource) (Attribute, bool) {
	hasInference := false
	for _, s := range sources {
		switch s {
		case BYOIPSourceProviderAttestation, BYOIPSourceHolderAttestation:
			return AttrBYOIP, true
		case BYOIPSourceOriginMismatch, BYOIPSourceROA:
			hasInference = true
		}
	}
	if hasInference {
		return AttrPossibleBYOIP, true
	}
	return "", false
}

// Evidence records one traceable signal contributing to a classification.
type Evidence struct {
	Source    string `json:"source"`
	Dimension string `json:"dimension,omitempty"`
	Signal    string `json:"signal"`
	Weight    int    `json:"weight"`
	Detail    string `json:"detail,omitempty"`
}

// SpecialPurposeMetadata carries IANA registry details when address_type is
// SPECIAL_PURPOSE or MULTICAST.
type SpecialPurposeMetadata struct {
	Category          specialpurpose.Category `json:"category"`
	Name              string                  `json:"name"`
	Prefix            string                  `json:"prefix"`
	RFC               string                  `json:"rfc"`
	GloballyReachable bool                    `json:"globally_reachable"`
}

// ClassificationRecord is the structured lookup record incorporating A-04 and A-05.
type ClassificationRecord struct {
	IP             string                         `json:"ip"`
	MatchedPrefix  string                         `json:"matched_prefix,omitempty"`
	AddressType    specialpurpose.AddressType     `json:"address_type"`
	RoutingStatus  RoutingStatus                  `json:"routing_status"`
	ShortCircuited bool                           `json:"short_circuited"`
	SpecialPurpose *SpecialPurposeMetadata        `json:"special_purpose,omitempty"`
	Infrastructure DimensionValue[Infrastructure] `json:"infrastructure"`
	AccessType     DimensionValue[AccessType]     `json:"access_type"`
	OperatorType   DimensionValue[OperatorType]   `json:"operator_type"`
	EndpointRole   DimensionValue[EndpointRole]   `json:"endpoint_role"`
	Attributes     []Attribute                    `json:"attributes"`
	Evidence       []Evidence                     `json:"evidence"`
	RulesetVersion string                         `json:"ruleset_version"`
	SnapshotID     string                         `json:"snapshot_id"`
}

// NewAddressInspectionRecord constructs a ClassificationRecord from an IANA
// special-purpose / multicast inspection under an explicit ShortCircuitPolicy.
func NewAddressInspectionRecord(
	addr netip.Addr,
	insp specialpurpose.Inspection,
	policy specialpurpose.ShortCircuitPolicy,
	routing RoutingStatus,
	rulesetVersion, snapshotID string,
) ClassificationRecord {
	rec := ClassificationRecord{
		IP:             addr.String(),
		AddressType:    insp.AddressType,
		RoutingStatus:  routing,
		ShortCircuited: policy.ShouldShortCircuit(insp),
		Infrastructure: UnknownDimension(InfraUnknown),
		AccessType:     UnknownDimension(AccessUnknown),
		OperatorType:   UnknownDimension(OperatorUnknown),
		EndpointRole:   UnknownDimension(RoleUnknown),
		Attributes:     []Attribute{},
		Evidence:       []Evidence{},
		RulesetVersion: rulesetVersion,
		SnapshotID:     snapshotID,
	}
	if insp.Entry != nil {
		rec.MatchedPrefix = insp.Entry.Prefix.String()
		rec.SpecialPurpose = &SpecialPurposeMetadata{
			Category:          insp.Entry.Category,
			Name:              insp.Entry.Name,
			Prefix:            insp.Entry.Prefix.String(),
			RFC:               insp.Entry.RFC,
			GloballyReachable: insp.Entry.GloballyReachable,
		}
		if insp.Entry.Category == specialpurpose.CategorySharedAddressSpace {
			rec.Attributes = append(rec.Attributes, AttrShared)
		}
		rec.Evidence = append(rec.Evidence, Evidence{
			Source:    "iana_special_purpose",
			Dimension: "address_type",
			Signal:    string(insp.Entry.Category),
			Weight:    100,
			Detail:    insp.Entry.RFC,
		})
	}
	return rec
}
