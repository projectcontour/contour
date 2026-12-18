// Copyright Project Contour Authors
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package dag

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tsaarni/certyaml"
	core_v1 "k8s.io/api/core/v1"

	"github.com/projectcontour/contour/internal/fixture"
)

func TestValidSecrets(t *testing.T) {
	type test struct {
		secret         *core_v1.Secret
		tlsSecretError error
		caSecretError  error
		crlSecretError error
	}
	makeTest := func(s *core_v1.Secret, tlsErr, caErr, crlErr error) *test {
		return &test{secret: s, tlsSecretError: tlsErr, caSecretError: caErr, crlSecretError: crlErr}
	}

	var (
		errEmptyCAKey        = errors.New(`empty "ca.crt" key`)
		errEmptyCRLKey       = errors.New(`empty "crl.pem" key`)
		errTLSCertMissing    = errors.New(`missing TLS certificate`)
		errInvalidSecretType = errors.New(`secret type is not "kubernetes.io/tls" or "Opaque"`)
	)

	var (
		invalidCert = "-----BEGIN CERTIFICATE-----\nAAAA\n-----END CERTIFICATE-----"
		invalidCRL  = "-----BEGIN X509 CRL-----\nAAAA\n-----END X509 CRL-----"
		// pem.Decode skips this block since it is not valid base64.
		malformedCert = "-----BEGIN CERTIFICATE-----\n!!!\n-----END CERTIFICATE-----"
		malformedKey  = "-----BEGIN RSA PRIVATE KEY-----\n!!!\n-----END RSA PRIVATE KEY-----" //nolint:gosec // disable G101, not a real key
	)

	rsa1024 := certyaml.Certificate{Subject: "cn=www.example.com", KeyType: certyaml.KeyTypeRSA, KeySize: 1024}
	p384 := certyaml.Certificate{Subject: "cn=www.example.com", KeyType: certyaml.KeyTypeEC, KeySize: 384}
	ed25519 := certyaml.Certificate{Subject: "cn=www.example.com", KeyType: certyaml.KeyTypeEd25519}
	p224Cert := generateP224Certificate(t)

	tests := map[string]*test{
		"TLS Secret, single certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, empty": makeTest(
			makeTLSSecret(map[string][]byte{}),
			errTLSCertMissing, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate plus CA in bundle": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(pemBundle(fixture.CERTIFICATE, fixture.CA_CERT)),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate plus CA with no CN in bundle": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(pemBundle(fixture.CERTIFICATE, fixture.CA_CERT_NO_CN)),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, single certificate plus CA in ca.crt key": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
				CACertificateKey:         []byte(fixture.CA_CERT),
			}),
			nil, nil, errEmptyCRLKey,
		),

		"TLS Secret, single certificate plus CA with no CN in ca.crt key": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
				CACertificateKey:         []byte(fixture.CA_CERT_NO_CN),
			}),
			nil, nil, errEmptyCRLKey,
		),

		"TLS Secret, missing CN": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.MISSING_CN_CERT),
				core_v1.TLSPrivateKeyKey: []byte(fixture.MISSING_CN_KEY),
			}),
			errors.New(`invalid TLS certificate: certificate has no common name or subject alt name`), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, CA cert": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CA_CERT),
				core_v1.TLSPrivateKeyKey: []byte(fixture.CA_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, CA cert, missing CN": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CA_CERT_NO_CN),
				core_v1.TLSPrivateKeyKey: []byte(fixture.CA_KEY_NO_CN),
			}),
			errors.New("invalid TLS certificate: certificate has no common name or subject alt name"), errEmptyCAKey, errEmptyCRLKey,
		),

		"EC cert with SubjectAltName only": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.EC_CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.EC_PRIVATE_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate, missing key": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey: []byte(fixture.CERTIFICATE),
			}),
			errors.New(`missing TLS private key`), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate, multiple keys, RSA and EC": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY + "\n" + fixture.EC_PRIVATE_KEY + "\n" + fixture.PKCS8_PRIVATE_KEY),
			}),
			errors.New(`invalid TLS private key: multiple private keys`), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate, multiple keys, PKCS1 and PKCS8": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY + "\n" + fixture.PKCS8_PRIVATE_KEY),
			}),
			errors.New("invalid TLS private key: multiple private keys"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate, invalid key": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte("-----BEGIN RSA PRIVATE KEY-----\ninvalid\n-----END RSA PRIVATE KEY-----"),
			}),
			errors.New("invalid TLS private key: failed to parse PEM block"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, certificate, only EC parameters": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.EC_PARAMETERS),
			}),
			errors.New("invalid TLS private key: failed to locate private key"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, malformed PEM block before certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(pemBundle(malformedCert, fixture.CERTIFICATE)),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
			}),
			errors.New("invalid TLS certificate: failed to parse PEM block"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, malformed PEM block between certificates": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(pemBundle(fixture.CERTIFICATE, malformedCert, fixture.CA_CERT)),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
			}),
			errors.New("invalid TLS certificate: failed to parse PEM block"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, malformed PEM block before private key": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(pemBundle(malformedKey, fixture.RSA_PRIVATE_KEY)),
			}),
			errors.New("invalid TLS private key: failed to parse PEM block"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, private key does not match certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.CA_KEY),
			}),
			errors.New("invalid TLS certificate and private key: tls: private key does not match public key"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, RSA 1024 bit certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       rsa1024.CertPEM(),
				core_v1.TLSPrivateKeyKey: rsa1024.KeyPEM(),
			}),
			errors.New("invalid TLS certificate: unsupported RSA key size 1024, must be 2048 bits or larger"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, EC P-224 certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(p224Cert),
				core_v1.TLSPrivateKeyKey: []byte(fixture.EC_PRIVATE_KEY),
			}),
			errors.New("invalid TLS certificate: unsupported ECDSA curve P-224, must be P-256, P-384 or P-521"), errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, EC P-384 certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       p384.CertPEM(),
				core_v1.TLSPrivateKeyKey: p384.KeyPEM(),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, Ed25519 certificate": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       ed25519.CertPEM(),
				core_v1.TLSPrivateKeyKey: ed25519.KeyPEM(),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		// The next two test cases are to cover
		// #3496.
		//
		"TLS Secret, wildcard cert with different SANs": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.WILDCARD_CERT),
				core_v1.TLSPrivateKeyKey: []byte(fixture.WILDCARD_KEY),
			}),
			nil, errEmptyCAKey, errEmptyCRLKey,
		),

		"TLS Secret, wildcard cert with different SANs plus CA cert": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.WILDCARD_CERT),
				core_v1.TLSPrivateKeyKey: []byte(fixture.WILDCARD_KEY),
				CACertificateKey:         []byte(fixture.CA_CERT),
			}),
			nil, nil, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(fixture.CA_CERT),
			}),
			errTLSCertMissing, nil, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with explanatory text": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(fixture.CERTIFICATE_WITH_TEXT),
			}),
			errTLSCertMissing, nil, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with No CN": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(fixture.CA_CERT_NO_CN),
			}),
			errTLSCertMissing, nil, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with non-PEM data": makeTest(
			makeOpaqueSecret(caBundleData(fixture.CERTIFICATE, fixture.CERTIFICATE, fixture.CERTIFICATE, fixture.CERTIFICATE)),
			errTLSCertMissing, nil, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with non-PEM data and no certificates": makeTest(
			makeOpaqueSecret(caBundleData()),
			errTLSCertMissing, errors.New(`invalid CA certificate bundle: failed to locate certificate`), errEmptyCRLKey,
		),
		"Opaque Secret, zero length CA Cert": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(""),
			}),
			errTLSCertMissing, errEmptyCAKey, errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with invalid certificate": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(invalidCert),
			}),
			errTLSCertMissing, errors.New(`invalid CA certificate bundle: failed to parse certificate: x509: malformed certificate`), errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with malformed PEM block before valid certificate": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte(pemBundle(malformedCert, fixture.CA_CERT)),
			}),
			errTLSCertMissing, errors.New(`invalid CA certificate bundle: failed to parse PEM block`), errEmptyCRLKey,
		),

		"Opaque Secret, CA Cert with begin token in explanatory text": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CACertificateKey: []byte("-----BEGIN of bundle\n" + fixture.CA_CERT + "\n-----BEGIN CERTIFICATE\n"),
			}),
			errTLSCertMissing, nil, errEmptyCRLKey,
		),

		"Opaque Secret, no CA Cert": makeTest(
			makeOpaqueSecret(map[string][]byte{
				"some-other-key": []byte("value"),
			}),
			errTLSCertMissing, errEmptyCAKey, errEmptyCRLKey,
		),

		"Opaque Secret, with TLS Cert and Key": makeTest(
			makeOpaqueSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.WILDCARD_CERT),
				core_v1.TLSPrivateKeyKey: []byte(fixture.WILDCARD_KEY),
				CACertificateKey:         []byte(fixture.CA_CERT),
			}),
			nil, nil, errEmptyCRLKey,
		),

		"Opaque Secret with CRL": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(fixture.CRL),
			}),
			errTLSCertMissing, errEmptyCAKey, nil,
		),

		"Opaque Secret with zero-length CRL": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(""),
			}),
			errTLSCertMissing, errEmptyCAKey, errEmptyCRLKey,
		),

		"Opaque Secret with CA Cert and CRL in crl.pem key": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(pemBundle(fixture.CA_CERT, fixture.CRL)),
			}),
			errTLSCertMissing, errEmptyCAKey, nil,
		),

		"Opaque Secret with invalid CRL": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(invalidCRL),
			}),
			errTLSCertMissing, errEmptyCAKey, errors.New(`failed to parse CRL: x509: malformed crl`),
		),

		"Opaque Secret with CRL and invalid certificate": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(pemBundle(fixture.CRL, invalidCert)),
			}),
			errTLSCertMissing, errEmptyCAKey, nil,
		),

		"Opaque Secret with malformed PEM block before valid CRL": makeTest(
			makeOpaqueSecret(map[string][]byte{
				CRLKey: []byte(pemBundle(malformedCert, fixture.CRL)),
			}),
			errTLSCertMissing, errEmptyCAKey, errors.New(`failed to parse PEM block`),
		),

		"kubernetes.io/dockercfg Secret, with TLS cert, CA cert and CRL": {
			secret: &core_v1.Secret{
				Type: core_v1.SecretTypeDockercfg,
				Data: map[string][]byte{
					core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
					core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
					CACertificateKey:         []byte(fixture.CA_CERT),
					CRLKey:                   []byte(fixture.CRL),
				},
			},
			tlsSecretError: errInvalidSecretType,
			caSecretError:  errInvalidSecretType,
			crlSecretError: errInvalidSecretType,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.tlsSecretError, validTLSSecret(tc.secret))
			assert.Equal(t, tc.caSecretError, validCASecret(tc.secret))
			assert.Equal(t, tc.crlSecretError, validCRLSecret(tc.secret))
		})
	}
}

