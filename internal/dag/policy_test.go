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
	"io"
	"strings"
	"testing"
	"time"

	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	networking_v1 "k8s.io/api/networking/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	contour_v1 "github.com/projectcontour/contour/apis/projectcontour/v1"
	contour_v1alpha1 "github.com/projectcontour/contour/apis/projectcontour/v1alpha1"
	"github.com/projectcontour/contour/internal/timeout"
)

func TestRetryPolicyIngress(t *testing.T) {
	tests := map[string]struct {
		i    *networking_v1.Ingress
		want *RetryPolicy
	}{
		"no annotations": {
			i:    &networking_v1.Ingress{},
			want: nil,
		},
		"retry-on": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on": "5xx",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:    "5xx",
				NumRetries: 1,
			},
		},
		"explicitly disabled retries": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on":    "5xx",
						"projectcontour.io/num-retries": "-1",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:    "5xx",
				NumRetries: 0,
			},
		},
		"num-retries": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on":    "5xx",
						"projectcontour.io/num-retries": "7",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:    "5xx",
				NumRetries: 7,
			},
		},
		"no retry count, per try timeout": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on":        "5xx",
						"projectcontour.io/per-try-timeout": "10s",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:       "5xx",
				NumRetries:    1,
				PerTryTimeout: timeout.DurationSetting(10 * time.Second),
			},
		},
		"explicit 0s timeout": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on":        "5xx",
						"projectcontour.io/per-try-timeout": "0s",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:       "5xx",
				NumRetries:    1,
				PerTryTimeout: timeout.DefaultSetting(),
			},
		},
		"negative per try timeout": {
			i: &networking_v1.Ingress{
				ObjectMeta: meta_v1.ObjectMeta{
					Annotations: map[string]string{
						"projectcontour.io/retry-on":        "5xx",
						"projectcontour.io/per-try-timeout": "-10s",
					},
				},
			},
			want: &RetryPolicy{
				RetryOn:       "5xx",
				NumRetries:    1,
				PerTryTimeout: timeout.DefaultSetting(),
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := ingressRetryPolicy(tc.i, &logrus.Logger{Out: io.Discard})
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestRetryPolicy(t *testing.T) {
	tests := map[string]struct {
		rp      *contour_v1.RetryPolicy
		want    *RetryPolicy
		wantErr bool
	}{
		"nil retry policy": {
			rp:   nil,
			want: nil,
		},
		"empty policy": {
			rp: &contour_v1.RetryPolicy{},
			want: &RetryPolicy{
				RetryOn:    "5xx",
				NumRetries: 1,
			},
		},
		"explicitly zero retries": {
			rp: &contour_v1.RetryPolicy{
				NumRetries: 0, // zero value for NumRetries
			},
			want: &RetryPolicy{
				RetryOn:    "5xx",
				NumRetries: 1,
			},
		},
		"no retry count, per try timeout": {
			rp: &contour_v1.RetryPolicy{
				PerTryTimeout: "10s",
			},
			want: &RetryPolicy{
				RetryOn:       "5xx",
				NumRetries:    1,
				PerTryTimeout: timeout.DurationSetting(10 * time.Second),
			},
		},
		"explicit 0s timeout": {
			rp: &contour_v1.RetryPolicy{
				PerTryTimeout: "0s",
			},
			want: &RetryPolicy{
				RetryOn:       "5xx",
				NumRetries:    1,
				PerTryTimeout: timeout.DefaultSetting(),
			},
		},
		"per try timeout too large": {
			rp: &contour_v1.RetryPolicy{
				PerTryTimeout: "2562047h47m16s",
			},
			wantErr: true,
		},
		"retry on": {
			rp: &contour_v1.RetryPolicy{
				RetryOn: []contour_v1.RetryOn{"gateway-error", "connect-failure"},
			},
			want: &RetryPolicy{
				RetryOn:    "gateway-error,connect-failure",
				NumRetries: 1,
			},
		},
		"retriable status codes": {
			rp: &contour_v1.RetryPolicy{
				RetriableStatusCodes: []uint32{502, 503, 504},
			},
			want: &RetryPolicy{
				RetryOn:              "5xx",
				RetriableStatusCodes: []uint32{502, 503, 504},
				NumRetries:           1,
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := retryPolicy(tc.rp)
			assert.Equal(t, tc.wantErr, err != nil)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestTimeoutPolicy(t *testing.T) {
	tests := map[string]struct {
		tp                       *contour_v1.TimeoutPolicy
		clusterConnectTimeout    time.Duration
		wantRouteTimeoutPolicy   RouteTimeoutPolicy
		wantClusterTimeoutPolicy ClusterTimeoutPolicy
		wantErr                  bool
	}{
		"nil timeout policy": {
			tp:                     nil,
			wantRouteTimeoutPolicy: RouteTimeoutPolicy{},
		},
		"empty timeout policy": {
			tp:                     &contour_v1.TimeoutPolicy{},
			wantRouteTimeoutPolicy: RouteTimeoutPolicy{},
		},
		"valid response timeout": {
			tp: &contour_v1.TimeoutPolicy{
				Response: "1m30s",
			},
			wantRouteTimeoutPolicy: RouteTimeoutPolicy{
				ResponseTimeout: timeout.DurationSetting(90 * time.Second),
			},
		},
		"invalid response timeout": {
			tp: &contour_v1.TimeoutPolicy{
				Response: "90", // 90 what?
			},
			wantErr: true,
		},
		"negative response timeout": {
			tp: &contour_v1.TimeoutPolicy{
				Response: "-90s",
			},
			wantErr: true,
		},
		"infinite response timeout": {
			tp: &contour_v1.TimeoutPolicy{
				Response: "infinite",
			},
			wantRouteTimeoutPolicy: RouteTimeoutPolicy{
				ResponseTimeout: timeout.DisabledSetting(),
			},
		},
		"idle stream timeout": {
			tp: &contour_v1.TimeoutPolicy{
				Idle: "900s",
			},
			wantRouteTimeoutPolicy: RouteTimeoutPolicy{
				IdleStreamTimeout: timeout.DurationSetting(900 * time.Second),
			},
		},
		"idle connection timeout": {
			tp: &contour_v1.TimeoutPolicy{
				IdleConnection: "900s",
			},
			wantClusterTimeoutPolicy: ClusterTimeoutPolicy{
				IdleConnectionTimeout: timeout.DurationSetting(900 * time.Second),
				ConnectTimeout:        0,
			},
		},
		"infinite idle connection timeout": {
			tp: &contour_v1.TimeoutPolicy{
				IdleConnection: "infinite",
			},
			wantClusterTimeoutPolicy: ClusterTimeoutPolicy{
				IdleConnectionTimeout: timeout.DisabledSetting(),
				ConnectTimeout:        0,
			},
		},
		"invalid idle connection timeout": {
			tp: &contour_v1.TimeoutPolicy{
				IdleConnection: "invalid value",
			},
			wantErr: true,
		},
		"no timeout policy for route but global connection timeout configured for clusters": {
			clusterConnectTimeout: 5 * time.Second,
			wantClusterTimeoutPolicy: ClusterTimeoutPolicy{
				ConnectTimeout: 5 * time.Second,
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			gotRouteTimeoutPolicy, gotClusterTimeoutPolicy, gotErr := timeoutPolicy(tc.tp, tc.clusterConnectTimeout)
			if tc.wantErr {
				require.Error(t, gotErr)
			} else {
				assert.Equal(t, tc.wantRouteTimeoutPolicy, gotRouteTimeoutPolicy)
				assert.Equal(t, tc.wantClusterTimeoutPolicy, gotClusterTimeoutPolicy)
				require.NoError(t, gotErr)
			}
		})
	}
}

func TestLoadBalancerPolicy(t *testing.T) {
	tests := map[string]struct {
		lbp  *contour_v1.LoadBalancerPolicy
		want string
	}{
		"nil": {
			lbp:  nil,
			want: "",
		},
		"empty": {
			lbp:  &contour_v1.LoadBalancerPolicy{},
			want: "",
		},
		"WeightedLeastRequest": {
			lbp: &contour_v1.LoadBalancerPolicy{
				Strategy: "WeightedLeastRequest",
			},
			want: "WeightedLeastRequest",
		},
		"Random": {
			lbp: &contour_v1.LoadBalancerPolicy{
				Strategy: "Random",
			},
			want: "Random",
		},
		"Cookie": {
			lbp: &contour_v1.LoadBalancerPolicy{
				Strategy: "Cookie",
			},
			want: "Cookie",
		},
		"RequestHash": {
			lbp: &contour_v1.LoadBalancerPolicy{
				Strategy: "RequestHash",
			},
			want: "RequestHash",
		},
		"unknown": {
			lbp: &contour_v1.LoadBalancerPolicy{
				Strategy: "please",
			},
			want: "",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := loadBalancerPolicy(tc.lbp)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestHeadersPolicy(t *testing.T) {
	tests := map[string]struct {
		hp      *contour_v1.HeadersPolicy
		dhp     HeadersPolicy
		want    HeadersPolicy
		wantErr bool
	}{
		"no percentage unchanged": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-App-Weight",
					Value: "100",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-App-Weight": "100",
				},
			},
		},
		"simple percentage escape": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-App-Weight",
					Value: "100%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-App-Weight": "100%%",
				},
			},
		},
		"known good Envoy dynamic header unescaped": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Envoy-Hostname",
					Value: "%HOSTNAME%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Envoy-Hostname": "%HOSTNAME%",
				},
			},
		},
		"unknown Envoy dynamic header is escaped": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Envoy-Unknown",
					Value: "%UNKNOWN%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Envoy-Unknown": "%%UNKNOWN%%",
				},
			},
		},
		"valid Envoy REQ header unescaped": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Host",
					Value: "%REQ(Host)%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Host": "%REQ(Host)%",
				},
			},
		},
		"valid Envoy REQ header unescaped truncated": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Host",
					Value: "%REQ(Host):9%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Host": "%REQ(Host):9%",
				},
			},
		},
		"valid Envoy REQ http/2 pseudo-header unescaped": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Path",
					Value: "%REQ(:PATH)%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Path": "%REQ(:PATH)%",
				},
			},
		},
		"valid Envoy REQ header if not present": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Foo-Fallback",
					Value: "%REQ(X-Foo?X-Bar)%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Foo-Fallback": "%REQ(X-Foo?X-Bar)%",
				},
			},
		},
		"valid Envoy REQ header if not present truncated": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Foo-Fallback",
					Value: "%REQ(X-Foo?X-Bar):10%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Foo-Fallback": "%REQ(X-Foo?X-Bar):10%",
				},
			},
		},
		"Envoy REQ header if not present invalid truncation": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Foo-Fallback",
					Value: "%REQ(X-Foo?X-Bar):baz%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Foo-Fallback": "%%REQ(X-Foo?X-Bar):baz%%",
				},
			},
		},
		"valid Envoy REQ header if not present http/2 pseudo-header": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Path-Fallback",
					Value: "%REQ(X-ENVOY-ORIGINAL-PATH?:PATH)%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Path-Fallback": "%REQ(X-ENVOY-ORIGINAL-PATH?:PATH)%",
				},
			},
		},
		"invalid Envoy REQ header is escaped": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Request-Host",
					Value: "%REQ(inv@lid-header)%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Request-Host": "%%REQ(inv@lid-header)%%",
				},
			},
		},
		"header value with dynamic and non-dynamic content and multiple dynamic fields": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Host-Protocol",
					Value: "%HOSTNAME% - %PROTOCOL%",
				}},
			},
			dhp: HeadersPolicy{},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Host-Protocol": "%HOSTNAME% - %PROTOCOL%",
				},
			},
		},
		"dynamic service headers": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "l5d-dst-override",
					Value: "%CONTOUR_SERVICE_NAME%.%CONTOUR_NAMESPACE%.svc.cluster.local:%CONTOUR_SERVICE_PORT%",
				}},
			},
			want: HeadersPolicy{
				Set: map[string]string{
					"L5d-Dst-Override": "myservice.myns.svc.cluster.local:80",
				},
			},
		},
		"default header value with different object header value combined": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-Host-Protocol",
					Value: "%HOSTNAME% - %PROTOCOL%",
				}},
			},
			dhp: HeadersPolicy{
				Set: map[string]string{
					"X-Envoy-Hostname": "%HOSTNAME%",
				},
			},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-Envoy-Hostname": "%HOSTNAME%",
					"X-Host-Protocol":  "%HOSTNAME% - %PROTOCOL%",
				},
			},
		},
		"default header value with same object header value not replaced": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "X-App-Weight",
					Value: "100",
				}},
			},
			dhp: HeadersPolicy{
				Set: map[string]string{
					"X-App-Weight": "10",
				},
			},
			want: HeadersPolicy{
				Set: map[string]string{
					"X-App-Weight": "100",
				},
			},
		},
		"same header removed in default and object": {
			hp: &contour_v1.HeadersPolicy{
				Remove: []string{"X-Sensitive-Header"},
			},
			dhp: HeadersPolicy{
				Remove: []string{"X-Sensitive-Header"},
			},
			want: HeadersPolicy{
				Set:    map[string]string{},
				Remove: []string{"X-Sensitive-Header"},
			},
		},
		"default headers with nil object headers": {
			hp: nil,
			dhp: HeadersPolicy{
				Remove: []string{"X-Sensitive-Header"},
			},
			want: HeadersPolicy{
				Set:    map[string]string{},
				Remove: []string{"X-Sensitive-Header"},
			},
		},
		"Host header rewrite by user header policy": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "Host",
					Value: "foo",
				}},
			},
			dhp: HeadersPolicy{
				Set: map[string]string{
					"Host": "bar",
				},
			},
			want: HeadersPolicy{
				HostRewrite: "foo",
				Set:         map[string]string{},
			},
		},
		"Host header rewrite by default header policy": {
			hp: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{
					Name:  "K-Foo",
					Value: "foo",
				}},
			},
			dhp: HeadersPolicy{
				Set: map[string]string{
					"Host": "bar",
				},
			},
			want: HeadersPolicy{
				HostRewrite: "bar",
				Set: map[string]string{
					"K-Foo": "foo",
				},
			},
		},
	}

	dynamicHeaders := map[string]string{
		"CONTOUR_NAMESPACE":    "myns",
		"CONTOUR_SERVICE_NAME": "myservice",
		"CONTOUR_SERVICE_PORT": "80",
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			tc := tc
			got, gotErr := headersPolicyService(&tc.dhp, tc.hp, true, dynamicHeaders)
			if tc.wantErr {
				require.Error(t, gotErr)
			} else {
				assert.Equal(t, tc.want, *got)
				require.NoError(t, gotErr)
			}
		})
	}
}

