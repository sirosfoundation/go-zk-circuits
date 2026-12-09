# Signature algorithms

Each catalog entry names the two signature algorithms its circuit is built
for:

- `issuerAlg`: the issuer's signature over the credential (the mdoc
  IssuerAuth, or the SD-JWT issuer signature).
- `deviceAlg`: the device key's signature that binds a presentation to the
  holder.

Both use fully-specified algorithm identifiers (RFC 9864) from one
vocabulary. Every circuit in the catalog today is `ESP256` / `ESP256`.

## The vocabulary

[`pkg/sigalg/algorithms.json`](../pkg/sigalg/algorithms.json) is the only
copy of the vocabulary. The service serves the same bytes at
`GET /v1/algorithms.json`. The Go package `pkg/sigalg` parses the file and
holds no table of its own. Consumers in other languages should read or
vendor the JSON.

Each entry in `algorithms` records:

| Member | Meaning |
|--------|---------|
| `id` | The identifier a catalog entry names. This is the COSE name where RFC 9864 registered a new one (`ESP256` for JOSE `ES256`). Otherwise it is the name that JOSE and COSE share (`Ed25519`, `ML-DSA-65`, `PS256`). |
| `jose`, `cose` | The JOSE `alg` name and the COSE `alg` value. Either is absent where none is registered: the Brainpool algorithms have no JOSE name. |
| `family` | `ecdsa`, `eddsa`, `rsassa-pkcs1-v1_5`, `rsassa-pss` or `ml-dsa`. |
| `curve` / `parameterSet` / `hash` | The curve (EC and OKP keys), the parameter set (ML-DSA) and the digest. |
| `key` | The JWK `kty`/`crv` and COSE `kty`/`crv`, plus the X.509 OID for ML-DSA (RFC 9881). |
| `status` | Always `fully-specified`. |
| `registry` | The IANA JOSE "Implementation Requirements" and COSE "Recommended" values. |
| `references` | The specification sections the values come from. |
| `deFactoJose` | Only on the Brainpool algorithms; see below. |

Each entry in `deprecated` is a polymorphic identifier, deprecated by
RFC 9864 (Sections 4.1.2 and 4.2.2): the JOSE/COSE `EdDSA` (-8) and the
COSE `ES256` (-7), `ES384` (-35) and `ES512` (-36). The JOSE names `ES256`,
`ES384` and `ES512` are fully specified; they are the `jose` names of
`ESP256`, `ESP384` and `ESP512`.

**RSA.** RFC 9864 Section 1 gives RS256 as an example of a fully-specified
identifier. Section 6.1 records that this is disputed, because the key size
is not fixed, and it registers no key-size-specific RSA identifiers. The
vocabulary lists `RS*` and `PS*` as fully specified, and the key size comes
from the key.

**Brainpool in JOSE.** IANA registers no JOSE name or JWK curve for
Brainpool. The COSE `ESB256`, `ESB320`, `ESB384` and `ESB512` (RFC 9864,
Section 2.1) are registered, as are the COSE curves (ISO/IEC 18013-5:2021,
9.1.5.2). The gematik telematik infrastructure uses `BP256R1`, `BP384R1` and
`BP512R1` with `crv` values `BP-256`, `BP-384` and `BP-512`
(`github.com/gematik/zero-lab/go/brainpool`, `josebp/alg.go`). It has no
P320r1 name. These names are recorded as `deFactoJose` so that consumers
which meet them can map them. They are not identifiers of the vocabulary,
and `sigalg.ResolveJOSE` does not accept them.

## Catalog fields

`issuerAlg` and `deviceAlg` are required on every entry, published or not.
`circuitctl add` takes them as `--issuer-alg` and `--device-alg`.
`circuitctl verify` and the service's catalog load refuse an entry when:

- either field is absent;
- either field holds an identifier the vocabulary does not contain (`P-256`,
  `BP256R1`, `-7`);
- either field holds a deprecated polymorphic identifier (`EdDSA`, or the
  COSE names `ES256`, `ES384`, `ES512`). The error names the
  fully-specified replacement.

For `vega-mc`, `deviceAlg` names the device key the circuit binds. The
circuit outputs the key's P-256 coordinates, and the relying party checks
the DeviceAuth signature with it alongside the proof.

### `params.curve` is deprecated