func secretdata(cert, key string) map[string][]byte {
	return map[string][]byte{
		core_v1.TLSCertKey:       []byte(cert),
		core_v1.TLSPrivateKeyKey: []byte(key),
	}
}

// caBundleData returns a CA certificate bundle map whose value is
// the given set of PEM certificates intermingled with some non-PEM
// data.
//
// See also: https://tools.ietf.org/html/rfc7468#section-5.2
func caBundleData(cert ...string) map[string][]byte {
	var data strings.Builder

	data.WriteString("start of CA bundle\n")

	for n, c := range cert {
		fmt.Fprintf(&data, "certificate %d\n", n)
		data.WriteString(c)
		data.WriteString("\n")
	}

	data.WriteString("end of CA bundle\n")

	return map[string][]byte{
		CACertificateKey: []byte(data.String()),
	}
}

// pemBundle concatenates supplied PEM strings
// into a valid PEM bundle (just add newline!)
func pemBundle(cert ...string) string {
	var data strings.Builder
	for _, c := range cert {
		data.WriteString(c)
		data.WriteString("\n")
	}

	return data.String()
}

func makeTLSSecret(data map[string][]byte) *core_v1.Secret {
	return &core_v1.Secret{Type: core_v1.SecretTypeTLS, Data: data}
}