func TestRateLimitPolicy(t *testing.T) {
	tests := map[string]struct {
		in      *contour_v1.RateLimitPolicy
		want    *RateLimitPolicy
		wantErr string
	}{
		"nil input": {
			in:   nil,
			want: nil,
		},
		"nil local rate limit policy": {
			in:   &contour_v1.RateLimitPolicy{},
			want: nil,
		},
		"local - no burst": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 3,
					Unit:     "second",
				},
			},
			want: &RateLimitPolicy{
				Local: &LocalRateLimitPolicy{
					MaxTokens:     3,
					TokensPerFill: 3,
					FillInterval:  time.Second,
				},
			},
		},
		"local - burst": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 3,
					Unit:     "second",
					Burst:    4,
				},
			},
			want: &RateLimitPolicy{
				Local: &LocalRateLimitPolicy{
					MaxTokens:     7,
					TokensPerFill: 3,
					FillInterval:  time.Second,
				},
			},
		},
		"local - custom response status code": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests:           10,
					Unit:               "minute",
					ResponseStatusCode: 431,
				},
			},
			want: &RateLimitPolicy{
				Local: &LocalRateLimitPolicy{
					MaxTokens:          10,
					TokensPerFill:      10,
					FillInterval:       time.Minute,
					ResponseStatusCode: 431,
				},
			},
		},
		"local - custom response headers to add": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "hour",
					ResponseHeadersToAdd: []contour_v1.HeaderValue{
						{
							Name:  "header-1",
							Value: "header-value-1",
						},
						{
							Name:  "header-2",
							Value: "header-value-2",
						},
					},
				},
			},
			want: &RateLimitPolicy{
				Local: &LocalRateLimitPolicy{
					MaxTokens:     10,
					TokensPerFill: 10,
					FillInterval:  time.Hour,
					ResponseHeadersToAdd: map[string]string{
						"Header-1": "header-value-1",
						"Header-2": "header-value-2",
					},
				},
			},
		},
		"local - duplicate response header": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "hour",
					ResponseHeadersToAdd: []contour_v1.HeaderValue{
						{
							Name:  "duplicate-header",
							Value: "header-value-1",
						},
						{
							Name:  "duplicate-header",
							Value: "header-value-2",
						},
					},
				},
			},
			wantErr: "duplicate header addition: \"Duplicate-Header\"",
		},
		"local - invalid response header name": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "hour",
					ResponseHeadersToAdd: []contour_v1.HeaderValue{
						{
							Name:  "invalid-header!",
							Value: "header-value-1",
						},
					},
				},
			},
			wantErr: `invalid header name "Invalid-Header!": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`,
		},
		"local - invalid response header value": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "hour",
					ResponseHeadersToAdd: []contour_v1.HeaderValue{
						{
							Name:  "header-1",
							Value: "header-value-1\n",
						},
					},
				},
			},
			wantErr: `invalid header value "Header-1": value must not contain NUL, CR or LF characters`,
		},
		"local - response header value too long": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "hour",
					ResponseHeadersToAdd: []contour_v1.HeaderValue{
						{
							Name:  "header-1",
							Value: strings.Repeat("a", 16385),
						},
					},
				},
			},
			wantErr: `invalid header value "Header-1": value must not be longer than 16384 bytes`,
		},
		"global - header value match without match criteria": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{{
						Entries: []contour_v1.RateLimitDescriptorEntry{{
							RequestHeaderValueMatch: &contour_v1.RequestHeaderValueMatchDescriptor{
								Headers: []contour_v1.HeaderMatchCondition{{
									Name: "X-Header",
								}},
								Value: "header-is-present",
							},
						}},
					}},
				},
			},
			wantErr: "rate limit descriptor entry request header value match must have at least one header match condition",
		},
		"global - header value match with invalid regex": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{{
						Entries: []contour_v1.RateLimitDescriptorEntry{{
							RequestHeaderValueMatch: &contour_v1.RequestHeaderValueMatchDescriptor{
								Headers: []contour_v1.HeaderMatchCondition{{
									Name:  "X-Header",
									Regex: "(",
								}},
								Value: "header-matches",
							},
						}},
					}},
				},
			},
			wantErr: `rate limit descriptor entry header "X-Header" has invalid regular expression "("`,
		},
		"local - invalid unit": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 10,
					Unit:     "invalid-unit",
				},
			},
			wantErr: "invalid unit \"invalid-unit\" in local rate limit policy",
		},
		"local - invalid requests": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 0,
					Unit:     "second",
				},
			},
			wantErr: "invalid requests value 0 in local rate limit policy",
		},
		"global - multiple descriptors": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{
									GenericKey: &contour_v1.GenericKeyDescriptor{
										Key:   "generic-key-key",
										Value: "generic-key-value",
									},
								},
								{
									RemoteAddress: &contour_v1.RemoteAddressDescriptor{},
								},
								{
									RequestHeader: &contour_v1.RequestHeaderDescriptor{
										HeaderName:    "X-Header",
										DescriptorKey: "request-header-key",
									},
								},
							},
						},
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{
									RemoteAddress: &contour_v1.RemoteAddressDescriptor{},
								},
								{
									GenericKey: &contour_v1.GenericKeyDescriptor{
										Key:   "generic-key-key-2",
										Value: "generic-key-value-2",
									},
								},
							},
						},
					},
				},
			},
			want: &RateLimitPolicy{
				Global: &GlobalRateLimitPolicy{
					Descriptors: []*RateLimitDescriptor{
						{
							Entries: []RateLimitDescriptorEntry{
								{
									GenericKey: &GenericKeyDescriptorEntry{
										Key:   "generic-key-key",
										Value: "generic-key-value",
									},
								},
								{
									RemoteAddress: &RemoteAddressDescriptorEntry{},
								},
								{
									HeaderMatch: &HeaderMatchDescriptorEntry{
										HeaderName: "X-Header",
										Key:        "request-header-key",
									},
								},
							},
						},
						{
							Entries: []RateLimitDescriptorEntry{
								{
									RemoteAddress: &RemoteAddressDescriptorEntry{},
								},
								{
									GenericKey: &GenericKeyDescriptorEntry{
										Key:   "generic-key-key-2",
										Value: "generic-key-value-2",
									},
								},
							},
						},
					},
				},
			},
		},
		"global - multiple descriptor entries set": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{
									GenericKey:    &contour_v1.GenericKeyDescriptor{},
									RemoteAddress: &contour_v1.RemoteAddressDescriptor{},
								},
							},
						},
					},
				},
			},
			wantErr: "rate limit descriptor entry must have exactly one field set",
		},
		"global - no descriptor entries set": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{},
							},
						},
					},
				},
			},
			wantErr: "rate limit descriptor entry must have exactly one field set",
		},
		"global - header value match": {
			in: &contour_v1.RateLimitPolicy{
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{
									RequestHeaderValueMatch: &contour_v1.RequestHeaderValueMatchDescriptor{
										Headers: []contour_v1.HeaderMatchCondition{
											{
												Name:       "X-Header",
												NotPresent: true,
											},
										},
										ExpectMatch: true,
										Value:       "header-is-not-present",
									},
								},
							},
						},
					},
				},
			},
			want: &RateLimitPolicy{
				Global: &GlobalRateLimitPolicy{
					Descriptors: []*RateLimitDescriptor{
						{
							Entries: []RateLimitDescriptorEntry{
								{
									HeaderValueMatch: &HeaderValueMatchDescriptorEntry{
										Headers: []HeaderMatchCondition{
											{
												Name:      "X-Header",
												MatchType: "present",
												Invert:    true,
											},
										},
										ExpectMatch: true,
										Value:       "header-is-not-present",
									},
								},
							},
						},
					},
				},
			},
		},
		"global and local": {
			in: &contour_v1.RateLimitPolicy{
				Local: &contour_v1.LocalRateLimitPolicy{
					Requests: 20,
					Unit:     "second",
				},
				Global: &contour_v1.GlobalRateLimitPolicy{
					Descriptors: []contour_v1.RateLimitDescriptor{
						{
							Entries: []contour_v1.RateLimitDescriptorEntry{
								{
									RemoteAddress: &contour_v1.RemoteAddressDescriptor{},
								},
							},
						},
					},
				},
			},
			want: &RateLimitPolicy{
				Local: &LocalRateLimitPolicy{
					MaxTokens:     20,
					TokensPerFill: 20,
					FillInterval:  time.Second,
				},
				Global: &GlobalRateLimitPolicy{
					Descriptors: []*RateLimitDescriptor{
						{
							Entries: []RateLimitDescriptorEntry{
								{
									RemoteAddress: &RemoteAddressDescriptorEntry{},
								},
							},
						},
					},
				},
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			rlp, err := rateLimitPolicy(tc.in)

			if tc.wantErr != "" {
				require.EqualError(t, err, tc.wantErr)
			} else {
				assert.Equal(t, tc.want, rlp)
			}
		})
	}
}

