package sigalg

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func i64(v int64) *int64 { return &v }

func TestEmbeddedVocabularyParses(t *testing.T) {
	v, err := Parse(VocabularyJSON())
	require.NoError(t, err)
	require.Equal(t, "siros-signature-algorithms", v.Vocabulary)
	require.Same(t, defaultVocabulary, Default())
}

// TestVocabularyMatchesRegistries pins each identifier's JOSE name, COSE
// value, curve and key type as the primary sources give them (RFC 9864
// Tables 1-2, RFC 9964 Section 8, RFC 8812, RFC 8230, RFC 7518, and the IANA
// COSE/JOSE registries, checked 2026-12-09). A change to algorithms.json
// that alters any of these fails here.
func TestVocabularyMatchesRegistries(t *testing.T) {
	type want struct {
		jose   string
		cose   int64
		family string
		curve  string
		hash   string
		jwkKty string
		jwkCrv string
		coseKt int64
		coseCr int64 // 0 = no crv
	}
	cases := map[string]want{
		"ESP256":    {"ES256", -9, "ecdsa", "P-256", "SHA-256", "EC", "P-256", 2, 1},
		"ESP384":    {"ES384", -51, "ecdsa", "P-384", "SHA-384", "EC", "P-384", 2, 2},
		"ESP512":    {"ES512", -52, "ecdsa", "P-521", "SHA-512", "EC", "P-521", 2, 3},
		"ES256K":    {"ES256K", -47, "ecdsa", "secp256k1", "SHA-256", "EC", "secp256k1", 2, 8},
		"ESB256":    {"", -265, "ecdsa", "brainpoolP256r1", "SHA-256", "", "", 2, 256},
		"ESB320":    {"", -266, "ecdsa", "brainpoolP320r1", "SHA-384", "", "", 2, 257},
		"ESB384":    {"", -267, "ecdsa", "brainpoolP384r1", "SHA-384", "", "", 2, 258},
		"ESB512":    {"", -268, "ecdsa", "brainpoolP512r1", "SHA-512", "", "", 2, 259},
		"Ed25519":   {"Ed25519", -19, "eddsa", "Ed25519", "", "OKP", "Ed25519", 1, 6},
		"Ed448":     {"Ed448", -53, "eddsa", "Ed448", "", "OKP", "Ed448", 1, 7},
		"RS256":     {"RS256", -257, "rsassa-pkcs1-v1_5", "", "SHA-256", "RSA", "", 3, 0},
		"RS384":     {"RS384", -258, "rsassa-pkcs1-v1_5", "", "SHA-384", "RSA", "", 3, 0},
		"RS512":     {"RS512", -259, "rsassa-pkcs1-v1_5", "", "SHA-512", "RSA", "", 3, 0},
		"PS256":     {"PS256", -37, "rsassa-pss", "", "SHA-256", "RSA", "", 3, 0},
		"PS384":     {"PS384", -38, "rsassa-pss", "", "SHA-384", "RSA", "", 3, 0},
		"PS512":     {"PS512", -39, "rsassa-pss", "", "SHA-512", "RSA", "", 3, 0},
		"ML-DSA-44": {"ML-DSA-44", -48, "ml-dsa", "", "", "AKP", "", 7, 0},
		"ML-DSA-65": {"ML-DSA-65", -49, "ml-dsa", "", "", "AKP", "", 7, 0},
		"ML-DSA-87": {"ML-DSA-87", -50, "ml-dsa", "", "", "AKP", "", 7, 0},
	}
	v := Default()
	require.Len(t, v.Algorithms, len(cases))
	for id, w := range cases {
		a, err := v.Lookup(id)
		require.NoError(t, err, id)
		require.Equal(t, w.jose, a.JOSE, id)
		require.Equal(t, w.cose, *a.COSE, id)
		require.Equal(t, w.family, a.Family, id)
		require.Equal(t, w.curve, a.Curve, id)
		require.Equal(t, w.hash, a.Hash, id)
		if w.jwkKty == "" {
			require.Nil(t, a.Key.JOSE, id)
		} else {
			require.Equal(t, JWKType{Kty: w.jwkKty, Crv: w.jwkCrv}, *a.Key.JOSE, id)
		}
		require.Equal(t, w.coseKt, a.Key.COSE.Kty, id)
		if w.coseCr == 0 {
			require.Nil(t, a.Key.COSE.Crv, id)
		} else {
			require.Equal(t, w.coseCr, *a.Key.COSE.Crv, id)
		}
		require.Equal(t, StatusFullySpecified, a.Status, id)
	}
	for id, oid := range map[string]string{
		"ML-DSA-44": "2.16.840.1.101.3.4.3.17",
		"ML-DSA-65": "2.16.840.1.101.3.4.3.18",
		"ML-DSA-87": "2.16.840.1.101.3.4.3.19",
	} {
		a, err := v.Lookup(id)
		require.NoError(t, err)
		require.Equal(t, oid, a.Key.X509.OID, "RFC 9881 Section 2")
		require.Equal(t, id, a.ParameterSet)
	}

	dep := map[string]struct {
		jose   string
		cose   int64
		curves []string
	}{
		"ES256": {"", -7, []string{"P-256", "brainpoolP256r1"}},
		"ES384": {"", -35, []string{"P-384", "brainpoolP320r1", "brainpoolP384r1"}},
		"ES512": {"", -36, []string{"P-521", "brainpoolP512r1"}},
		"EdDSA": {"EdDSA", -8, []string{"Ed25519", "Ed448"}},
	}
	require.Len(t, v.Deprecated, len(dep))
	for _, d := range v.Deprecated {
		w, ok := dep[d.Name]
		require.True(t, ok, d.Name)
		require.Equal(t, w.jose, d.JOSE, d.Name)
		require.Equal(t, w.cose, *d.COSE, d.Name)
		require.Equal(t, w.curves, d.Curves, d.Name)
		require.Equal(t, StatusDeprecatedPolymorphic, d.Status, d.Name)
	}
}

