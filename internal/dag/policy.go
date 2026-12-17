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
	"errors"
	"fmt"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
	networking_v1 "k8s.io/api/networking/v1"
	utilerrors "k8s.io/apimachinery/pkg/util/errors"
	"k8s.io/apimachinery/pkg/util/sets"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"
	gatewayapi_v1 "sigs.k8s.io/gateway-api/apis/v1"

	contour_v1 "github.com/projectcontour/contour/apis/projectcontour/v1"
	contour_v1alpha1 "github.com/projectcontour/contour/apis/projectcontour/v1alpha1"
	"github.com/projectcontour/contour/internal/annotation"
	"github.com/projectcontour/contour/internal/timeout"
)

const (
	// LoadBalancerPolicyWeightedLeastRequest specifies the backend with least
	// active requests will be chosen by the load balancer.
	LoadBalancerPolicyWeightedLeastRequest = "WeightedLeastRequest"

	// LoadBalancerPolicyRandom denotes the load balancer will choose a random
	// backend when routing a request.
	LoadBalancerPolicyRandom = "Random"

	// LoadBalancerPolicyRoundRobin denotes the load balancer will route
	// requests in a round-robin fashion among backend instances.
	LoadBalancerPolicyRoundRobin = "RoundRobin"

	// LoadBalancerPolicyCookie denotes load balancing will be performed via a
	// Contour specified cookie.
	LoadBalancerPolicyCookie = "Cookie"

	// LoadBalancerPolicyRequestHash denotes request attribute hashing is used
	// to make load balancing decisions.
	LoadBalancerPolicyRequestHash = "RequestHash"
)

// match "%REQ(<X-Foo-Bar>)%"
var hostRewriteHeaderRegex = regexp.MustCompile(`%REQ\(([A-Za-z0-9-]+)\)%`)

// retryOn transforms a slice of retry on values to a comma-separated string.
// CRD validation ensures that all retry on values are valid.
func retryOn(ron []contour_v1.RetryOn) string {
	if len(ron) == 0 {
		return "5xx"
	}

	ss := make([]string, len(ron))
	for i, value := range ron {
		ss[i] = string(value)
	}
	return strings.Join(ss, ",")
}

func retryPolicy(rp *contour_v1.RetryPolicy) (*RetryPolicy, error) {
	if rp == nil {
		return nil, nil
	}

	// If PerTryTimeout is not a valid duration string, use the Envoy default
	// value, otherwise use the provided value.
	// TODO(sk) it might make sense to change the behavior here to be consistent
	// with other timeout parsing, meaning use timeout.Parse which would result
	// in a disabled per-try timeout if the input was not a valid duration.
	perTryTimeout := timeout.DefaultSetting()
	if perTryDuration, err := time.ParseDuration(rp.PerTryTimeout); err == nil {
		// timeout.Parse rejects durations that Envoy does not accept.
		if _, err := timeout.Parse(rp.PerTryTimeout); err != nil {
			return nil, err
		}
		perTryTimeout = timeout.DurationSetting(perTryDuration)
	}

	numRetries := rp.NumRetries
	// If set to -1, then retries set to 0. If set to 0 or
	// not supplied, the value is set to the Envoy default of 1.
	// Otherwise the value supplied is returned.
	// CRD validation guarantees -1 is the minimum value.
	switch rp.NumRetries {
	case -1:
		numRetries = 0
	case 1, 0:
		numRetries = 1
	}

	return &RetryPolicy{
		RetryOn:              retryOn(rp.RetryOn),
		RetriableStatusCodes: rp.RetriableStatusCodes,
		NumRetries:           uint32(numRetries), //nolint:gosec // disable G115
		PerTryTimeout:        perTryTimeout,
	}, nil
}

