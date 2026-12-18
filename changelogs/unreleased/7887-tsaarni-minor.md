## Reject invalid certificates and CRLs

Contour now rejects certificates and CRLs that Envoy does not accept. Previously, Contour sent them to Envoy, and Envoy rejected the configuration of the whole HTTPS listener. Envoy kept using its previous configuration and ignored all later updates, also for other virtual hosts, until the Secret was fixed.

After upgrading, the following are rejected:

- CA certificates and CRLs that cannot be parsed
- malformed PEM blocks
- TLS certificates with an RSA key smaller than 2048 bits or an ECDSA P-224 key
- TLS private keys that do not match the certificate
- CA certificates with a negative serial number
- `spec.virtualhost.tls.clientValidation` without `caSecret`, unless `skipClientCertValidation` is set. Such HTTPProxies were already marked invalid but were still served.