func TestValidateHeaderAlteration(t *testing.T) {
	tests := []struct {
		name    string
		in      *contour_v1.HeadersPolicy
		dyn     map[string]string
		dhp     *HeadersPolicy
		want    *HeadersPolicy
		wantErr error

		allowHostRewrite bool
	}{{
		name: "empty is fine",
	}, {
		name: "set two, remove one",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "bar",
			}, {
				Name:  "k-baz", // This gets canonicalized
				Value: "blah",
			}},
			Remove: []string{"K-Nada"},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: nil,
		want: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "bar",
				"K-Baz": "blah",
			},
			Remove: []string{"K-Nada"},
		},
	}, {
		name: "duplicate set",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "bar",
			}, {
				Name:  "k-foo", // This gets canonicalized
				Value: "blah",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`duplicate header addition: "K-Foo"`),
	}, {
		name: "duplicate remove",
		in: &contour_v1.HeadersPolicy{
			Remove: []string{"K-Foo", "k-foo"},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`duplicate header removal: "K-Foo"`),
	}, {
		name: "invalid set header",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "  K-Foo",
				Value: "bar",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`invalid set header "  K-Foo": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`),
	}, {
		name: "invalid set default header",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"  K-Foo": "bar",
			},
		},
		wantErr: errors.New(`invalid set header "  K-Foo": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`),
	}, {
		name: "invalid set header value",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "bar\n",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`invalid set header "K-Foo": value must not contain NUL, CR or LF characters`),
	}, {
		name: "invalid set default header value",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "bar\r\n",
			},
		},
		wantErr: errors.New(`invalid set header "K-Foo": value must not contain NUL, CR or LF characters`),
	}, {
		name: "default header value too long",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{},
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": strings.Repeat("a", 16385),
			},
		},
		wantErr: errors.New(`invalid set header "K-Foo": value must not be longer than 16384 bytes`),
	}, {
		name: "invalid set default Host header value",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"Host": "bar\n",
			},
		},
		allowHostRewrite: true,
		wantErr:          errors.New(`invalid set header "Host": value must not contain NUL, CR or LF characters`),
	}, {
		name: "invalid set default header value overridden by user policy",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "user",
			}},
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "bar\n",
			},
		},
		want: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "user",
			},
		},
	}, {
		name: "invalid set default Host header value overridden by user policy",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "Host",
				Value: "user.com",
			}},
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"Host": "bar\n",
			},
		},
		want: &HeadersPolicy{
			Set:         map[string]string{},
			HostRewrite: "user.com",
		},
		allowHostRewrite: true,
	}, {
		name: "invalid remove header",
		in: &contour_v1.HeadersPolicy{
			Remove: []string{"  K-Foo"},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`invalid remove header "  K-Foo": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`),
	}, {
		name: "invalid remove default header",
		in: &contour_v1.HeadersPolicy{
			Remove: []string{"  K-Foo"},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Remove: []string{"  K-Foo"},
		},
		wantErr: errors.New(`invalid remove header "  K-Foo": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`),
	}, {
		name: "invalid set header: rewrite Host header not supported",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "Host",
				Value: "bar",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp:     nil,
		wantErr: errors.New(`rewriting "Host" header is not supported`),
	}, {
		name: "invalid set default header: rewrite Host header not supported",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "ook?",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"Host": "bar",
			},
		},
		wantErr: errors.New(`rewriting "Host" header is not supported`),
	}, {
		name: "percents are escaped",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "100%",
			}, {
				Name:  "Lot-Of-Percents",
				Value: "%%%%%",
			}, {
				Name:  "k-baz",                      // This gets canonicalized
				Value: "%DOWNSTREAM_LOCAL_ADDRESS%", // This is a known Envoy dynamic header
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: nil,
		want: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo":           "100%%",
				"K-Baz":           "%DOWNSTREAM_LOCAL_ADDRESS%",
				"Lot-Of-Percents": "%%%%%%%%%%",
			},
		},
	}, {
		name: "dynamic service headers",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "l5d-dst-override",
				Value: "%CONTOUR_SERVICE_NAME%.%CONTOUR_NAMESPACE%.svc.cluster.local:%CONTOUR_SERVICE_PORT%",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE":    "myns",
			"CONTOUR_SERVICE_NAME": "myservice",
			"CONTOUR_SERVICE_PORT": "80",
		},
		dhp: nil,
		want: &HeadersPolicy{
			Set: map[string]string{
				"L5d-Dst-Override": "myservice.myns.svc.cluster.local:80",
			},
		},
	}, {
		name: "dynamic service headers without service name and port",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "l5d-dst-override",
				Value: "%CONTOUR_SERVICE_NAME%.%CONTOUR_NAMESPACE%.svc.cluster.local:%CONTOUR_SERVICE_PORT%",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: nil,
		want: &HeadersPolicy{
			Set: map[string]string{
				"L5d-Dst-Override": "%%CONTOUR_SERVICE_NAME%%.myns.svc.cluster.local:%%CONTOUR_SERVICE_PORT%%",
			},
		},
	}, {
		name: "default headers are combined with given headers and escaped",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "100%",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"k-baz":           "%DOWNSTREAM_LOCAL_ADDRESS%", // This gets canonicalized
				"Lot-Of-Percents": "%%%%%",
			},
		},
		want: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo":           "100%%",
				"K-Baz":           "%DOWNSTREAM_LOCAL_ADDRESS%",
				"Lot-Of-Percents": "%%%%%%%%%%",
			},
		},
	}, {
		name: "default headers do not replace given headers",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "K-Foo",
				Value: "100%",
			}},
		},
		dyn: map[string]string{
			"CONTOUR_NAMESPACE": "myns",
		},
		dhp: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "50%",
			},
		},
		want: &HeadersPolicy{
			Set: map[string]string{
				"K-Foo": "100%%",
			},
		},
	}, {
		name: "Host header rewrite via dynamic header",
		in: &contour_v1.HeadersPolicy{
			Set: []contour_v1.HeaderValue{{
				Name:  "Host",
				Value: "%REQ(foo)%",
			}},
		},
		wantErr: fmt.Errorf("rewriting \"Host\" header is not supported"),
	}}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, gotErr := headersPolicyService(test.dhp, test.in, test.allowHostRewrite, test.dyn)
			assert.Equal(t, test.want, got)
			assert.Equal(t, test.wantErr, gotErr)
		})
	}
}