// TestBrainpoolDeFactoJOSENames pins the gematik JOSE names
// (github.com/gematik/zero-lab/go/brainpool v1.2.0, josebp/alg.go): IANA
// registers no JOSE name for any Brainpool curve, so they are recorded as
// data only and are neither vocabulary ids nor accepted by ResolveJOSE.
func TestBrainpoolDeFactoJOSENames(t *testing.T) {
	v := Default()
	for id, w := range map[string][2]string{
		"ESB256": {"BP256R1", "BP-256"},
		"ESB384": {"BP384R1", "BP-384"},
		"ESB512": {"BP512R1", "BP-512"},
	} {
		a, err := v.Lookup(id)
		require.NoError(t, err)
		require.NotNil(t, a.DeFactoJOSE, id)
		require.Equal(t, w[0], a.DeFactoJOSE.Alg, id)
		require.Equal(t, w[1], a.DeFactoJOSE.Crv, id)
		require.Empty(t, a.JOSE, id)
		_, err = v.Lookup(w[0])
		require.ErrorIs(t, err, ErrUnknown, w[0])
		_, err = v.ResolveJOSE(w[0], w[1])
		require.ErrorIs(t, err, ErrUnknown, w[0])
	}
	esb320, err := v.Lookup("ESB320")
	require.NoError(t, err)
	require.Nil(t, esb320.DeFactoJOSE, "the gematik library has no P320r1 name")
}

func TestLookupRefusesUnknownAndDeprecated(t *testing.T) {
	v := Default()
	for _, id := range []string{"", "P-256", "es256", "ESP256 ", "ES256P", "HS256", "none", "ML-DSA"} {
		_, err := v.Lookup(id)
		require.ErrorIs(t, err, ErrUnknown, "%q", id)
	}
	for id, replacement := range map[string]string{
		"ES256": "ESP256", "ES384": "ESP384", "ES512": "ESP512", "EdDSA": "Ed25519",
	} {
		_, err := v.Lookup(id)
		require.ErrorIs(t, err, ErrDeprecated, id)
		require.ErrorContains(t, err, replacement, id)
	}
}