func headersPolicyService(defaultPolicy *HeadersPolicy, policy *contour_v1.HeadersPolicy, allowHostRewrite bool, dynamicHeaders map[string]string) (*HeadersPolicy, error) {
	if defaultPolicy == nil {
		return headersPolicyRoute(policy, allowHostRewrite, dynamicHeaders)
	}
	userPolicy, err := headersPolicyRoute(policy, allowHostRewrite, dynamicHeaders)
	if err != nil {
		return nil, err
	}
	if userPolicy == nil {
		userPolicy = &HeadersPolicy{}
	}

	if userPolicy.Set == nil {
		userPolicy.Set = make(map[string]string, len(defaultPolicy.Set))
	}
	for k, v := range defaultPolicy.Set {
		key := http.CanonicalHeaderKey(k)
		if key == "Host" {
			if !allowHostRewrite {
				return nil, fmt.Errorf("rewriting %q header is not supported", key)
			}
			if len(userPolicy.HostRewrite) == 0 {
				if err := validateHeaderValue(v); err != nil {
					return nil, fmt.Errorf("invalid set header %q: %v", key, err)
				}
				// check for the hostRewriteHeader on the service. Return error if set since this
				// is not supported on envoy.
				if HostRewriteHeader := extractHostRewriteHeaderValue(v); HostRewriteHeader != "" {
					return nil, fmt.Errorf("rewriting %q host header with dynamic value is not supported on service", key)
				}
				if err := validateHostRewrite(v); err != nil {
					return nil, err
				}
				userPolicy.HostRewrite = v
			}
			continue
		}
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			return nil, fmt.Errorf("invalid set header %q: %v", key, msgs)
		}
		// if the user policy set on the object does not contain this header then use the default
		if _, exists := userPolicy.Set[key]; !exists {
			if err := validateHeaderValue(v); err != nil {
				return nil, fmt.Errorf("invalid set header %q: %v", key, err)
			}
			value := escapeHeaderValue(v, dynamicHeaders)
			if err := validateHeaderValueLength(value); err != nil {
				return nil, fmt.Errorf("invalid set header %q: %v", key, err)
			}
			userPolicy.Set[key] = value
		}
	}
	// add any default remove header policy if not already set
	remove := sets.NewString()
	for _, entry := range userPolicy.Remove {
		remove.Insert(entry)
	}
	for _, entry := range defaultPolicy.Remove {
		key := http.CanonicalHeaderKey(entry)
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			return nil, fmt.Errorf("invalid set header %q: %v", key, msgs)
		}
		if !remove.Has(key) {
			userPolicy.Remove = append(userPolicy.Remove, key)
		}
	}

	return userPolicy, nil
}

func headersPolicyRoute(policy *contour_v1.HeadersPolicy, allowHostRewrite bool, dynamicHeaders map[string]string) (*HeadersPolicy, error) {
	if policy == nil {
		return nil, nil
	}

	set := make(map[string]string, len(policy.Set))
	hostRewrite := ""
	hostRewriteHeader := ""
	for _, entry := range policy.Set {
		key := http.CanonicalHeaderKey(entry.Name)
		if _, ok := set[key]; ok {
			return nil, fmt.Errorf("duplicate header addition: %q", key)
		}
		if err := validateHeaderValue(entry.Value); err != nil {
			return nil, fmt.Errorf("invalid set header %q: %v", key, err)
		}
		if key == "Host" {
			if !allowHostRewrite {
				return nil, fmt.Errorf("rewriting %q header is not supported", key)
			}
			if extractedHostRewriteHeader := extractHostRewriteHeaderValue(entry.Value); extractedHostRewriteHeader != "" {
				hostRewriteHeader = http.CanonicalHeaderKey(extractedHostRewriteHeader)
				continue
			}
			if err := validateHostRewrite(entry.Value); err != nil {
				return nil, err
			}
			hostRewrite = entry.Value
			continue
		}
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			return nil, fmt.Errorf("invalid set header %q: %v", key, msgs)
		}
		value := escapeHeaderValue(entry.Value, dynamicHeaders)
		if err := validateHeaderValueLength(value); err != nil {
			return nil, fmt.Errorf("invalid set header %q: %v", key, err)
		}
		set[key] = value
	}

	remove := sets.NewString()
	for _, entry := range policy.Remove {
		key := http.CanonicalHeaderKey(entry)
		if remove.Has(key) {
			return nil, fmt.Errorf("duplicate header removal: %q", key)
		}
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			return nil, fmt.Errorf("invalid remove header %q: %v", key, msgs)
		}
		remove.Insert(key)
	}
	rl := remove.List()

	if len(set) == 0 {
		set = nil
	}
	if len(rl) == 0 {
		rl = nil
	}

	return &HeadersPolicy{
		Set:               set,
		HostRewrite:       hostRewrite,
		HostRewriteHeader: hostRewriteHeader,
		Remove:            rl,
	}, nil
}