func makeOpaqueSecret(data map[string][]byte) *core_v1.Secret {
	return &core_v1.Secret{Type: core_v1.SecretTypeOpaque, Data: data}
}

// generateP224Certificate returns a PEM encoded certificate with
// EC P-224 key. Certyaml does not support P-224.
func generateP224Certificate(t *testing.T) string {
	key, err := ecdsa.GenerateKey(elliptic.P224(), rand.Reader)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "www.example.com"},
		NotBefore:    time.Now(),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
}

func TestValidJWKS(t *testing.T) {
	type test struct {
		secret       *core_v1.Secret
		key          string
		want         error
		wantContains string // when set, assert Contains instead of Equal on Error()
	}

	var (
		errJWKSNotOpaque     = errors.New(`secret type is not "Opaque"`)
		errJWKSMissingJWKS   = errors.New(`missing "jwks" key or empty value`)
		errJWKSMissingOther  = errors.New(`missing "other" key or empty value`)
		errJWKEmpty          = errors.New("empty JWKS")
		errJWKSMustBeObject  = errors.New("JWKS must be a JSON object")
		errJWKSNeedKeysArray = errors.New("JWKS must contain a \"keys\" array")
		errJWKSKeysNotArray  = errors.New("JWKS \"keys\" must be an array")
	)

	makeTest := func(secret *core_v1.Secret, key string, want error) *test {
		return &test{secret: secret, key: key, want: want}
	}

	tests := map[string]*test{
		"Opaque, valid JWKS empty keys": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{"keys":[]}`)}),
			"jwks",
			nil,
		),

		"Opaque, missing data key": makeTest(
			makeOpaqueSecret(map[string][]byte{"other": []byte("x")}),
			"jwks",
			errJWKSMissingJWKS,
		),

		"Opaque, empty value at key": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte("")}),
			"jwks",
			errJWKSMissingJWKS,
		),

		"Opaque, whitespace-only value": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte("  \n\t ")}),
			"jwks",
			errJWKEmpty,
		),

		"Opaque, invalid JSON": {
			secret:       makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{not`)}),
			key:          "jwks",
			wantContains: "not valid JSON",
		},

		"Opaque, JSON not an object": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`"string"`)}),
			"jwks",
			errJWKSMustBeObject,
		),

		"Opaque, empty JSON object": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{}`)}),
			"jwks",
			errJWKSNeedKeysArray,
		),

		"Opaque, keys field not array": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{"keys":"x"}`)}),
			"jwks",
			errJWKSKeysNotArray,
		),

		"Opaque, single JWK without keys array": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{"kty":"RSA","n":"abc","e":"AQAB"}`)}),
			"jwks",
			errJWKSNeedKeysArray,
		),

		"Opaque, custom key name": makeTest(
			makeOpaqueSecret(map[string][]byte{"custom": []byte(`{"keys":[]}`)}),
			"custom",
			nil,
		),

		"Opaque, wrong key for existing JWKS": makeTest(
			makeOpaqueSecret(map[string][]byte{"jwks": []byte(`{"keys":[]}`)}),
			"other",
			errJWKSMissingOther,
		),

		"TLS Secret type rejected": makeTest(
			makeTLSSecret(map[string][]byte{
				core_v1.TLSCertKey:       []byte(fixture.CERTIFICATE),
				core_v1.TLSPrivateKeyKey: []byte(fixture.RSA_PRIVATE_KEY),
				"jwks":                   []byte(`{"keys":[]}`),
			}),
			"jwks",
			errJWKSNotOpaque,
		),

		"kubernetes.io/dockercfg type rejected": {
			secret: &core_v1.Secret{
				Type: core_v1.SecretTypeDockercfg,
				Data: map[string][]byte{
					"jwks": []byte(`{"keys":[]}`),
				},
			},
			key:  "jwks",
			want: errJWKSNotOpaque,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := validJWKSSecret(tc.secret, tc.key)
			if tc.wantContains != "" {
				require.Error(t, got)
				assert.Contains(t, got.Error(), tc.wantContains)
				return
			}
			assert.Equal(t, tc.want, got)
		})
	}
}