func TestResolveCOSE(t *testing.T) {
	v := Default()
	cases := []struct {
		alg  int64
		crv  *int64
		want string
	}{
		{-9, nil, "ESP256"},
		{-9, i64(1), "ESP256"},
		{-51, nil, "ESP384"},
		{-7, i64(1), "ESP256"},     // mdoc IssuerAuth {1:-7}, P-256 key
		{-7, i64(256), "ESB256"},   // ISO/IEC 18013-5: ES256 with brainpoolP256r1
		{-35, i64(2), "ESP384"},    // ES384 with P-384
		{-35, i64(257), "ESB320"},  // ES384 with brainpoolP320r1
		{-35, i64(258), "ESB384"},  // ES384 with brainpoolP384r1
		{-36, i64(3), "ESP512"},    // ES512 with P-521
		{-36, i64(259), "ESB512"},  // ES512 with brainpoolP512r1
		{-8, i64(6), "Ed25519"},    // EdDSA with Ed25519
		{-8, i64(7), "Ed448"},      // EdDSA with Ed448
		{-257, nil, "RS256"},       // RSA: key size comes from the key
		{-48, nil, "ML-DSA-44"},    // AKP keys carry no crv
		{-47, i64(8), "ES256K"},    // secp256k1
		{-19, i64(6), "Ed25519"},   // fully specified
		{-53, nil, "Ed448"},        // fully specified
		{-266, i64(257), "ESB320"}, // fully specified
	}
	for _, c := range cases {
		a, err := v.ResolveCOSE(c.alg, c.crv)
		require.NoError(t, err, "alg %d", c.alg)
		require.Equal(t, c.want, a.ID, "alg %d", c.alg)
	}

	refused := []struct {
		alg  int64
		crv  *int64
		want error
	}{
		{-7, nil, ErrDeprecated},       // polymorphic without a key
		{-8, nil, ErrDeprecated},       // polymorphic without a key
		{-7, i64(2), ErrKeyMismatch},   // ES256 on P-384: no fully-specified id
		{-7, i64(8), ErrKeyMismatch},   // ES256 on secp256k1: not defined by RFC 9053 or 18013-5
		{-35, i64(1), ErrKeyMismatch},  // ES384 on P-256
		{-8, i64(1), ErrKeyMismatch},   // EdDSA on P-256
		{-7, i64(999), ErrKeyMismatch}, // unknown crv
		{-9, i64(2), ErrKeyMismatch},   // ESP256 with a P-384 key
		{-48, i64(1), ErrKeyMismatch},  // ML-DSA with a crv
		{-65535, nil, ErrUnknown},      // RS1 is not in the vocabulary
		{0, nil, ErrUnknown},
	}
	for _, c := range refused {
		_, err := v.ResolveCOSE(c.alg, c.crv)
		require.ErrorIs(t, err, c.want, "alg %d", c.alg)
	}
	_, err := v.ByCOSE(-7)
	require.ErrorIs(t, err, ErrDeprecated)
}

func TestResolveJOSE(t *testing.T) {
	v := Default()
	for _, c := range []struct{ alg, crv, want string }{
		{"ES256", "", "ESP256"},
		{"ES256", "P-256", "ESP256"},
		{"ES384", "P-384", "ESP384"},
		{"ES512", "P-521", "ESP512"},
		{"ES256K", "secp256k1", "ES256K"},
		{"EdDSA", "Ed25519", "Ed25519"},
		{"EdDSA", "Ed448", "Ed448"},
		{"Ed25519", "", "Ed25519"},
		{"PS384", "", "PS384"},
		{"ML-DSA-87", "", "ML-DSA-87"},
	} {
		a, err := v.ResolveJOSE(c.alg, c.crv)
		require.NoError(t, err, c.alg)
		require.Equal(t, c.want, a.ID, c.alg)
	}
	for _, c := range []struct {
		alg, crv string
		want     error
	}{
		{"EdDSA", "", ErrDeprecated},
		{"EdDSA", "P-256", ErrKeyMismatch},
		{"EdDSA", "X25519", ErrKeyMismatch},
		{"ES256", "P-384", ErrKeyMismatch},
		{"", "", ErrUnknown},       // a missing alg never matches an entry without a JOSE name (ESB*)
		{"", "BP-256", ErrUnknown}, // nor with a curve
		{"", "P-256", ErrUnknown},  // nor with a registered curve
		{"ESP256", "", ErrUnknown}, // ESP256 is a COSE name; JOSE keeps ES256
		{"ESB256", "", ErrUnknown}, // no JOSE registration
		{"HS256", "", ErrUnknown},
		{"none", "", ErrUnknown},
	} {
		_, err := v.ResolveJOSE(c.alg, c.crv)
		require.ErrorIs(t, err, c.want, "%s/%s", c.alg, c.crv)
	}
	_, err := v.ByJOSE("EdDSA")
	require.ErrorIs(t, err, ErrDeprecated)
	_, err = v.ByJOSE("")
	require.ErrorIs(t, err, ErrUnknown)
}

// rfcExamples is testdata/rfc-examples.json: headers and keys copied
// programmatically from the RFCs' own examples.
type rfcExamples struct {
	COSE []struct {
		Source       string `json:"source"`
		ProtectedHex string `json:"protectedHex"`
		KeyKty       int64  `json:"keyKty"`
		KeyCrv       int64  `json:"keyCrv"`
		Want         string `json:"want"`
	} `json:"cose"`
	JOSE []struct {
		Source string            `json:"source"`
		Header map[string]string `json:"header"`
		JWK    map[string]string `json:"jwk"`
		Want   string            `json:"want"`
	} `json:"jose"`
	COSEKeys []struct {
		Source string `json:"source"`
		KeyHex string `json:"keyHex"`
		Want   string `json:"want"`
	} `json:"coseKeys"`
}