func validateHostRewrite(value string) error {
	host := value
	hasPort := false

	if h, port, err := net.SplitHostPort(value); err == nil {
		host = h
		hasPort = true
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return fmt.Errorf("invalid host rewrite %q: invalid port %q", value, port)
		}
	}

	if strings.HasPrefix(value, "[") {
		if !hasPort {
			if !strings.HasSuffix(value, "]") {
				return fmt.Errorf("invalid host rewrite %q: invalid IPv6 literal", value)
			}

			host = value[1 : len(value)-1]
		}

		if strings.ContainsAny(host, "[]") || !strings.Contains(host, ":") || net.ParseIP(host) == nil {
			return fmt.Errorf("invalid host rewrite %q: invalid IPv6 literal", value)
		}

		return nil
	}

	if strings.HasSuffix(value, "]") {
		return fmt.Errorf("invalid host rewrite %q: invalid IPv6 literal", value)
	}

	if net.ParseIP(host) != nil {
		if strings.Contains(host, ":") {
			return fmt.Errorf("invalid host rewrite %q: invalid IPv6 literal", value)
		}

		return nil
	}

	host = strings.TrimSuffix(host, ".")
	if strings.IndexFunc(host, func(r rune) bool { return r > 127 }) != -1 {
		return fmt.Errorf("invalid host rewrite %q: non-ASCII hostname", value)
	}

	host = strings.ToLower(host)
	if msgs := validation.IsDNS1123Subdomain(host); len(msgs) != 0 {
		return fmt.Errorf("invalid host rewrite %q: %v", value, msgs)
	}

	for _, label := range strings.Split(host, ".") {
		if msgs := validation.IsDNS1123Label(label); len(msgs) != 0 {
			return fmt.Errorf("invalid host rewrite %q: %v", value, msgs)
		}
	}

	return nil
}

// extractHostRewriteHeaderValue returns the value of the header
func extractHostRewriteHeaderValue(s string) string {
	matches := hostRewriteHeaderRegex.FindStringSubmatch(s)

	if len(matches) == 2 {
		return strings.TrimSpace(matches[1])
	}

	return ""
}

// validateHeaderValue returns an error if the supplied header value contains
// a NUL, CR or LF character. Envoy rejects the whole route configuration if
// a header value, or the Host rewrite value, contains any of these characters.
func validateHeaderValue(value string) error {
	if strings.ContainsAny(value, "\x00\r\n") {
		return errors.New("value must not contain NUL, CR or LF characters")
	}
	return nil
}

// maxHeaderValueLength is the maximum length of a header value that Envoy accepts in route configuration.
// https://github.com/envoyproxy/envoy/blob/v1.40.2/api/envoy/config/core/v3/base.proto#L425
const maxHeaderValueLength = 16384

// validateHeaderValueLength returns an error if the header value is longer than Envoy accepts after escaping.
func validateHeaderValueLength(value string) error {
	if len(value) > maxHeaderValueLength {
		return fmt.Errorf("value must not be longer than %d bytes", maxHeaderValueLength)
	}
	return nil
}

// headersPolicyGatewayAPI builds a *HeaderPolicy for the supplied HTTPHeaderFilter.
// TODO: Take care about the order of operators once https://github.com/kubernetes-sigs/gateway-api/issues/480 was solved.
func headersPolicyGatewayAPI(hf *gatewayapi_v1.HTTPHeaderFilter, headerPolicyType string) (*HeadersPolicy, error) {
	var (
		remove      = sets.NewString()
		hostRewrite = ""
		errlist     = []error{}
	)

	addOrSetHeader := func(headers []gatewayapi_v1.HTTPHeader, op string) map[string]string {
		m := make(map[string]string, len(headers))

		for _, header := range headers {
			key := http.CanonicalHeaderKey(string(header.Name))
			if _, ok := m[key]; ok {
				errlist = append(errlist, fmt.Errorf("duplicate header addition: %q", key))
				continue
			}
			if err := validateHeaderValue(header.Value); err != nil {
				errlist = append(errlist, fmt.Errorf("invalid %s header %q: %v", op, key, err))
				continue
			}
			if key == "Host" && (headerPolicyType == string(gatewayapi_v1.HTTPRouteFilterRequestHeaderModifier) ||
				headerPolicyType == string(gatewayapi_v1.GRPCRouteFilterRequestHeaderModifier)) {
				hostRewrite = header.Value
				continue
			}
			if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
				errlist = append(errlist, fmt.Errorf("invalid %s header %q: %v", op, key, msgs))
				continue
			}
			m[key] = escapeHeaderValue(header.Value, nil)
		}
		return m
	}

	set := addOrSetHeader(hf.Set, "set")
	add := addOrSetHeader(hf.Add, "add")

	for _, k := range hf.Remove {
		key := http.CanonicalHeaderKey(k)
		if remove.Has(key) {
			errlist = append(errlist, fmt.Errorf("duplicate header removal: %q", key))
			continue
		}
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			errlist = append(errlist, fmt.Errorf("invalid remove header %q: %v", key, msgs))
			continue
		}
		remove.Insert(key)
	}
	rl := remove.List()

	if len(set) == 0 {
		set = nil
	}
	if len(rl) == 0 {
		rl = nil
	}

	return &HeadersPolicy{
		Add:         add,
		Set:         set,
		HostRewrite: hostRewrite,
		Remove:      rl,
	}, utilerrors.NewAggregate(errlist)
}

