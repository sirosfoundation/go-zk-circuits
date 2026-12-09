// Package sigalg is the signature-algorithm vocabulary of the zk-circuits
// catalog: fully-specified algorithm identifiers (RFC 9864) for the issuer
// and device signatures a circuit proves, plus the deprecated polymorphic
// identifiers that still appear on the wire and how they map to a
// fully-specified one.
//
// The vocabulary is data, not code: algorithms.json in this directory is
// the single source of truth. This package parses and checks it; it holds no
// table of its own. The same bytes are served at /v1/algorithms.json for
// consumers in other languages. See docs/algorithms.md.
package sigalg

import (
	"bytes"
	_ "embed" // algorithms.json
	"encoding/json"
	"errors"
	"fmt"
	"slices"
)

//go:embed algorithms.json
var vocabularyJSON []byte

// Status values of a vocabulary entry.
const (
	// StatusFullySpecified marks an identifier that determines every
	// cryptographic parameter, including the curve (RFC 9864, Section 1).
	StatusFullySpecified = "fully-specified"
	// StatusDeprecatedPolymorphic marks an identifier that needs the key to
	// determine the operation and that RFC 9864 deprecated.
	StatusDeprecatedPolymorphic = "deprecated-polymorphic"
)

// ErrUnknown is returned for an identifier the vocabulary does not contain.
var ErrUnknown = errors.New("unknown signature algorithm")

// ErrDeprecated is returned where a fully-specified identifier is required
// and a deprecated polymorphic one was given.
var ErrDeprecated = errors.New("deprecated polymorphic signature algorithm")

// ErrKeyMismatch is returned when a key's curve does not fit an algorithm.
var ErrKeyMismatch = errors.New("key does not match signature algorithm")

// JWKType is the JWK key type (and curve) an algorithm uses.
type JWKType struct {
	Kty string `json:"kty"`
	Crv string `json:"crv,omitempty"`
}

// COSEKeyType is the COSE_Key type (and curve) an algorithm uses.
type COSEKeyType struct {
	Kty int64  `json:"kty"`
	Crv *int64 `json:"crv,omitempty"`
}

// X509 is the X.509 identifier of an algorithm, where the vocabulary records one.
type X509 struct {
	OID string `json:"oid"`
}

// KeyType describes the key an algorithm uses in each representation. JOSE
// is nil where no JWK curve is registered (the Brainpool curves).
type KeyType struct {
	JOSE *JWKType     `json:"jose"`
	COSE *COSEKeyType `json:"cose"`
	X509 *X509        `json:"x509,omitempty"`
}

// DeFactoJOSE is a JOSE "alg"/"crv" pair in use where IANA registers none:
// the gematik names for the Brainpool curves (BP256R1 with crv BP-256, and
// so on). It is recorded so consumers that meet these names can map them;
// it is not an identifier of this vocabulary, and ResolveJOSE does not
// accept it.
type DeFactoJOSE struct {
	Alg       string `json:"alg"`
	Crv       string `json:"crv"`
	Reference string `json:"reference"`
}

// Algorithm is a fully-specified signature algorithm. ID is the identifier a
// catalog entry names: the COSE name where RFC 9864 registered a new COSE
// name (ESP256 for JOSE ES256), otherwise the name JOSE and COSE share.
type Algorithm struct {
	ID           string            `json:"id"`
	JOSE         string            `json:"jose,omitempty"`
	COSE         *int64            `json:"cose"`
	Family       string            `json:"family"`
	Curve        string            `json:"curve,omitempty"`
	ParameterSet string            `json:"parameterSet,omitempty"`
	Hash         string            `json:"hash,omitempty"`
	Key          KeyType           `json:"key"`
	DeFactoJOSE  *DeFactoJOSE      `json:"deFactoJose,omitempty"`
	Status       string            `json:"status"`
	Registry     map[string]string `json:"registry"`
	References   []string          `json:"references"`
	Notes        string            `json:"notes,omitempty"`
}

// Deprecated is a deprecated polymorphic identifier. It is never a valid
// catalog value; it is recognized only to map a wire-level header plus the
// key's curve to a fully-specified Algorithm (see Vocabulary.ResolveCOSE).
type Deprecated struct {
	Name       string   `json:"name"`
	JOSE       string   `json:"jose,omitempty"`
	COSE       *int64   `json:"cose"`
	Family     string   `json:"family"`
	Hash       string   `json:"hash,omitempty"`
	Status     string   `json:"status"`
	Curves     []string `json:"curves"`
	References []string `json:"references"`
}

