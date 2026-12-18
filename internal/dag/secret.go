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
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"

	core_v1 "k8s.io/api/core/v1"
)

const (
	// CACertificateKey is the key name for accessing TLS CA certificate bundles in Kubernetes Secrets.
	CACertificateKey = "ca.crt"

	// CRLKey is the key name for accessing CRL bundles in Kubernetes Secrets.
	CRLKey = "crl.pem"
)

// validTLSSecret returns an error if the Secret is not of type TLS or Opaque or
// if it doesn't contain valid certificate and private key material in
// the tls.crt and tls.key keys.
func validTLSSecret(secret *core_v1.Secret) error {
	if secret.Type != core_v1.SecretTypeTLS && secret.Type != core_v1.SecretTypeOpaque {
		return fmt.Errorf("secret type is not %q or %q", core_v1.SecretTypeTLS, core_v1.SecretTypeOpaque)
	}

	cert, ok := secret.Data[core_v1.TLSCertKey]
	if !ok {
		return errors.New("missing TLS certificate")
	}

	if err := validateServingBundle(cert); err != nil {
		return fmt.Errorf("invalid TLS certificate: %v", err)
	}

	key, ok := secret.Data[core_v1.TLSPrivateKeyKey]
	if !ok {
		return errors.New("missing TLS private key")
	}

	if err := validatePrivateKey(key); err != nil {
		return fmt.Errorf("invalid TLS private key: %v", err)
	}

	// Envoy rejects a private key that does not match the certificate.
	if _, err := tls.X509KeyPair(cert, key); err != nil {
		return fmt.Errorf("invalid TLS certificate and private key: %v", err)
	}

	return nil
}

// validCASecret returns an error if the Secret is not of type TLS or Opaque or
// if it doesn't contain a valid CA bundle in the ca.crt key.
func validCASecret(secret *core_v1.Secret) error {
	if secret.Type != core_v1.SecretTypeTLS && secret.Type != core_v1.SecretTypeOpaque {
		return fmt.Errorf("secret type is not %q or %q", core_v1.SecretTypeTLS, core_v1.SecretTypeOpaque)
	}

	if len(secret.Data[CACertificateKey]) == 0 {
		return fmt.Errorf("empty %q key", CACertificateKey)
	}

	if err := validateCABundle(secret.Data[CACertificateKey]); err != nil {
		return fmt.Errorf("invalid CA certificate bundle: %v", err)
	}

	return nil
}

// validCRLSecret returns an error if the Secret is not of type TLS or Opaque or
// if it doesn't contain a valid CRL in the crl.pem key.
func validCRLSecret(secret *core_v1.Secret) error {
	if secret.Type != core_v1.SecretTypeTLS && secret.Type != core_v1.SecretTypeOpaque {
		return fmt.Errorf("secret type is not %q or %q", core_v1.SecretTypeTLS, core_v1.SecretTypeOpaque)
	}

	if len(secret.Data[CRLKey]) == 0 {
		return fmt.Errorf("empty %q key", CRLKey)
	}

	if err := validateCRL(secret.Data[CRLKey]); err != nil {
		return err
	}

	return nil
}

// validJWKSecret returns an error if the Secret is not of type Opaque or
// if it doesn't contain a valid JWKS in the data entry for the given key.
func validJWKSSecret(secret *core_v1.Secret, key string) error {
	if secret.Type != core_v1.SecretTypeOpaque {
		return fmt.Errorf("secret type is not %q", core_v1.SecretTypeOpaque)
	}

	data, ok := secret.Data[key]
	if !ok || len(data) == 0 {
		return fmt.Errorf("missing %q key or empty value", key)
	}

	return validJWKSData(data)
}

// validJWKSData returns an error if data is not a JSON JWKS object (RFC 7517)
func validJWKSData(data []byte) error {
	trim := bytes.TrimSpace(data)
	if len(trim) == 0 {
		return errors.New("empty JWKS")
	}
	var v any
	if err := json.Unmarshal(trim, &v); err != nil {
		return fmt.Errorf("not valid JSON: %w", err)
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return errors.New("JWKS must be a JSON object")
	}
	if keys, hasKeys := obj["keys"]; hasKeys {
		if _, ok := keys.([]any); !ok {
			return errors.New("JWKS \"keys\" must be an array")
		}
		return nil
	}
	return errors.New("JWKS must contain a \"keys\" array")
}

// containsPEMHeader returns true if the given slice contains a string
// that looks like a PEM header block. The problem is that pem.Decode
// does not give us a way to distinguish between a missing PEM block
// and an invalid PEM block. This means that if there is any non-PEM
// data at the end of a byte slice, we would normally detect it as an
// error. However, users of the OpenSSL API check for the
// `PEM_R_NO_START_LINE` error code and would accept files with
// trailing non-PEM data.
func containsPEMHeader(data []byte) bool {
	// A PEM header starts with the begin token.
	start := bytes.Index(data, []byte("-----BEGIN"))
	if start == -1 {
		return false
	}

	// And ends with the end token.
	end := bytes.Index(data[start+10:], []byte("-----"))
	if end == -1 {
		return false
	}

	// And must be on a single line.
	if bytes.Contains(data[start:start+end], []byte("\n")) {
		return false
	}

	return true
}