func escapeHeaderValue(value string, dynamicHeaders map[string]string) string {
	// Envoy supports %-encoded variables, so literal %'s in the header's value must be escaped.  See:
	// https://www.envoyproxy.io/docs/envoy/latest/configuration/http/http_conn_man/headers#custom-request-response-headers
	// Only allow a specific set of known good Envoy dynamic headers to pass through unescaped
	if !strings.Contains(value, "%") {
		return value
	}
	escapedValue := strings.ReplaceAll(value, "%", "%%")
	for dynamicVar, dynamicVal := range dynamicHeaders {
		escapedValue = strings.ReplaceAll(escapedValue, "%%"+dynamicVar+"%%", dynamicVal)
	}
	for _, envoyVar := range []string{
		"DOWNSTREAM_REMOTE_ADDRESS",
		"DOWNSTREAM_REMOTE_ADDRESS_WITHOUT_PORT",
		"DOWNSTREAM_LOCAL_ADDRESS",
		"DOWNSTREAM_LOCAL_ADDRESS_WITHOUT_PORT",
		"DOWNSTREAM_LOCAL_PORT",
		"DOWNSTREAM_LOCAL_URI_SAN",
		"DOWNSTREAM_PEER_URI_SAN",
		"DOWNSTREAM_LOCAL_SUBJECT",
		"DOWNSTREAM_PEER_SUBJECT",
		"DOWNSTREAM_PEER_ISSUER",
		"DOWNSTREAM_TLS_SESSION_ID",
		"DOWNSTREAM_TLS_CIPHER",
		"DOWNSTREAM_TLS_VERSION",
		"DOWNSTREAM_PEER_FINGERPRINT_256",
		"DOWNSTREAM_PEER_FINGERPRINT_1",
		"DOWNSTREAM_PEER_SERIAL",
		"DOWNSTREAM_PEER_CERT",
		"DOWNSTREAM_PEER_CERT_V_START",
		"DOWNSTREAM_PEER_CERT_V_END",
		"HOSTNAME",
		"PROTOCOL",
		"UPSTREAM_REMOTE_ADDRESS",
		"RESPONSE_FLAGS",
		"RESPONSE_CODE_DETAILS",
		"TLS_JA3_FINGERPRINT",
		"TLS_JA4_FINGERPRINT",
	} {
		escapedValue = strings.ReplaceAll(escapedValue, "%%"+envoyVar+"%%", "%"+envoyVar+"%")
	}
	// REQ(header-name)
	validReqEnvoyVar := regexp.MustCompile(`%(%REQ\(:?[\w-]+(\?:?[\w-]+)?\)(:\d+)?%)%`)
	escapedValue = validReqEnvoyVar.ReplaceAllString(escapedValue, "$1")
	return escapedValue
}

func cookieRewritePolicies(policies []contour_v1.CookieRewritePolicy) ([]CookieRewritePolicy, error) {
	validPolicies := make([]CookieRewritePolicy, 0, len(policies))
	cookieNames := map[string]struct{}{}
	for _, p := range policies {
		if _, exists := cookieNames[p.Name]; exists {
			return nil, fmt.Errorf("duplicate cookie rewrite rule for cookie %q", p.Name)
		}
		cookieNames[p.Name] = struct{}{}
		policiesSet := 0
		var path *string
		if p.PathRewrite != nil {
			policiesSet++
			path = ptr.To(p.PathRewrite.Value)
		}
		var domain *string
		if p.DomainRewrite != nil {
			policiesSet++
			domain = ptr.To(p.DomainRewrite.Value)
		}
		var secure *bool
		if p.Secure != nil {
			policiesSet++
			secure = p.Secure
		}
		if p.SameSite != nil {
			policiesSet++
		}
		if policiesSet == 0 {
			return nil, fmt.Errorf("no attributes rewritten for cookie %q", p.Name)
		}
		validPolicies = append(validPolicies, CookieRewritePolicy{
			Name:     p.Name,
			Path:     path,
			Domain:   domain,
			Secure:   secure,
			SameSite: p.SameSite,
		})
	}
	if len(validPolicies) == 0 {
		return nil, nil
	}
	return validPolicies, nil
}

