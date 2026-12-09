package catalog

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"time"

	"github.com/sirosfoundation/go-zk-circuits/pkg/sigalg"
)

// idPattern enforces spec §2.3: [A-Za-z0-9._-], 1-128 chars — safe as a path
// segment and a filename on every platform.
var idPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// aliasPattern is idPattern plus ":" so an alias can be a URN such as
// urn:circuits:longfellow:nym_auth:v1. ":" is legal in a URL path segment, and
// aliases are only ever looked up in memory, never used as filenames.
var aliasPattern = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// proofSystemPattern restricts proofSystem to the id charset.
var proofSystemPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

// hashPattern enforces "sha256:<64 lowercase hex>" (spec §2.6).
var hashPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// ValidateManifest checks the envelope and every entry against the schema
// rules in spec §2, plus the cross-entry uniqueness rule for ids/aliases
// (§2.3: an alias MUST NOT collide with another entry's id or alias).
// It does not check filesystem consistency (hash-matches-bytes, orphaned
// artifacts) — that is circuitctl verify's job (spec §5.3), which calls this
// first and then layers filesystem checks on top.
func ValidateManifest(m *Manifest) error {
	if m.ManifestVersion != ManifestVersion {
		return fmt.Errorf("unknown manifestVersion %d (this build understands %d)", m.ManifestVersion, ManifestVersion)
	}
	if m.Catalog != CatalogName {
		return fmt.Errorf("catalog field is %q, expected %q", m.Catalog, CatalogName)
	}
	if _, err := time.Parse(time.RFC3339, m.GeneratedAt); err != nil {
		return fmt.Errorf("generatedAt %q is not RFC3339: %w", m.GeneratedAt, err)
	}

	seen := map[string]string{} // id/alias -> owning entry id, for collision detection
	for i := range m.Circuits {
		e := &m.Circuits[i]
		if err := ValidateEntry(e); err != nil {
			return fmt.Errorf("entry %q: %w", e.ID, err)
		}
		if owner, exists := seen[e.ID]; exists {
			return fmt.Errorf("id %q collides with an id/alias already used by %q", e.ID, owner)
		}
		seen[e.ID] = e.ID
		for _, alias := range e.Aliases {
			if owner, exists := seen[alias]; exists {
				return fmt.Errorf("alias %q of %q collides with an id/alias already used by %q", alias, e.ID, owner)
			}
			seen[alias] = e.ID
		}
	}
	return nil
}

// ValidateEntry checks a single CircuitDescriptor against spec §2.4's field rules.
func ValidateEntry(e *CircuitDescriptor) error {
	if !idPattern.MatchString(e.ID) {
		return fmt.Errorf("id %q does not match %s", e.ID, idPattern.String())
	}
	for _, alias := range e.Aliases {
		if !aliasPattern.MatchString(alias) {
			return fmt.Errorf("alias %q does not match %s", alias, aliasPattern.String())
		}
	}
	if e.ProofSystem != "" && !proofSystemPattern.MatchString(e.ProofSystem) {
		return fmt.Errorf("proofSystem %q does not match %s", e.ProofSystem, proofSystemPattern.String())
	}
	if e.System == "" {
		return fmt.Errorf("system is required")
	}
	if e.SystemVersion == "" {
		return fmt.Errorf("systemVersion is required")
	}
	switch e.Status {
	case StatusActive, StatusDeprecated, StatusRevoked:
	default:
		return fmt.Errorf("status %q is not one of active|deprecated|revoked", e.Status)
	}
	if e.Status != StatusActive && e.DeprecatedAt == "" {
		return fmt.Errorf("deprecatedAt is required when status is %q", e.Status)
	}
	if e.DeprecatedAt != "" {
		if _, err := time.Parse(time.RFC3339, e.DeprecatedAt); err != nil {
			return fmt.Errorf("deprecatedAt %q is not RFC3339: %w", e.DeprecatedAt, err)
		}
	}
	if _, err := time.Parse(time.RFC3339, e.PublishedAt); err != nil {
		return fmt.Errorf("publishedAt %q is not RFC3339: %w", e.PublishedAt, err)
	}
	if err := validateAlgorithms(e); err != nil {
		return err
	}
	if err := validateParams(e.Params); err != nil {
		return fmt.Errorf("params: %w", err)
	}
	if err := validateVegaParams(e); err != nil {
		return fmt.Errorf("params: %w", err)
	}
	if e.Capabilities != nil {
		if err := ValidateCapabilities(e.Capabilities); err != nil {
			return fmt.Errorf("capabilities: %w", err)
		}
	}
	if e.Artifact != nil {
		if err := validateArtifact(e.Artifact); err != nil {
			return fmt.Errorf("artifact: %w", err)
		}
	}
	if e.Source != nil {
		if err := validateSource(e.Source); err != nil {
			return fmt.Errorf("source: %w", err)
		}
	}
	return nil
}

// validateParams enforces spec §2.2: scalar values only (string, number, bool) — no nested objects or arrays.
func validateParams(params map[string]any) error {
	for k, v := range params {
		switch v.(type) {
		case string, bool, float64, int, int64:
			// scalar, fine
		default:
			return fmt.Errorf("param %q has non-scalar value of type %T (only string/number/boolean allowed)", k, v)
		}
	}
	return nil
}

