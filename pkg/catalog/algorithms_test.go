package catalog

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/sirosfoundation/go-zk-circuits/pkg/sigalg"
)

func algEntry(issuer, device string) CircuitDescriptor {
	return CircuitDescriptor{
		ID: "alg-v1", System: "s", SystemVersion: "1", Status: StatusActive,
		IssuerAlg: issuer, DeviceAlg: device,
		PublishedAt: "2026-12-09T00:00:00Z",
	}
}

func TestValidateEntry_AcceptsFullySpecifiedAlgorithms(t *testing.T) {
	for _, pair := range [][2]string{
		{"ESP256", "ESP256"},
		{"ESP384", "ESP256"}, // mixed issuer/device pair
		{"ESB320", "ESP256"},
		{"Ed25519", "Ed448"},
		{"ML-DSA-44", "ESP256"},
		{"ML-DSA-65", "ESP256"},
		{"ML-DSA-87", "ESP256"},
		{"PS256", "ES256K"},
	} {
		e := algEntry(pair[0], pair[1])
		require.NoError(t, ValidateEntry(&e), "%v", pair)
	}
}

// Every registered algorithm is accepted in both the issuer and the device
// position, so no entry of algorithms.json is left unreachable from the
// catalog.
func TestValidateEntry_AcceptsEveryRegisteredAlgorithm(t *testing.T) {
	algs := sigalg.Default().Algorithms
	require.NotEmpty(t, algs)
	seen := map[string]bool{}
	for _, a := range algs {
		seen[a.ID] = true
		for _, e := range []CircuitDescriptor{algEntry(a.ID, "ESP256"), algEntry("ESP256", a.ID)} {
			require.NoError(t, ValidateEntry(&e), a.ID)
		}
	}
	for _, id := range []string{"ML-DSA-44", "ML-DSA-65", "ML-DSA-87"} {
		require.True(t, seen[id], "%s missing from the registry", id)
	}
}

func TestValidateEntry_RequiresBothAlgorithms(t *testing.T) {
	e := algEntry("", "ESP256")
	require.ErrorContains(t, ValidateEntry(&e), "issuerAlg is required")
	e = algEntry("ESP256", "")
	require.ErrorContains(t, ValidateEntry(&e), "deviceAlg is required")
}

func TestValidateEntry_RejectsEntryJSONWithoutAlgorithms(t *testing.T) {
	var e CircuitDescriptor
	require.NoError(t, json.Unmarshal([]byte(`{"id":"x","system":"s","systemVersion":"1","status":"active","publishedAt":"2026-12-09T00:00:00Z","params":{"curve":"P-256"}}`), &e))
	require.ErrorContains(t, ValidateEntry(&e), "issuerAlg is required")
}

func TestValidateEntry_RejectsUnknownAlgorithms(t *testing.T) {
	for _, id := range []string{"P-256", "es256", "ESP-256", "-7", "-9", "ECDSA", "HS256", "none", "BP256R1"} {
		for _, e := range []CircuitDescriptor{algEntry(id, "ESP256"), algEntry("ESP256", id)} {
			err := ValidateEntry(&e)
			require.ErrorIs(t, err, sigalg.ErrUnknown, id)
		}
	}
}

func TestValidateEntry_RejectsDeprecatedPolymorphicAlgorithms(t *testing.T) {
	// EdDSA (JOSE and COSE -8) and the COSE names ES256/ES384/ES512
	// (-7/-35/-36) are deprecated by RFC 9864, Sections 4.1.2 and 4.2.2.
	for _, id := range []string{"EdDSA", "ES256", "ES384", "ES512"} {
		e := algEntry(id, "ESP256")
		err := ValidateEntry(&e)
		require.ErrorIs(t, err, sigalg.ErrDeprecated, id)
		require.ErrorContains(t, err, "issuerAlg", id)
		e = algEntry("ESP256", id)
		err = ValidateEntry(&e)
		require.ErrorIs(t, err, sigalg.ErrDeprecated, id)
		require.ErrorContains(t, err, "deviceAlg", id)
	}
}

func TestValidateEntry_DeprecatedCurveMustAgree(t *testing.T) {
	e := algEntry("ESP256", "ESP256")
	e.Params = map[string]any{"curve": "P-256"}
	require.NoError(t, ValidateEntry(&e))

	e.Params = map[string]any{"curve": "P-384"}
	require.ErrorContains(t, ValidateEntry(&e), "curve (deprecated)")

	e = algEntry("ESP384", "ESP256")
	e.Params = map[string]any{"curve": "P-384"}
	require.ErrorContains(t, ValidateEntry(&e), "omit curve")

	e = algEntry("ESP256", "ESP256")
	e.Params = map[string]any{"curve": float64(256)}
	require.ErrorContains(t, ValidateEntry(&e), "must be a string")
}

// TestCommittedCatalogDeclaresAlgorithms checks every committed entry,
// published or not: each declares ESP256 for issuer and device, which is
// what every current circuit is built for (the issuer protected header is
// fixed to {1: -7} with a P-256 key, and the device key is P-256).
func TestCommittedCatalogDeclaresAlgorithms(t *testing.T) {
	entries, err := LoadEntriesFromDir(os.DirFS("../.."), "catalog/circuits")
	require.NoError(t, err)
	require.NotEmpty(t, entries)
	for i := range entries {
		e := &entries[i]
		require.NoError(t, ValidateEntry(e), e.ID)
		require.Equal(t, "ESP256", e.IssuerAlg, e.ID)
		require.Equal(t, "ESP256", e.DeviceAlg, e.ID)
	}
}