// ingressRetryPolicy builds a RetryPolicy from ingress annotations.
func ingressRetryPolicy(ingress *networking_v1.Ingress, log logrus.FieldLogger) *RetryPolicy {
	retryOn := annotation.ContourAnnotation(ingress, "retry-on")
	if len(retryOn) < 1 {
		return nil
	}

	// if there is a non empty retry-on annotation, build a RetryPolicy manually.
	rp := &RetryPolicy{
		RetryOn:    retryOn,
		NumRetries: annotation.NumRetries(ingress),
	}

	perTryTimeout, err := annotation.PerTryTimeout(ingress)
	if err != nil {
		log.WithError(err).Error("Error parsing per-try-timeout annotation")

		return rp
	}

	rp.PerTryTimeout = perTryTimeout
	return rp
}

func ingressTimeoutPolicy(ingress *networking_v1.Ingress, log logrus.FieldLogger) RouteTimeoutPolicy {
	response := annotation.ContourAnnotation(ingress, "response-timeout")
	if len(response) == 0 {
		// Note: due to a misunderstanding the name of the annotation is
		// request timeout, but it is actually applied as a timeout on
		// the response body.
		response = annotation.ContourAnnotation(ingress, "request-timeout")
		if len(response) == 0 {
			return RouteTimeoutPolicy{
				ResponseTimeout:   timeout.DefaultSetting(),
				IdleStreamTimeout: timeout.DefaultSetting(),
			}
		}
	}
	// if the request timeout annotation is present on this ingress
	// construct and use the HTTPProxy timeout policy logic.
	tp, _, err := timeoutPolicy(&contour_v1.TimeoutPolicy{
		Response: response,
	}, 0)
	if err != nil {
		log.WithError(err).Error("Error parsing response-timeout annotation, using the default value")
		return RouteTimeoutPolicy{}
	}

	return tp
}

func timeoutPolicy(tp *contour_v1.TimeoutPolicy, connectTimeout time.Duration) (RouteTimeoutPolicy, ClusterTimeoutPolicy, error) {
	if tp == nil {
		rtp := RouteTimeoutPolicy{
			ResponseTimeout:   timeout.DefaultSetting(),
			IdleStreamTimeout: timeout.DefaultSetting(),
		}
		ctp := ClusterTimeoutPolicy{
			IdleConnectionTimeout: timeout.DefaultSetting(),
			ConnectTimeout:        connectTimeout,
		}
		return rtp, ctp, nil
	}

	responseTimeout, err := timeout.Parse(tp.Response)
	if err != nil {
		return RouteTimeoutPolicy{}, ClusterTimeoutPolicy{}, fmt.Errorf("error parsing response timeout: %w", err)
	}

	idleStreamTimeout, err := timeout.Parse(tp.Idle)
	if err != nil {
		return RouteTimeoutPolicy{}, ClusterTimeoutPolicy{}, fmt.Errorf("error parsing idle timeout: %w", err)
	}

	idleConnectionTimeout, err := timeout.Parse(tp.IdleConnection)
	if err != nil {
		return RouteTimeoutPolicy{}, ClusterTimeoutPolicy{}, fmt.Errorf("error parsing idle connection timeout: %w", err)
	}

	rtp := RouteTimeoutPolicy{
		ResponseTimeout:   responseTimeout,
		IdleStreamTimeout: idleStreamTimeout,
	}
	ctp := ClusterTimeoutPolicy{
		IdleConnectionTimeout: idleConnectionTimeout,
		ConnectTimeout:        connectTimeout,
	}
	return rtp, ctp, nil
}