// Vocabulary is the parsed algorithms.json.
type Vocabulary struct {
	Vocabulary  string            `json:"vocabulary"`
	Version     int               `json:"version"`
	Description string            `json:"description"`
	Sources     map[string]string `json:"sources"`
	Checked     string            `json:"checked"`
	Algorithms  []Algorithm       `json:"algorithms"`
	Deprecated  []Deprecated      `json:"deprecated"`
}

// VocabularyJSON returns a copy of the embedded algorithms.json bytes.
func VocabularyJSON() []byte {
	return bytes.Clone(vocabularyJSON)
}

var defaultVocabulary = mustParse(vocabularyJSON)

func mustParse(data []byte) *Vocabulary {
	v, err := Parse(data)
	if err != nil {
		panic("sigalg: embedded algorithms.json is invalid: " + err.Error())
	}
	return v
}

// Default returns the embedded vocabulary.
func Default() *Vocabulary { return defaultVocabulary }

// Parse decodes a vocabulary document strictly (unknown members are refused)
// and checks it is internally consistent.
func Parse(data []byte) (*Vocabulary, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var v Vocabulary
	if err := dec.Decode(&v); err != nil {
		return nil, fmt.Errorf("decode vocabulary: %w", err)
	}
	if err := v.check(); err != nil {
		return nil, err
	}
	return &v, nil
}

// registeredNames tracks the JOSE names and COSE values already claimed
// while checking a vocabulary, so no identifier names two entries.
type registeredNames struct {
	ids  map[string]bool
	jose map[string]string
	cose map[int64]string
}

func (n *registeredNames) claim(owner, jose string, cose *int64) error {
	if jose == "" && cose == nil {
		return fmt.Errorf("%q has neither a JOSE name nor a COSE value", owner)
	}
	if jose != "" {
		if prev, dup := n.jose[jose]; dup {
			return fmt.Errorf("JOSE name %q is used by %q and %q", jose, prev, owner)
		}
		n.jose[jose] = owner
	}
	if cose != nil {
		if prev, dup := n.cose[*cose]; dup {
			return fmt.Errorf("COSE value %d is used by %q and %q", *cose, prev, owner)
		}
		n.cose[*cose] = owner
	}
	return nil
}

func (v *Vocabulary) check() error {
	if v.Version != 1 {
		return fmt.Errorf("unknown vocabulary version %d", v.Version)
	}
	names := &registeredNames{ids: map[string]bool{}, jose: map[string]string{}, cose: map[int64]string{}}
	for i := range v.Algorithms {
		if err := checkAlgorithm(&v.Algorithms[i], names); err != nil {
			return err
		}
	}
	// De-facto JOSE names must not shadow a registered name or each other.
	for i := range v.Algorithms {
		if err := checkDeFactoJOSE(&v.Algorithms[i], names); err != nil {
			return err
		}
	}
	for i := range v.Deprecated {
		if err := v.checkDeprecated(&v.Deprecated[i], names); err != nil {
			return err
		}
	}
	return nil
}

func checkAlgorithm(a *Algorithm, names *registeredNames) error {
	if a.ID == "" || names.ids[a.ID] {
		return fmt.Errorf("algorithm id %q is empty or duplicated", a.ID)
	}
	names.ids[a.ID] = true
	if a.Status != StatusFullySpecified {
		return fmt.Errorf("algorithm %q: status %q, want %q", a.ID, a.Status, StatusFullySpecified)
	}
	if a.Family == "" || len(a.References) == 0 {
		return fmt.Errorf("algorithm %q: family and references are required", a.ID)
	}
	if a.Key.JOSE == nil && a.Key.COSE == nil {
		return fmt.Errorf("algorithm %q: no key type", a.ID)
	}
	return names.claim(a.ID, a.JOSE, a.COSE)
}

func checkDeFactoJOSE(a *Algorithm, names *registeredNames) error {
	d := a.DeFactoJOSE
	if d == nil {
		return nil
	}
	if a.JOSE != "" || d.Alg == "" || d.Crv == "" || d.Reference == "" {
		return fmt.Errorf("algorithm %q: deFactoJose needs alg, crv and reference, and only where no JOSE name is registered", a.ID)
	}
	if prev, dup := names.jose[d.Alg]; dup {
		return fmt.Errorf("de-facto JOSE name %q of %q is also used by %q", d.Alg, a.ID, prev)
	}
	names.jose[d.Alg] = a.ID
	return nil
}

