We are delighted to present version v1.34.0 of Contour, our layer 7 HTTP reverse proxy for Kubernetes clusters.

A big thank you to everyone who contributed to the release.


- [Security Fixes](#security-fixes)
- [Minor Changes](#minor-changes)
- [Other Changes](#other-changes)
- [Docs Changes](#docs-changes)
- [Deprecations/Removals](#deprecation-and-removal-notices)
- [Installing/Upgrading](#installing-and-upgrading)
- [Compatible Kubernetes Versions](#compatible-kubernetes-versions)
- [Community Thanks!](#community-thanks)

# Security Fixes

## Security fix for [GHSA-4fmh-vp5p-g4xh](https://github.com/projectcontour/contour/security/advisories/GHSA-4fmh-vp5p-g4xh)

Included HTTPProxy can receive requests for similar prefixes by using regex.

## Security fix for [GHSA-4mqw-68xc-fp79](https://github.com/projectcontour/contour/security/advisories/GHSA-4mqw-68xc-fp79)

Invalid CA certificates, CRLs or TLS certificates can block TLS updates for all virtual hosts.

## Security fix for [GHSA-h595-jx2x-823q](https://github.com/projectcontour/contour/security/advisories/GHSA-h595-jx2x-823q)

Values that Envoy rejects can block configuration updates for all virtual hosts.

## Security fix for [GHSA-6qhp-w7hm-8v6x](https://github.com/projectcontour/contour/security/advisories/GHSA-6qhp-w7hm-8v6x)

Services in different namespaces with long names can share one Envoy cluster.


# Minor Changes

## TLS fingerprinting with JA3 and JA4

Make it possible to enable TLS fingerprinting in Envoy's TLS Inspector Listener filter, useful for security monitoring, analytics, and bot detection. Provides independent control over JA3 and JA4 fingerprinting methods.

Fingerprints can be consumed by:
- Logging in access logs using `%TLS_JA3_FINGERPRINT%` / `%TLS_JA4_FINGERPRINT%` format operators or the `tls_ja3_fingerprint` / `tls_ja4_fingerprint` JSON log fields.
- Setting dynamic request headers to forward fingerprints to backend services (e.g. `%TLS_JA3_FINGERPRINT%` / `%TLS_JA4_FINGERPRINT%` in header policy values).

(#7372, @WUMUXIAN)

## Allow configurable client_sampling and random_sampling for tracing

Added support for configuring client_sampling and random_sampling in Contour's tracing configuration, allowing more granular control over trace sampling rates as per Envoy's tracing documentation.

(#7373, @WUMUXIAN)

## Contour now supports HTTP external authorization services

With this change, Contour supports HTTP external authorization services in addition to gRPC.
This expands compatibility with a broader range of authorization providers and
allows operators to choose the protocol that best fits their environment.

(#7418, @therealak12)

## HTTPProxy JWT providers can load JWKS from a Kubernetes Secret

HTTPProxy JWT providers now support loading JWKS from a Kubernetes Secret via `localJWKS`, in addition to fetching keys from a remote endpoint with `remoteJWKS`.
Each provider must specify exactly one of these sources.
See the [JWT verification documentation](https://projectcontour.io/docs/1.34/config/jwt-verification) for configuration details.

(#7502, @nissy-dev)

## Derive X-Forwarded-Proto from the PROXY protocol destination port

Contour now exposes Envoy's `forward_proto_config` through the new PROXY protocol settings, `listener.proxy-protocol-settings` in the configuration file and `spec.envoy.listener.proxyProtocolSettings` in `ContourConfiguration`.
When a layer 4 load balancer in front of Envoy terminates TLS and forwards plaintext with PROXY protocol, Envoy can set `X-Forwarded-Proto` from the destination port in the PROXY protocol header (for example `https` for 443 and `http` for 80) instead of always `http`, so backends and HTTPProxy routes see the scheme the client used.
The setting requires `useProxyProtocol`.

(#7753, @zezaeoh)

## Align input validation with Envoy limits

Contour now rejects values that Envoy does not accept. Previously, Contour sent these values to Envoy, and Envoy rejected the configuration. Envoy kept using its previous configuration and ignored all later updates until the value was fixed.

After upgrading, resources with such values are rejected. These values did not work before the upgrade either.

The checks cover `HTTPProxy`, `ExtensionService`, `HTTPRoute`, `GRPCRoute`, `Ingress`, `ContourConfiguration`, `ContourDeployment` and the Contour configuration file, and include:

- NUL, CR or LF in header names, path rewrites, redirects and subject names
- control characters in health check path and host
- header values longer than 16384 bytes
- out of range weights, timeouts and durations, and negative numbers
- regular expressions using \x{...}, \p, \P or octal escapes above \377; use \xHH instead

See [#7827](https://github.com/projectcontour/contour/pull/7827) for the full list of fields.

(#7827, @tsaarni)

## Configurable healthy panic threshold for HTTPProxy health checks

HTTPProxy `healthCheckPolicy` and `tcpproxy.healthCheckPolicy` now support a `panicThreshold` field, which sets Envoy's healthy panic threshold for the upstream cluster as a percentage between 0 and 100.
When the percentage of healthy hosts drops below the threshold, Envoy ignores health check results and balances traffic across all hosts instead of only the healthy ones.
The default of 0 keeps panic mode disabled, which is the existing behavior.
See the [health checks documentation](https://projectcontour.io/docs/1.34/config/health-checks/#panic-threshold) for details.

(#7829, @NopeCharon)

## Reject permitInsecure routes with JWT verification or authorization

JWT verification and virtual host authorization are only supported on TLS, so they were never applied to `permitInsecure` routes over plain HTTP.
HTTPProxies with this combination are now rejected instead of silently accepted.
To serve the route over HTTP without them, set `jwtVerificationPolicy.disabled` and `authPolicy.disabled` on the route.

(#7885, @tsaarni)

## Reject invalid certificates and CRLs

Contour now rejects certificates and CRLs that Envoy does not accept. Previously, Contour sent them to Envoy, and Envoy rejected the configuration of the whole HTTPS listener. Envoy kept using its previous configuration and ignored all later updates, also for other virtual hosts, until the Secret was fixed.

After upgrading, the following are rejected:

- CA certificates and CRLs that cannot be parsed
- malformed PEM blocks
- TLS certificates with an RSA key smaller than 2048 bits or an ECDSA P-224 key
- TLS private keys that do not match the certificate
- CA certificates with a negative serial number
- `spec.virtualhost.tls.clientValidation` without `caSecret`, unless `skipClientCertValidation` is set. Such HTTPProxies were already marked invalid but were still served.

(#7887, @tsaarni)


# Other Changes
- Removed deprecated preserveUnknownFields field from CRDs. (#7283, @shivamx64)
- Add `maxConnectionsToAcceptPerSocketEvent` field to ContourConfiguration CRD and `max-connections-to-accept-per-socket-event` to the Contour configuration file. This configures the maximum number of connections Envoy will accept from the kernel per event loop iteration. (#7292, @kimiyasharifi)
- Fix HTTPProxy retry policy `numRetries: -1` not disabling retries. Envoy used its default of 1 retry instead. (#7525, @SAY-5)
- Add support for configuring arbitrary Envoy runtime settings via `runtime-settings` in the Contour configuration file or `spec.envoy.runtimeSettings` in `ContourConfiguration` CRD, intended for cases such as disabling a new Envoy feature that breaks existing functionality. (#7572, @tsaarni)
- Adds support for configuring ECDH curves on Envoy TLS listeners and upstream TLS connections. (#7599, @joboon)
- Adds support for the `%TRACE_ID%` and `%SPAN_ID%` Envoy access log operators. (#7635, @AkashKumar7902)
- HTTPProxy `HeaderMatchCondition.name` and `Include.name` now require a non-empty value, matching their documented required status. (#7641, @pujitha24)
- Normalize and restrict loopback IP addresses in ExternalName service validation. (#7659, @BeiHou1127)
- Added field selectors for secrets to exclude Helm secrets and Kubernetes service account tokens (#7661, @mdenushev)
- Adds ContourDeployment.spec.envoy.networkPublishing.loadBalancerSourceRanges and loadBalancerClass so the Gateway provisioner can configure Envoy LoadBalancer Service source ranges and class. (#7665, @VedantMadane)
- Add support for limiting the maximum request body size with `listener.max-request-body-bytes` in the Contour configuration file or `spec.envoy.listener.maxRequestBodyBytes` in the `ContourConfiguration` CRD. Requests with a larger body are rejected with 413. The limit applies to all routes and is not compatible with WebSocket or gRPC client-streaming and bidirectional streaming calls: it counts the total data the client sends over the connection or call, so long-lived streams are closed once the limit is reached, even if each message is small. (#7683, @ivaradi)
- Updates kind node image for e2e tests to Kubernetes 1.37. Supported/tested Kubernetes versions are now 1.37, 1.36 and 1.35. (#7696, @tsaarni)
- HTTP compression can now be configured with a list of algorithms via `compression.algorithms` in the configuration file or `spec.envoy.listener.compression.algorithms` in the `ContourConfiguration` CRD. Envoy negotiates the encoding from the request `Accept-Encoding` header. An empty `algorithms` list disables compression. The existing `algorithm` field is deprecated. (#7699, @anonrig)
- Fix an Ingress whose `projectcontour.io/tls-minimum-protocol-version` annotation is greater than its `projectcontour.io/tls-maximum-protocol-version` annotation stopping TLS virtual host processing for all remaining Ingresses. Only the misconfigured Ingress is now skipped. (#7775, @NopeCharon)
- HTTPProxy health check `expectedStatuses` ranges whose start is not less than their end are now ignored with a warning in the HTTPProxy status, instead of being passed through to Envoy, which rejects the resulting cluster. (#7777, @NopeCharon)
- Updates Envoy to v1.40.2. See the [Envoy release notes](https://www.envoyproxy.io/docs/envoy/v1.40.2/version_history/v1.40/v1.40.2) for more information about the content of the release. (#7786, @tsaarni)
- The Envoy compressor filter is now configured with `content_type_matcher` instead of the `content_type` field deprecated in Envoy 1.40. The compressed content types are unchanged. (#7792, @NopeCharon)
- Negative durations in timeout settings are now rejected instead of being passed to Envoy, which rejected them. An Ingress with a negative `projectcontour.io/response-timeout`, `projectcontour.io/request-timeout` or `projectcontour.io/per-try-timeout` annotation now gets the default timeout, and a negative timeout in the Contour configuration is reported as an error at startup. (#7799, @NopeCharon)
- Adds an `Ingress Class` printer column to the HTTPProxy CRD, so `kubectl get httpproxy` shows `spec.ingressClassName`. (#7801, @cvas22)
- Fix routes with cookieRewritePolicies not returning 421 for misdirected requests. (#7803, @tsaarni)
- HTTPProxy and Gateway API header policies now reject header values (including `Host` rewrite values) that contain a NUL, CR or LF character, such as a trailing newline from a YAML block scalar. Envoy rejects such values, and with them the whole route configuration of the listener, which blocked route updates for every other virtual host on it. The HTTPProxy or route now reports the invalid header in its status instead. (#7809, @NopeCharon)
- Fix HTTPProxy IP filter policies being partially applied when an invalid CIDR is followed by a valid one. The virtual host or route is now rejected, the same as when the last CIDR is invalid. (#7818, @RaphaelFakhri)
- Remote JWKS clusters now set `alt_stat_name` to `dnsname_<scheme>_<host>_<port>` (dots in the host replaced by `_`), so the `envoy_cluster_name` label in Envoy metrics is no longer cut at the first dot of the hostname and stays stable for the same upstream server. (#7821, @lbarrosby)
- Routes and TCP proxies to the same Service that differ only in health check host, expected statuses, TCP health check settings, or in upstream validation subject names or CAs after the first one now get their own Envoy cluster, instead of being merged into one cluster with another route's settings. (#7836, @lbarrosby)
- HTTPProxy per-route `requestHeadersPolicy` and `responseHeadersPolicy` no longer expand `%CONTOUR_SERVICE_NAME%` and `%CONTOUR_SERVICE_PORT%` with the service of a previous route. These variables are only available in per-service header policies and now stay literal on every route-level policy, as documented. (#7845, @BahaaMattar)
- Validate that `regex` path conditions in included HTTPProxies only match paths under the include prefix. (#7871, @tsaarni)
- `contour certgen` and the Gateway provisioner now generate ECDSA P-384 keys instead of RSA 2048-bit keys for the xDS TLS certificates. (#7873, @tsaarni)
- Updates Go to go1.27.5. See the [Go release notes](https://go.dev/doc/devel/release#go1.27.minor) for more information about the content of the release. (#7880, @tsaarni)
- Envoy cluster and TLS secret names now include a SHA-256 hash of the full namespace, name and settings, so two different clusters or secrets can no longer share a name.
  The names shown in the Envoy admin interface change once after upgrading. Cluster statistics keep their names.
  If Envoy keeps running during the upgrade, some requests can briefly fail with 503 and existing connections are drained. (#7894, @tsaarni)


# Docs Changes
- The example test application used in the deployment and Gateway API guides is now `registry.k8s.io/gateway-api/conformance/echo-basic`, replacing the unavailable `gcr.io/kuar-demo/kuard-amd64` image. (#7526, @SAY-5)
- Clarify HTTPProxy match condition precedence and query parameter name case sensitivity in the request routing docs. (#7538, @alliasgher)
- Fix the tracing guide's OpenTelemetry Collector configuration so it uses the supported debug exporter. (#7838, @git-jxj)
- Clarify that global external authorization applies only to `HTTPProxy`. (#7870, @tsaarni)
- Fix HTTPProxy examples in the request rewriting and request routing docs that the CRD rejects: host header rewrite, request hash `parameterName` and internal redirects. (#7874, @tausif-ahmed-guardian)


# Deprecation and Removal Notices

- The single compression algorithm field, `compression.algorithm` in the Contour configuration file and `spec.envoy.listener.compression.algorithm` in the `ContourConfiguration` CRD, is deprecated. Use `algorithms` instead. (#7699, @anonrig)


# Installing and Upgrading

For a fresh install of Contour, consult the [getting started documentation](https://projectcontour.io/getting-started/).

To upgrade an existing Contour installation, please consult the [upgrade documentation](https://projectcontour.io/resources/upgrading/).


# Compatible Kubernetes Versions

Contour v1.34.0 is tested against Kubernetes 1.35 through 1.37.

# Community Thanks!
We’re immensely grateful for all the community contributions that help make Contour even better! For this release, special thanks go out to the following contributors:

- @AkashKumar7902
- @BahaaMattar
- @BeiHou1127
- @NopeCharon
- @RaphaelFakhri
- @SAY-5
- @VedantMadane
- @WUMUXIAN
- @alliasgher
- @anonrig
- @cvas22
- @git-jxj
- @ivaradi
- @joboon
- @kimiyasharifi
- @lbarrosby
- @mdenushev
- @nissy-dev
- @pujitha24
- @shivamx64
- @tausif-ahmed-guardian
- @therealak12
- @zezaeoh


# Are you a Contour user? We would love to know!
If you're using Contour and want to add your organization to our adopters list, please visit this [page](https://projectcontour.io/resources/adopters/). If you prefer to keep your organization name anonymous but still give us feedback into your usage and scenarios for Contour, please post on this [GitHub thread](https://github.com/projectcontour/contour/issues/1269).