// validateVegaParams requires every published, non-revoked vega-mc entry to
// declare saltBytes: the length of the mdoc IssuerSignedItem "random" salt
// the circuit build was compiled for (zk-cred-vega's DIGEST_ID_OFFSET_BYTES
// hardcodes it). A mismatching issuer fails every claim with
// InvalidSumcheckProof, so consumers must be able to resolve it from the
// catalog rather than a hand-copied number.
func validateVegaParams(e *CircuitDescriptor) error {
	if e.System != "vega-mc" || !e.Published || e.Status == StatusRevoked {
		return nil
	}
	v, ok := e.Params["saltBytes"]
	if !ok {
		return fmt.Errorf("saltBytes is required for published vega-mc entries")
	}
	var n int64
	switch t := v.(type) {
	case string:
		parsed, err := strconv.ParseInt(t, 10, 64)
		if err != nil {
			return fmt.Errorf("saltBytes %q is not a decimal integer", t)
		}
		n = parsed
	case float64:
		if t != math.Trunc(t) || t > math.MaxInt32 || t < math.MinInt32 {
			return fmt.Errorf("saltBytes %v is not an integer", t)
		}
		n = int64(t)
	case int:
		n = int64(t)
	case int64:
		n = t
	default:
		return fmt.Errorf("saltBytes has unsupported type %T", v)
	}
	if n <= 0 {
		return fmt.Errorf("saltBytes must be positive, got %d", n)
	}
	return nil
}

func validateArtifact(a *Artifact) error {
	if a.URL == "" {
		return fmt.Errorf("url is required")
	}
	if !hashPattern.MatchString(a.Hash) {
		return fmt.Errorf("hash %q does not match sha256:<64 lowercase hex>", a.Hash)
	}
	if a.Size <= 0 {
		return fmt.Errorf("size must be positive")
	}
	switch a.Compression {
	case CompressionZstd, CompressionNone:
	default:
		return fmt.Errorf("compression %q is not zstd|none", a.Compression)
	}
	if a.MediaType == "" {
		return fmt.Errorf("mediaType is required")
	}
	if a.Uncompressed != nil {
		if !hashPattern.MatchString(a.Uncompressed.Hash) {
			return fmt.Errorf("uncompressed.hash %q does not match sha256:<64 lowercase hex>", a.Uncompressed.Hash)
		}
		if a.Uncompressed.Size <= 0 {
			return fmt.Errorf("uncompressed.size must be positive")
		}
	}
	return nil
}

func validateSource(s *Source) error {
	if s.Origin == "" {
		return fmt.Errorf("origin is required")
	}
	for i, v := range s.VerifiedBy {
		if v.Tool == "" || v.ToolVersion == "" || v.VerifierIdentity == "" {
			return fmt.Errorf("verifiedBy[%d]: tool, toolVersion, and verifierIdentity are all required", i)
		}
		if _, err := time.Parse(time.RFC3339, v.Date); err != nil {
			return fmt.Errorf("verifiedBy[%d].date %q is not RFC3339: %w", i, v.Date, err)
		}
		switch v.Result {
		case ResultAccepted, ResultRejected:
		default:
			return fmt.Errorf("verifiedBy[%d].result %q is not accepted|rejected", i, v.Result)
		}
	}
	return nil
}

// validateAlgorithms requires issuerAlg and deviceAlg on every entry, each a
// fully-specified identifier from the pkg/sigalg vocabulary. Unknown and
// deprecated polymorphic identifiers (EdDSA, COSE ES256/ES384/ES512) are
// refused. The deprecated params["curve"], when present, must name the
// curve of both algorithms, so a consumer that still reads it cannot be
// told a different curve than the one the entry declares.
func validateAlgorithms(e *CircuitDescriptor) error {
	vocab := sigalg.Default()
	issuer, err := lookupAlg(vocab, "issuerAlg", e.IssuerAlg)
	if err != nil {
		return err
	}
	device, err := lookupAlg(vocab, "deviceAlg", e.DeviceAlg)
	if err != nil {
		return err
	}
	raw, ok := e.Params["curve"]
	if !ok {
		return nil
	}
	curve, isString := raw.(string)
	if !isString {
		return fmt.Errorf("params: curve (deprecated) must be a string, got %T", raw)
	}
	if curve != issuer.Curve || curve != device.Curve {
		return fmt.Errorf("params: curve (deprecated) is %q but issuerAlg %s is on %q and deviceAlg %s is on %q; omit curve for an entry whose keys are not both on one curve",
			curve, issuer.ID, issuer.Curve, device.ID, device.Curve)
	}
	return nil
}

func lookupAlg(vocab *sigalg.Vocabulary, field, id string) (*sigalg.Algorithm, error) {
	if id == "" {
		return nil, fmt.Errorf("%s is required (a fully-specified signature algorithm id, see docs/algorithms.md)", field)
	}
	a, err := vocab.Lookup(id)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", field, err)
	}
	return a, nil
}