func (v *Vocabulary) checkDeprecated(d *Deprecated, names *registeredNames) error {
	if d.Name == "" || names.ids[d.Name] {
		return fmt.Errorf("deprecated name %q is empty or is also a fully-specified id", d.Name)
	}
	if d.Status != StatusDeprecatedPolymorphic {
		return fmt.Errorf("deprecated %q: status %q, want %q", d.Name, d.Status, StatusDeprecatedPolymorphic)
	}
	if err := names.claim(d.Name, d.JOSE, d.COSE); err != nil {
		return err
	}
	if len(d.Curves) == 0 {
		return fmt.Errorf("deprecated %q: no curves", d.Name)
	}
	for _, crv := range d.Curves {
		if _, err := v.resolveDeprecated(d, crv); err != nil {
			return fmt.Errorf("deprecated %q: %w", d.Name, err)
		}
	}
	return nil
}

// Lookup returns the fully-specified algorithm with the given id. A
// deprecated polymorphic name (EdDSA, or a COSE ES256/ES384/ES512 name) is
// refused with ErrDeprecated, and the error names the fully-specified
// replacement where there is a single one.
func (v *Vocabulary) Lookup(id string) (*Algorithm, error) {
	for i := range v.Algorithms {
		if v.Algorithms[i].ID == id {
			return &v.Algorithms[i], nil
		}
	}
	for i := range v.Deprecated {
		d := &v.Deprecated[i]
		if d.Name == id || (d.JOSE != "" && d.JOSE == id) {
			return nil, fmt.Errorf("%w: %q (%s); name a fully-specified id instead: %s",
				ErrDeprecated, id, describeDeprecated(d), v.replacements(d))
		}
	}
	return nil, fmt.Errorf("%w: %q", ErrUnknown, id)
}

// ByJOSE returns the fully-specified algorithm with the JOSE "alg" name.
// Deprecated names (EdDSA) are refused with ErrDeprecated: use ResolveJOSE
// with the key's curve to map them.
func (v *Vocabulary) ByJOSE(name string) (*Algorithm, error) {
	return v.ResolveJOSE(name, "")
}

// ResolveJOSE maps a JOSE "alg" plus the JWK "crv" of the key to a
// fully-specified algorithm. jwkCrv may be empty for a fully-specified alg;
// when given it must match the algorithm's curve. A deprecated polymorphic
// alg (EdDSA) resolves only with a curve its vocabulary entry lists.
func (v *Vocabulary) ResolveJOSE(alg, jwkCrv string) (*Algorithm, error) {
	if alg == "" {
		return nil, fmt.Errorf("%w: empty JOSE alg", ErrUnknown)
	}
	for i := range v.Algorithms {
		a := &v.Algorithms[i]
		if a.JOSE != alg { // alg is non-empty, so entries without a JOSE name never match
			continue
		}
		if jwkCrv != "" && !a.hasJWKCurve(jwkCrv) {
			return nil, fmt.Errorf("%w: JOSE %q with crv %q", ErrKeyMismatch, alg, jwkCrv)
		}
		return a, nil
	}
	for i := range v.Deprecated {
		d := &v.Deprecated[i]
		if d.JOSE != alg {
			continue
		}
		if jwkCrv == "" {
			return nil, fmt.Errorf("%w: JOSE %q needs the key's crv to resolve", ErrDeprecated, alg)
		}
		curve, ok := v.curveOfJWK(jwkCrv)
		if !ok {
			return nil, fmt.Errorf("%w: JOSE %q with crv %q", ErrKeyMismatch, alg, jwkCrv)
		}
		return v.resolveDeprecated(d, curve)
	}
	return nil, fmt.Errorf("%w: JOSE %q", ErrUnknown, alg)
}

// ByCOSE returns the fully-specified algorithm with the COSE "alg" value.
// Deprecated values (-7, -35, -36, -8) are refused with ErrDeprecated: use
// ResolveCOSE with the key's curve to map them.
func (v *Vocabulary) ByCOSE(value int64) (*Algorithm, error) {
	return v.ResolveCOSE(value, nil)
}