func loadRFCExamples(t *testing.T) *rfcExamples {
	t.Helper()
	data, err := os.ReadFile("testdata/rfc-examples.json")
	require.NoError(t, err)
	var ex rfcExamples
	require.NoError(t, json.Unmarshal(data, &ex))
	require.NotEmpty(t, ex.COSE)
	require.NotEmpty(t, ex.JOSE)
	require.NotEmpty(t, ex.COSEKeys)
	return &ex
}

func TestRFCExamples(t *testing.T) {
	v := Default()
	ex := loadRFCExamples(t)

	for _, c := range ex.COSE {
		header, err := decodeIntMap(mustHex(t, c.ProtectedHex))
		require.NoError(t, err, c.Source)
		alg, ok := header[1]
		require.True(t, ok, c.Source)
		a, err := v.ResolveCOSE(alg.(int64), &c.KeyCrv)
		require.NoError(t, err, c.Source)
		require.Equal(t, c.Want, a.ID, c.Source)
		require.Equal(t, c.KeyKty, a.Key.COSE.Kty, c.Source)
	}

	for _, c := range ex.JOSE {
		a, err := v.ResolveJOSE(c.Header["alg"], c.JWK["crv"])
		require.NoError(t, err, c.Source)
		require.Equal(t, c.Want, a.ID, c.Source)
		require.Equal(t, c.JWK["kty"], a.Key.JOSE.Kty, c.Source)
		if alg, ok := c.JWK["alg"]; ok {
			require.Equal(t, alg, a.JOSE, c.Source)
		}
	}

	for _, c := range ex.COSEKeys {
		key, err := decodeIntMap(mustHex(t, c.KeyHex))
		require.NoError(t, err, c.Source)
		a, err := v.ByCOSE(key[3].(int64)) // label 3: alg
		require.NoError(t, err, c.Source)
		require.Equal(t, c.Want, a.ID, c.Source)
		require.Equal(t, a.Key.COSE.Kty, key[1].(int64), c.Source) // label 1: kty (AKP)
	}
}

func mustHex(t *testing.T, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	require.NoError(t, err)
	return b
}

// decodeIntMap decodes a CBOR map with integer labels whose values are
// integers or byte strings: enough for a COSE protected header and an AKP
// COSE_Key. It is a test helper, not a CBOR decoder.
func decodeIntMap(b []byte) (map[int64]any, error) {
	r := &cborReader{b: b}
	major, n, err := r.head()
	if err != nil {
		return nil, err
	}
	if major != 5 {
		return nil, fmt.Errorf("major type %d, want map", major)
	}
	out := map[int64]any{}
	for i := uint64(0); i < n; i++ {
		k, err := r.item()
		if err != nil {
			return nil, err
		}
		label, ok := k.(int64)
		if !ok {
			return nil, errors.New("non-integer label")
		}
		val, err := r.item()
		if err != nil {
			return nil, err
		}
		out[label] = val
	}
	if r.off != len(b) {
		return nil, errors.New("trailing bytes")
	}
	return out, nil
}

type cborReader struct {
	b   []byte
	off int
}

func (r *cborReader) head() (major byte, n uint64, err error) {
	if r.off >= len(r.b) {
		return 0, 0, errors.New("truncated")
	}
	ib := r.b[r.off]
	r.off++
	major, info := ib>>5, ib&0x1f
	var size int
	switch {
	case info < 24:
		return major, uint64(info), nil
	case info == 24:
		size = 1
	case info == 25:
		size = 2
	case info == 26:
		size = 4
	default:
		return 0, 0, fmt.Errorf("unsupported additional info %d", info)
	}
	if r.off+size > len(r.b) {
		return 0, 0, errors.New("truncated")
	}
	for i := 0; i < size; i++ {
		n = n<<8 | uint64(r.b[r.off+i])
	}
	r.off += size
	return major, n, nil
}