func httpHealthCheckPolicy(hc *contour_v1.HTTPHealthCheckPolicy) (*HTTPHealthCheckPolicy, error) {
	if hc == nil {
		return nil, nil
	}

	var expectedStatuses []HTTPStatusRange

	for _, statusRange := range hc.ExpectedStatuses {
		// Note, the status range follow half-open semantics to match
		// Envoy, so start is inclusive, and end is exclusive, hence
		// why the difference in allowed values for each.

		if statusRange.Start < 100 || statusRange.Start > 599 {
			return nil, fmt.Errorf("invalid expected status range: start must be in the range [100, 599]")
		}
		if statusRange.End < 101 || statusRange.End > 600 {
			return nil, fmt.Errorf("invalid expected status range: end must be in the range [101, 600]")
		}
		if statusRange.Start >= statusRange.End {
			return nil, fmt.Errorf("invalid expected status range: start must be less than end")
		}

		expectedStatuses = append(expectedStatuses, HTTPStatusRange{
			Start: statusRange.Start,
			End:   statusRange.End,
		})
	}

	if hc.PanicThreshold > 100 {
		return nil, errors.New("invalid panic threshold: must be in the range [0, 100]")
	}

	return &HTTPHealthCheckPolicy{
		Path:               hc.Path,
		Host:               hc.Host,
		Interval:           time.Duration(hc.IntervalSeconds) * time.Second,
		Timeout:            time.Duration(hc.TimeoutSeconds) * time.Second,
		UnhealthyThreshold: uint32(hc.UnhealthyThresholdCount), //nolint:gosec // disable G115
		HealthyThreshold:   uint32(hc.HealthyThresholdCount),   //nolint:gosec // disable G115
		ExpectedStatuses:   expectedStatuses,
		PanicThreshold:     hc.PanicThreshold,
	}, nil
}

func tcpHealthCheckPolicy(hc *contour_v1.TCPHealthCheckPolicy) (*TCPHealthCheckPolicy, error) {
	if hc == nil {
		return nil, nil
	}

	if hc.PanicThreshold > 100 {
		return nil, errors.New("invalid panic threshold: must be in the range [0, 100]")
	}

	return &TCPHealthCheckPolicy{
		Interval:           time.Duration(hc.IntervalSeconds) * time.Second,
		Timeout:            time.Duration(hc.TimeoutSeconds) * time.Second,
		UnhealthyThreshold: hc.UnhealthyThresholdCount,
		HealthyThreshold:   hc.HealthyThresholdCount,
		PanicThreshold:     hc.PanicThreshold,
	}, nil
}

// loadBalancerPolicy returns the load balancer strategy or
// blank if no valid strategy is supplied.
func loadBalancerPolicy(lbp *contour_v1.LoadBalancerPolicy) string {
	if lbp == nil {
		return ""
	}
	switch lbp.Strategy {
	case LoadBalancerPolicyWeightedLeastRequest, LoadBalancerPolicyRandom, LoadBalancerPolicyCookie, LoadBalancerPolicyRequestHash:
		return lbp.Strategy
	default:
		return ""
	}
}

func prefixReplacementsAreValid(replacements []contour_v1.ReplacePrefix) (string, error) {
	prefixes := map[string]bool{}

	for _, r := range replacements {
		if prefixes[r.Prefix] {
			if len(r.Prefix) > 0 {
				// The replacements are not valid if there are duplicates.
				return "DuplicateReplacement", fmt.Errorf("duplicate replacement prefix '%s'", r.Prefix)
			}
			// Can't replace the empty prefix multiple times.
			return "AmbiguousReplacement", fmt.Errorf("ambiguous prefix replacement")
		}

		prefixes[r.Prefix] = true
	}

	return "", nil
}

func rateLimitPolicy(in *contour_v1.RateLimitPolicy) (*RateLimitPolicy, error) {
	if in == nil || (in.Local == nil && (in.Global == nil || len(in.Global.Descriptors) == 0)) {
		return nil, nil
	}

	rp := &RateLimitPolicy{}

	local, err := localRateLimitPolicy(in.Local)
	if err != nil {
		return nil, err
	}
	rp.Local = local

	global, err := globalRateLimitPolicy(in.Global)
	if err != nil {
		return nil, err
	}
	rp.Global = global

	return rp, nil
}