// ResolveCOSE maps a COSE "alg" value plus the COSE_Key "crv" of the key to
// a fully-specified algorithm. crv may be nil for a fully-specified alg;
// when given it must match the algorithm's curve. A deprecated polymorphic
// alg resolves only with a curve its vocabulary entry lists: the result is
// the algorithm of the same family and hash on that curve. For example an
// mdoc IssuerAuth protected header {1: -7} signed with a P-256 key (crv 1)
// resolves to ESP256; with a P-384 key it is refused.
func (v *Vocabulary) ResolveCOSE(alg int64, crv *int64) (*Algorithm, error) {
	for i := range v.Algorithms {
		a := &v.Algorithms[i]
		if a.COSE == nil || *a.COSE != alg {
			continue
		}
		if crv != nil && !a.hasCOSECurve(*crv) {
			return nil, fmt.Errorf("%w: COSE %d with crv %d", ErrKeyMismatch, alg, *crv)
		}
		return a, nil
	}
	for i := range v.Deprecated {
		d := &v.Deprecated[i]
		if d.COSE == nil || *d.COSE != alg {
			continue
		}
		if crv == nil {
			return nil, fmt.Errorf("%w: COSE %d needs the key's crv to resolve", ErrDeprecated, alg)
		}
		curve, ok := v.curveOfCOSE(*crv)
		if !ok {
			return nil, fmt.Errorf("%w: COSE %d with crv %d", ErrKeyMismatch, alg, *crv)
		}
		return v.resolveDeprecated(d, curve)
	}
	return nil, fmt.Errorf("%w: COSE %d", ErrUnknown, alg)
}

// hasJWKCurve reports whether a's JWK key type names the curve crv.
func (a *Algorithm) hasJWKCurve(crv string) bool {
	return a.Key.JOSE != nil && a.Key.JOSE.Crv == crv
}

// hasCOSECurve reports whether a's COSE key type names the curve crv.
func (a *Algorithm) hasCOSECurve(crv int64) bool {
	return a.Key.COSE != nil && a.Key.COSE.Crv != nil && *a.Key.COSE.Crv == crv
}

// resolveDeprecated returns the single fully-specified algorithm with d's
// family and hash on curve, if d lists curve.
func (v *Vocabulary) resolveDeprecated(d *Deprecated, curve string) (*Algorithm, error) {
	if !slices.Contains(d.Curves, curve) {
		return nil, fmt.Errorf("%w: %s is not defined on curve %q", ErrKeyMismatch, describeDeprecated(d), curve)
	}
	var found *Algorithm
	for i := range v.Algorithms {
		a := &v.Algorithms[i]
		if a.Family == d.Family && a.Hash == d.Hash && a.Curve == curve {
			if found != nil {
				return nil, fmt.Errorf("%s on %q resolves to both %q and %q", describeDeprecated(d), curve, found.ID, a.ID)
			}
			found = a
		}
	}
	if found == nil {
		return nil, fmt.Errorf("%w: %s on %q has no fully-specified algorithm", ErrUnknown, describeDeprecated(d), curve)
	}
	return found, nil
}

func (v *Vocabulary) replacements(d *Deprecated) string {
	var out []string
	for _, crv := range d.Curves {
		if a, err := v.resolveDeprecated(d, crv); err == nil {
			out = append(out, fmt.Sprintf("%s (%s)", a.ID, crv))
		}
	}
	return fmt.Sprint(out)
}

func (v *Vocabulary) curveOfJWK(crv string) (string, bool) {
	for i := range v.Algorithms {
		k := v.Algorithms[i].Key.JOSE
		if k != nil && k.Crv == crv {
			return v.Algorithms[i].Curve, true
		}
	}
	return "", false
}

func (v *Vocabulary) curveOfCOSE(crv int64) (string, bool) {
	for i := range v.Algorithms {
		k := v.Algorithms[i].Key.COSE
		if k != nil && k.Crv != nil && *k.Crv == crv {
			return v.Algorithms[i].Curve, true
		}
	}
	return "", false
}

func describeDeprecated(d *Deprecated) string {
	switch {
	case d.JOSE != "" && d.COSE != nil:
		return fmt.Sprintf("JOSE %q / COSE %d", d.JOSE, *d.COSE)
	case d.COSE != nil:
		return fmt.Sprintf("COSE %s (%d)", d.Name, *d.COSE)
	default:
		return fmt.Sprintf("JOSE %q", d.JOSE)
	}
}