func (r *cborReader) item() (any, error) {
	major, n, err := r.head()
	if err != nil {
		return nil, err
	}
	switch major {
	case 0:
		return int64(n), nil //#nosec G115 -- test helper; values are small COSE labels
	case 1:
		return -1 - int64(n), nil //#nosec G115 -- test helper; values are small COSE labels
	case 2:
		if uint64(len(r.b)-r.off) < n { //#nosec G115 -- r.off <= len(r.b) always, so the difference is non-negative
			return nil, errors.New("truncated")
		}
		v := r.b[r.off : r.off+int(n)] //#nosec G115 -- bounded by len(r.b) just above
		r.off += int(n)                //#nosec G115 -- bounded by len(r.b) just above
		return v, nil
	default:
		return nil, fmt.Errorf("unsupported major type %d", major)
	}
}

func TestDecodeIntMapRejectsMalformed(t *testing.T) {
	for _, h := range []string{"", "80", "a1", "a10126ff", "a1f6", "a1015a", "a1015820", "a10178"} {
		_, err := decodeIntMap(mustHex(t, h))
		require.Error(t, err, h)
	}
}

func TestParseRefusesInconsistentVocabularies(t *testing.T) {
	base := func() map[string]any {
		var m map[string]any
		require.NoError(t, json.Unmarshal(VocabularyJSON(), &m))
		return m
	}
	algs := func(m map[string]any) []any { return m["algorithms"].([]any) }
	deps := func(m map[string]any) []any { return m["deprecated"].([]any) }
	cases := map[string]func(m map[string]any){
		"unknown member":         func(m map[string]any) { m["extra"] = true },
		"version":                func(m map[string]any) { m["version"] = 2 },
		"duplicate id":           func(m map[string]any) { algs(m)[1].(map[string]any)["id"] = "ESP256" },
		"duplicate COSE value":   func(m map[string]any) { algs(m)[1].(map[string]any)["cose"] = -9 },
		"duplicate JOSE name":    func(m map[string]any) { algs(m)[1].(map[string]any)["jose"] = "ES256" },
		"deprecated as id":       func(m map[string]any) { algs(m)[0].(map[string]any)["status"] = StatusDeprecatedPolymorphic },
		"no family":              func(m map[string]any) { delete(algs(m)[0].(map[string]any), "family") },
		"no key":                 func(m map[string]any) { algs(m)[0].(map[string]any)["key"] = map[string]any{"jose": nil, "cose": nil} },
		"no identifier":          func(m map[string]any) { a := algs(m)[0].(map[string]any); delete(a, "jose"); a["cose"] = nil },
		"deprecated status":      func(m map[string]any) { deps(m)[0].(map[string]any)["status"] = StatusFullySpecified },
		"deprecated shadows id":  func(m map[string]any) { deps(m)[0].(map[string]any)["name"] = "ESP256" },
		"deprecated no curves":   func(m map[string]any) { deps(m)[0].(map[string]any)["curves"] = []any{} },
		"deprecated bad curve":   func(m map[string]any) { deps(m)[0].(map[string]any)["curves"] = []any{"P-384"} },
		"deprecated no target":   func(m map[string]any) { deps(m)[0].(map[string]any)["hash"] = "SHA3-256" },
		"deprecated COSE reused": func(m map[string]any) { deps(m)[0].(map[string]any)["cose"] = -9 },
		"de-facto beside registered": func(m map[string]any) {
			algs(m)[0].(map[string]any)["deFactoJose"] = map[string]any{"alg": "X", "crv": "Y", "reference": "Z"}
		},
		"de-facto incomplete": func(m map[string]any) {
			algs(m)[4].(map[string]any)["deFactoJose"] = map[string]any{"alg": "BP256R1", "crv": "BP-256"}
		},
		"de-facto shadows JOSE": func(m map[string]any) {
			algs(m)[4].(map[string]any)["deFactoJose"].(map[string]any)["alg"] = "ES256"
		},
		"ambiguous resolution": func(m map[string]any) {
			dup := map[string]any{}
			for k, val := range algs(m)[0].(map[string]any) {
				dup[k] = val
			}
			dup["id"], dup["jose"], dup["cose"] = "ESP256-dup", "ES256-dup", -99999
			m["algorithms"] = append(algs(m), dup)
		},
	}
	for name, mutate := range cases {
		m := base()
		mutate(m)
		data, err := json.Marshal(m)
		require.NoError(t, err)
		_, err = Parse(data)
		require.Error(t, err, name)
	}
	_, err := Parse([]byte("{"))
	require.Error(t, err)
}

func TestMustParsePanicsOnInvalidData(t *testing.T) {
	require.Panics(t, func() { mustParse([]byte("{}")) })
}

func TestVocabularyJSONIsACopy(t *testing.T) {
	b := VocabularyJSON()
	b[0] = 'x'
	require.Equal(t, byte('{'), VocabularyJSON()[0])
}