func localRateLimitPolicy(in *contour_v1.LocalRateLimitPolicy) (*LocalRateLimitPolicy, error) {
	if in == nil {
		return nil, nil
	}

	if in.Requests <= 0 {
		return nil, fmt.Errorf("invalid requests value %d in local rate limit policy", in.Requests)
	}

	var fillInterval time.Duration
	switch in.Unit {
	case "second":
		fillInterval = time.Second
	case "minute":
		fillInterval = time.Minute
	case "hour":
		fillInterval = time.Hour
	default:
		return nil, fmt.Errorf("invalid unit %q in local rate limit policy", in.Unit)
	}

	res := &LocalRateLimitPolicy{
		MaxTokens:          in.Requests + in.Burst,
		TokensPerFill:      in.Requests,
		FillInterval:       fillInterval,
		ResponseStatusCode: in.ResponseStatusCode,
	}

	for _, header := range in.ResponseHeadersToAdd {
		// initialize map if we haven't yet
		if res.ResponseHeadersToAdd == nil {
			res.ResponseHeadersToAdd = map[string]string{}
		}

		key := http.CanonicalHeaderKey(header.Name)
		if _, ok := res.ResponseHeadersToAdd[key]; ok {
			return nil, fmt.Errorf("duplicate header addition: %q", key)
		}
		if err := validateHeaderValue(header.Value); err != nil {
			return nil, fmt.Errorf("invalid header value %q: %v", key, err)
		}
		if msgs := validation.IsHTTPHeaderName(key); len(msgs) != 0 {
			return nil, fmt.Errorf("invalid header name %q: %v", key, msgs)
		}
		value := escapeHeaderValue(header.Value, map[string]string{})
		if err := validateHeaderValueLength(value); err != nil {
			return nil, fmt.Errorf("invalid header value %q: %v", key, err)
		}
		res.ResponseHeadersToAdd[key] = value
	}

	return res, nil
}

func globalRateLimitPolicy(in *contour_v1.GlobalRateLimitPolicy) (*GlobalRateLimitPolicy, error) {
	if in == nil || in.Disabled {
		return nil, nil
	}

	res := &GlobalRateLimitPolicy{}

	for _, d := range in.Descriptors {
		var rld RateLimitDescriptor

		for _, entry := range d.Entries {
			// ensure exactly one field is populated on the entry
			var set int

			if entry.GenericKey != nil {
				set++

				rld.Entries = append(rld.Entries, RateLimitDescriptorEntry{
					GenericKey: &GenericKeyDescriptorEntry{
						Key:   entry.GenericKey.Key,
						Value: entry.GenericKey.Value,
					},
				})
			}

			if entry.RequestHeader != nil {
				set++

				rld.Entries = append(rld.Entries, RateLimitDescriptorEntry{
					HeaderMatch: &HeaderMatchDescriptorEntry{
						HeaderName: entry.RequestHeader.HeaderName,
						Key:        entry.RequestHeader.DescriptorKey,
					},
				})
			}

			if entry.RequestHeaderValueMatch != nil {
				set++

				headers := headerMatchConditions(entry.RequestHeaderValueMatch.Headers)
				if len(headers) == 0 {
					return nil, errors.New("rate limit descriptor entry request header value match must have at least one header match condition")
				}
				for _, h := range headers {
					if h.MatchType == HeaderMatchTypeRegex {
						if err := ValidateRegex(h.Value); err != nil {
							return nil, fmt.Errorf("rate limit descriptor entry header %q has invalid regular expression %q", h.Name, h.Value)
						}
					}
				}

				rld.Entries = append(rld.Entries, RateLimitDescriptorEntry{
					HeaderValueMatch: &HeaderValueMatchDescriptorEntry{
						Headers:     headers,
						ExpectMatch: entry.RequestHeaderValueMatch.ExpectMatch,
						Value:       entry.RequestHeaderValueMatch.Value,
					},
				})
			}

			if entry.RemoteAddress != nil {
				set++

				rld.Entries = append(rld.Entries, RateLimitDescriptorEntry{
					RemoteAddress: &RemoteAddressDescriptorEntry{},
				})
			}

			if set != 1 {
				return nil, errors.New("rate limit descriptor entry must have exactly one field set")
			}
		}

		res.Descriptors = append(res.Descriptors, &rld)
	}

	return res, nil
}