// validateServingBundle validates that a PEM bundle contains at least one
// certificate, and that the first certificate has a
// CN or SAN set.
func validateServingBundle(data []byte) error {
	var exists bool
	var blocks int
	headers := countPEMHeaders(data)

	// The first PEM in a bundle should always have a CN set.
	i := 0

	for containsPEMHeader(data) {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return errors.New("failed to parse PEM block")
		}
		if block.Type != "CERTIFICATE" {
			return fmt.Errorf("unexpected block type '%s'", block.Type)
		}
		cert, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			return err
		}

		// Only run the CN and SAN checks on the first cert in a bundle
		if i == 0 && !hasCommonName(cert) && !hasSubjectAltNames(cert) {
			return errors.New("certificate has no common name or subject alt name")
		}

		// Only run the key checks on the first cert in a bundle, like Envoy does.
		if i == 0 {
			if err := validatePublicKey(cert); err != nil {
				return err
			}
		}

		exists = true
		i++
		blocks++
	}

	if !exists {
		return errors.New("failed to locate certificate")
	}
	if blocks != headers {
		return errors.New("failed to parse PEM block")
	}

	return nil
}

// validateCABundle validates that a PEM bundle contains at least
// one valid certificate.
func validateCABundle(data []byte) error {
	var exists bool
	var blocks int
	headers := countPEMHeaders(data)

	for containsPEMHeader(data) {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return errors.New("failed to parse PEM block")
		}
		if block.Type != "CERTIFICATE" {
			return fmt.Errorf("unexpected block type '%s'", block.Type)
		}
		if _, err := x509.ParseCertificate(block.Bytes); err != nil {
			return fmt.Errorf("failed to parse certificate: %v", err)
		}

		exists = true
		blocks++
	}

	if !exists {
		return errors.New("failed to locate certificate")
	}
	if blocks != headers {
		return errors.New("failed to parse PEM block")
	}
	return nil
}

// countPEMHeaders returns the number of PEM header lines in data.
// It is used to detect malformed blocks that pem.Decode skips.
func countPEMHeaders(data []byte) int {
	var headers int
	for line := range bytes.Lines(data) {
		line = bytes.TrimRight(line, " \t\r\n")
		if bytes.HasPrefix(line, []byte("-----BEGIN ")) && bytes.HasSuffix(line, []byte("-----")) {
			headers++
		}
	}
	return headers
}

// validatePublicKey checks that the certificate key is supported by Envoy.
func validatePublicKey(c *x509.Certificate) error {
	switch key := c.PublicKey.(type) {
	case *rsa.PublicKey:
		if key.N.BitLen() < 2048 {
			return fmt.Errorf("unsupported RSA key size %d, must be 2048 bits or larger", key.N.BitLen())
		}
	case *ecdsa.PublicKey:
		if key.Curve != elliptic.P256() && key.Curve != elliptic.P384() && key.Curve != elliptic.P521() {
			return fmt.Errorf("unsupported ECDSA curve %s, must be P-256, P-384 or P-521", key.Curve.Params().Name)
		}
	}
	return nil
}

func hasCommonName(c *x509.Certificate) bool {
	return strings.TrimSpace(c.Subject.CommonName) != ""
}

func hasSubjectAltNames(c *x509.Certificate) bool {
	return len(c.DNSNames) > 0 || len(c.IPAddresses) > 0
}

func validatePrivateKey(data []byte) error {
	var keys int
	var blocks int
	headers := countPEMHeaders(data)

	for containsPEMHeader(data) {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return errors.New("failed to parse PEM block")
		}
		switch block.Type {
		case "PRIVATE KEY":
			if _, err := x509.ParsePKCS8PrivateKey(block.Bytes); err != nil {
				return err
			}
			keys++
		case "RSA PRIVATE KEY":
			if _, err := x509.ParsePKCS1PrivateKey(block.Bytes); err != nil {
				return err
			}
			keys++
		case "EC PRIVATE KEY":
			if _, err := x509.ParseECPrivateKey(block.Bytes); err != nil {
				return err
			}
			keys++
		case "EC PARAMETERS":
			// ignored
		default:
			return fmt.Errorf("unexpected block type '%s'", block.Type)
		}
		blocks++
	}

	switch keys {
	case 0:
		return errors.New("failed to locate private key")
	case 1:
	default:
		return errors.New("multiple private keys")
	}
	if blocks != headers {
		return errors.New("failed to parse PEM block")
	}
	return nil
}

// validateCRL checks that PEM file contains at least one CRL and that
// all CRLs can be parsed.
func validateCRL(data []byte) error {
	var exists bool
	var blocks int
	headers := countPEMHeaders(data)

	for containsPEMHeader(data) {
		var block *pem.Block
		block, data = pem.Decode(data)
		if block == nil {
			return errors.New("failed to parse PEM block")
		}
		if block.Type == "X509 CRL" {
			if _, err := x509.ParseRevocationList(block.Bytes); err != nil {
				return fmt.Errorf("failed to parse CRL: %v", err)
			}
			exists = true
		}
		blocks++
	}

	if !exists {
		return errors.New("failed to locate CRL")
	}
	if blocks != headers {
		return errors.New("failed to parse PEM block")
	}
	return nil
}