func TestServiceCircuitBreakerPolicy(t *testing.T) {
	tests := map[string]struct {
		in            *Service
		globalDefault *contour_v1alpha1.CircuitBreakers
		want          *Service
	}{
		"service is nil and globalDefault is nil": {
			in:            nil,
			globalDefault: nil,
			want:          nil,
		},
		"service is nil and globalDefault is not nil": {
			in:            nil,
			globalDefault: &contour_v1alpha1.CircuitBreakers{},
			want:          nil,
		},
		"service is not nil and globalDefault is nil": {
			in: &Service{
				CircuitBreakers: CircuitBreakers{
					MaxConnections:        42,
					MaxPendingRequests:    73,
					MaxRequests:           89,
					MaxRetries:            13,
					PerHostMaxConnections: 23,
				},
			},
			globalDefault: nil,
			want: &Service{
				CircuitBreakers: CircuitBreakers{
					MaxConnections:        42,
					MaxPendingRequests:    73,
					MaxRequests:           89,
					MaxRetries:            13,
					PerHostMaxConnections: 23,
				},
			},
		},
		"service is not set but global is": {
			in: &Service{},
			globalDefault: &contour_v1alpha1.CircuitBreakers{
				MaxConnections:        42,
				MaxPendingRequests:    73,
				MaxRequests:           89,
				MaxRetries:            13,
				PerHostMaxConnections: 23,
			},
			want: &Service{
				CircuitBreakers: CircuitBreakers{
					MaxConnections:        42,
					MaxPendingRequests:    73,
					MaxRequests:           89,
					MaxRetries:            13,
					PerHostMaxConnections: 23,
				},
			},
		},
		"service is not set but global is partial": {
			in: &Service{},
			globalDefault: &contour_v1alpha1.CircuitBreakers{
				MaxConnections:        42,
				MaxPendingRequests:    73,
				MaxRequests:           89,
				PerHostMaxConnections: 23,
			},
			want: &Service{
				CircuitBreakers: CircuitBreakers{
					MaxConnections:        42,
					MaxPendingRequests:    73,
					MaxRequests:           89,
					MaxRetries:            0,
					PerHostMaxConnections: 23,
				},
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := serviceCircuitBreakerPolicy(tc.in, tc.globalDefault)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestExtractHeaderValue(t *testing.T) {
	tests := map[string]string{
		"%REQ(X-Header-Name)%":  "X-Header-Name",
		"%req(X-Header-Name)%":  "",
		"%REQ( Content-Type )%": "",
		"REQ(Content-Type)":     "",
		"%REQ(Content-Type%":    "",
		"SomeOtherValue":        "",
	}

	for input, expected := range tests {
		t.Run(input, func(t *testing.T) {
			actual := extractHostRewriteHeaderValue(input)
			if actual != expected {
				t.Errorf("For input %q, expected %q, got %q", input, expected, actual)
			}
		})
	}
}

func TestHeadersPolicyRoute(t *testing.T) {
	tests := []struct {
		name         string
		policy       *contour_v1.HeadersPolicy
		allowRewrite bool
		dynHeaders   map[string]string
		expected     *HeadersPolicy
		expectedErr  error
	}{
		{
			name:     "nil policy",
			policy:   nil,
			expected: nil,
		},
		{
			name: "duplicate set headers",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: "Test"}, {Name: "X-Header", Value: "Test2"}},
			},
			expectedErr: fmt.Errorf("duplicate header addition: %q", "X-Header"),
		},
		{
			name: "host rewrite not allowed",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "Test"}},
			},
			allowRewrite: false,
			expectedErr:  fmt.Errorf("rewriting %q header is not supported", "Host"),
		},
		{
			name: "host rewrite allowed",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "Test"}},
			},
			allowRewrite: true,
			expected: &HeadersPolicy{
				HostRewrite: "Test",
				Remove:      nil,
			},
		},
		{
			name: "host rewrite allowed, by header",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "%REQ(Test)%"}},
			},
			allowRewrite: true,
			expected: &HeadersPolicy{
				HostRewrite:       "",
				HostRewriteHeader: "Test",
				Remove:            nil,
			},
		},
		{
			name: "host rewrite with terminal root dot allowed",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "example.com."}},
			},
			allowRewrite: true,
			expected:     &HeadersPolicy{HostRewrite: "example.com."},
		},
		{
			name: "host rewrite with terminal root dot and port allowed",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "example.com.:8080"}},
			},
			allowRewrite: true,
			expected:     &HeadersPolicy{HostRewrite: "example.com.:8080"},
		},
		{
			name: "host rewrite repeated terminal dots rejected",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "example.com.."}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "example.com..": [a lowercase RFC 1123 subdomain must consist of lower case alphanumeric characters, '-' or '.', and must start and end with an alphanumeric character (e.g. 'example.com', regex used for validation is '[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*')]`),
		},
		{
			name: "host rewrite invalid port",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "example.com:abc"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "example.com:abc": invalid port "abc"`),
		},
		{
			name: "host rewrite malformed IPv6 brackets",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "[::1"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "[::1": invalid IPv6 literal`),
		},
		{
			name: "host rewrite valid IPv6 literal with port",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "[::1]:8080"}},
			},
			allowRewrite: true,
			expected:     &HeadersPolicy{HostRewrite: "[::1]:8080"},
		},
		{
			name: "host rewrite unbracketed IPv6 literal rejected",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "::1"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "::1": invalid IPv6 literal`),
		},
		{
			name: "host rewrite bracketed hostname with port invalid",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "[example.com]:8080"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "[example.com]:8080": invalid IPv6 literal`),
		},
		{
			name: "host rewrite bracketed IPv4 with port invalid",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "[1.2.3.4]:8080"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "[1.2.3.4]:8080": invalid IPv6 literal`),
		},
		{
			name: "host rewrite invalid literal",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "%REQ (Test"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid host rewrite "%%REQ (Test": [a lowercase RFC 1123 subdomain must consist of lower case alphanumeric characters, '-' or '.', and must start and end with an alphanumeric character (e.g. 'example.com', regex used for validation is '[a-z0-9]([-a-z0-9]*[a-z0-9])?(\.[a-z0-9]([-a-z0-9]*[a-z0-9])?)*')]`),
		},
		{
			name: "host rewrite with port allowed",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "example.com:8080"}},
			},
			allowRewrite: true,
			expected: &HeadersPolicy{
				HostRewrite: "example.com:8080",
			},
		},
		{
			name: "invalid header name",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: " Invalid-Header ", Value: "Test"}},
			},
			expectedErr: fmt.Errorf(`invalid set header " Invalid-Header ": [a valid HTTP header must consist of alphanumeric characters or '-' (e.g. 'X-Header-Name', regex used for validation is '[-A-Za-z0-9]+')]`),
		},
		{
			name: "header value with newline",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: "Test\n"}},
			},
			expectedErr: fmt.Errorf(`invalid set header "X-Header": value must not contain NUL, CR or LF characters`),
		},
		{
			name: "header value with carriage return",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: "Te\rst"}},
			},
			expectedErr: fmt.Errorf(`invalid set header "X-Header": value must not contain NUL, CR or LF characters`),
		},
		{
			name: "header value with NUL",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: "Te\x00st"}},
			},
			expectedErr: fmt.Errorf(`invalid set header "X-Header": value must not contain NUL, CR or LF characters`),
		},
		{
			name: "host rewrite value with newline",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "Host", Value: "Test\n"}},
			},
			allowRewrite: true,
			expectedErr:  fmt.Errorf(`invalid set header "Host": value must not contain NUL, CR or LF characters`),
		},
		{
			name: "header value too long",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: strings.Repeat("a", 16385)}},
			},
			expectedErr: fmt.Errorf(`invalid set header "X-Header": value must not be longer than 16384 bytes`),
		},
		{
			name: "header value too long after escaping",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-Header", Value: strings.Repeat("%", 8193)}},
			},
			expectedErr: fmt.Errorf(`invalid set header "X-Header": value must not be longer than 16384 bytes`),
		},
		{
			name: "duplicate remove headers",
			policy: &contour_v1.HeadersPolicy{
				Remove: []string{"X-Header", "X-Header"},
			},
			expectedErr: fmt.Errorf("duplicate header removal: %q", "X-Header"),
		},
		{
			name: "valid set and remove headers",
			policy: &contour_v1.HeadersPolicy{
				Set:    []contour_v1.HeaderValue{{Name: "X-Header", Value: "Test"}},
				Remove: []string{"Y-Header"},
			},
			expected: &HeadersPolicy{
				Set:         map[string]string{"X-Header": "Test"},
				HostRewrite: "",
				Remove:      []string{"Y-Header"},
			},
		},
		{
			name: "ja3 fingerprint header passthrough",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-JA3-Fingerprint", Value: "%TLS_JA3_FINGERPRINT%"}},
			},
			expected: &HeadersPolicy{
				Set:    map[string]string{"X-Ja3-Fingerprint": "%TLS_JA3_FINGERPRINT%"},
				Remove: nil,
			},
		},
		{
			name: "ja4 fingerprint header passthrough",
			policy: &contour_v1.HeadersPolicy{
				Set: []contour_v1.HeaderValue{{Name: "X-JA4-Fingerprint", Value: "%TLS_JA4_FINGERPRINT%"}},
			},
			expected: &HeadersPolicy{
				Set:    map[string]string{"X-Ja4-Fingerprint": "%TLS_JA4_FINGERPRINT%"},
				Remove: nil,
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result, err := headersPolicyRoute(tc.policy, tc.allowRewrite, tc.dynHeaders)
			assert.Equal(t, tc.expected, result)
			assert.Equal(t, tc.expectedErr, err)
		})
	}
}

func TestValidateHostRewriteBounds(t *testing.T) {
	assert.NoError(t, validateHostRewrite("K.example.com"))
	assert.NoError(t, validateHostRewrite(strings.Repeat("a", 63)+".com"))
	assert.Error(t, validateHostRewrite(strings.Repeat("a", 64)+".com"))
	assert.Error(t, validateHostRewrite("K.example.com"))
}