Before these fields existed, only the `vega-mc` entries carried a curve, as
`params.curve: "P-256"`. No `longfellow`, `longfellow-nymauth` or
`vega-nymauth` entry has one. `curve` stays on the `vega-mc` entries while
consumers still read it. Where it is present, it must name the curve of both
`issuerAlg` and `deviceAlg`. An entry whose two keys are on different curves
must omit it.

## Rules for consumers

- **Absent means `ESP256`.** A descriptor without `issuerAlg` or `deviceAlg`
  comes from a catalog that predates the fields: an old cached manifest, or
  a vendored mirror that drops unknown members. Treat each absent field as
  `ESP256` during the transition. This applies to every system, not only
  `vega-mc`. This catalog never serves an entry without both fields.
- **Refuse what you do not know.** An identifier missing from the vocabulary
  you were built with, or one you do not implement, is refused. It is never
  read as `ESP256`.
- **Key circuits on (system, configuration, issuerAlg, deviceAlg).** Builds
  of one system and configuration for different algorithms, such as a P-256
  and a P-384 build, are separate entries with distinct `id`s. A consumer
  that indexes circuits by (system, configuration) alone cannot hold both.
- **Mixed pairs.** The catalog can express an issuer and a device key on
  different curves, such as `ESP384` / `ESP256`. Until it is decided whether
  such circuits handle both fields natively or emulate one
  (https://github.com/sirosfoundation/go-zk-circuits/issues/48), a consumer
  should refuse a mixed pair and name the catalog entry, rather than pick
  one side.

## Wire headers to identifiers

The credential on the wire often carries a polymorphic identifier. mdoc
IssuerAuth carries the protected header `{1: -7}` (bytes `a1 01 26`), and
every current circuit has it fixed. The deprecated identifier alone does
not name the curve; together with the curve of the signing key it does. The
fully-specified identifier is the vocabulary algorithm with the same family
and hash on that curve, for a curve the deprecated entry lists in `curves`:

| Wire `alg` | Key curve | Identifier |
|------------|-----------|------------|
| COSE `-7` (ES256) | P-256 / brainpoolP256r1 | `ESP256` / `ESB256` |
| COSE `-35` (ES384) | P-384 / brainpoolP320r1 / brainpoolP384r1 | `ESP384` / `ESB320` / `ESB384` |
| COSE `-36` (ES512) | P-521 / brainpoolP512r1 | `ESP512` / `ESB512` |
| JOSE/COSE `EdDSA` (-8) | Ed25519 / Ed448 | `Ed25519` / `Ed448` |
| JOSE `ES256` / `ES384` / `ES512` | must be P-256 / P-384 / P-521 | `ESP256` / `ESP384` / `ESP512` |

The mapping runs from the wire to the identifier only. The vocabulary's
`cose` member is the identifier's own RFC 9864 value (`-9` for `ESP256`),
not the value an mdoc header carries. mdoc IssuerAuth and DeviceSignature
keep the deprecated `-7` / `-35` / `-36` (RFC 9053, ISO/IEC 18013-5), and
a circuit's device-signature challenge is a digest of the Sig_structure
holding those exact header bytes. A consumer that writes `cose` into a
header derives a challenge no prover computed, and every proof fails.

The curve pairings follow RFC 9053, Section 2.1, extended to Brainpool by
ISO/IEC 18013-5 (second edition draft, 12.3.4). Any other pair is refused,
for example `-7` with a P-384 key or with secp256k1. `sigalg.ResolveCOSE`
and `sigalg.ResolveJOSE` implement this mapping. The tests check it against
the RFCs' own examples (`pkg/sigalg/testdata/rfc-examples.json`):

- RFC 9052 C.2.1 with key `11` from C.7.1;
- RFC 7515 A.3;
- RFC 8037 A.2 and A.4;
- RFC 9964 A.1 and A.2.

## Relation to the WMP algorithm registry

WMP §5.4a (https://github.com/sirosfoundation/wmp/pull/94) lists the same
families and identifiers, with the same COSE values. This vocabulary differs
in four ways:

- It marks the COSE `-7`, `-35` and `-36` as deprecated polymorphic. §5.4a
  lists them beside the fully-specified `ESP*` values and marks only
  `EdDSA` as legacy.
- It records the COSE values of RSA (RFC 8812, RFC 8230). §5.4a cites
  RFC 7518 only.
- It records the gematik Brainpool JOSE names, as data only.
- It defines no key-agreement algorithms; §5.4a covers ECDH-ES. A catalog
  entry names signature algorithms only.