// Validates and returns list of hash policies along with lb actual strategy to
// be used. Will return default strategy and empty list of hash policies if
// validation fails.
func loadBalancerRequestHashPolicies(lbp *contour_v1.LoadBalancerPolicy, validCond *contour_v1.DetailedCondition) ([]RequestHashPolicy, string) {
	if lbp == nil {
		return nil, ""
	}
	strategy := loadBalancerPolicy(lbp)
	switch strategy {
	case LoadBalancerPolicyCookie:
		return []RequestHashPolicy{
			{CookieHashOptions: &CookieHashOptions{
				CookieName: "X-Contour-Session-Affinity",
				TTL:        time.Duration(0),
				Path:       "/",
			}},
		}, LoadBalancerPolicyCookie
	case LoadBalancerPolicyRequestHash:
		rhps := []RequestHashPolicy{}
		actualStrategy := strategy
		hashSourceIPSet := false
		// Set of unique header names.
		headerHashPolicies := sets.NewString()
		// Set of unique query parameter names.
		queryParameterHashPolicies := sets.NewString()
		for _, hashPolicy := range lbp.RequestHashPolicies {
			rhp := RequestHashPolicy{
				Terminal: hashPolicy.Terminal,
			}

			// Ensure hashing for exactly one request attribute is set.
			attrCounter := 0
			if hashPolicy.HashSourceIP {
				attrCounter++
			}
			if hashPolicy.HeaderHashOptions != nil {
				attrCounter++
			}
			if hashPolicy.QueryParameterHashOptions != nil {
				attrCounter++
			}
			if attrCounter != 1 {
				validCond.AddWarningf(contour_v1.ConditionTypeSpecError, "IgnoredField",
					"ignoring invalid request hash policy, must set exactly one of hashSourceIP or headerHashOptions or queryParameterHashOptions")
				continue
			}

			if hashPolicy.HashSourceIP {
				if hashSourceIPSet {
					validCond.AddWarningf(contour_v1.ConditionTypeSpecError, "IgnoredField",
						"ignoring invalid request hash policy, hashSourceIP specified multiple times")
					continue
				}
				rhp.HashSourceIP = true
				hashSourceIPSet = true
			}

			if hashPolicy.HeaderHashOptions != nil {
				headerName := http.CanonicalHeaderKey(hashPolicy.HeaderHashOptions.HeaderName)
				if msgs := validation.IsHTTPHeaderName(headerName); len(msgs) != 0 {
					validCond.AddWarningf(contour_v1.ConditionTypeSpecError, "IgnoredField",
						"ignoring invalid header hash policy options with invalid header name %q: %v", headerName, msgs)
					continue
				}
				if headerHashPolicies.Has(headerName) {
					validCond.AddWarningf("SpecError", "IgnoredField",
						"ignoring invalid header hash policy options with duplicated header name %s", headerName)
					continue
				}
				headerHashPolicies.Insert(headerName)
				rhp.HeaderHashOptions = &HeaderHashOptions{
					HeaderName: headerName,
				}
			}

			if hashPolicy.QueryParameterHashOptions != nil {
				// Pretty much everyone assumes that query parameter names are case-insensitive,
				// but there is no actual standard for that.
				queryParameter := strings.ToLower(hashPolicy.QueryParameterHashOptions.ParameterName)
				if queryParameter == "" {
					validCond.AddWarningf(contour_v1.ConditionTypeSpecError, "IgnoredField",
						"ignoring invalid query parameter hash policy options with an invalid empty query parameter name")
					continue
				}
				if queryParameterHashPolicies.Has(queryParameter) {
					validCond.AddWarningf("SpecError", "IgnoredField",
						"ignoring invalid query parameter hash policy options with duplicated query parameter name %s", queryParameter)
					continue
				}
				queryParameterHashPolicies.Insert(queryParameter)
				rhp.QueryParameterHashOptions = &QueryParameterHashOptions{
					ParameterName: queryParameter,
				}
			}

			rhps = append(rhps, rhp)
		}
		if len(rhps) == 0 {
			validCond.AddWarningf(contour_v1.ConditionTypeSpecError, "IgnoredField",
				"ignoring invalid request hash policy options, setting load balancer strategy to default %s", LoadBalancerPolicyRoundRobin)
			rhps = nil
			actualStrategy = LoadBalancerPolicyRoundRobin
		}
		return rhps, actualStrategy
	default:
		return nil, strategy
	}
}

func serviceCircuitBreakerPolicy(s *Service, cb *contour_v1alpha1.CircuitBreakers) *Service {
	if s == nil {
		return nil
	}

	if s.CircuitBreakers.MaxConnections == 0 && cb != nil {
		s.CircuitBreakers.MaxConnections = cb.MaxConnections
	}

	if s.CircuitBreakers.MaxPendingRequests == 0 && cb != nil {
		s.CircuitBreakers.MaxPendingRequests = cb.MaxPendingRequests
	}

	if s.CircuitBreakers.MaxRequests == 0 && cb != nil {
		s.CircuitBreakers.MaxRequests = cb.MaxRequests
	}

	if s.CircuitBreakers.MaxRetries == 0 && cb != nil {
		s.CircuitBreakers.MaxRetries = cb.MaxRetries
	}

	if s.CircuitBreakers.PerHostMaxConnections == 0 && cb != nil {
		s.CircuitBreakers.PerHostMaxConnections = cb.PerHostMaxConnections
	}

	return s
}
