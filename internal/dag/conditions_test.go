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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	contour_v1 "github.com/projectcontour/contour/apis/projectcontour/v1"
)

func TestPathMatchCondition(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		want            MatchCondition
	}{
		"empty condition list": {
			matchconditions: nil,
			want:            &PrefixMatchCondition{Prefix: "/"},
		},
		"single slash prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"single slash exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/",
			}},
			want: &ExactMatchCondition{Path: "/"},
		},
		"empty exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "",
			}},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"prefix match": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a",
			}},
			want: &PrefixMatchCondition{Prefix: "/a"},
		},
		"exact match": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/a",
			}},
			want: &ExactMatchCondition{Path: "/a"},
		},
		"two slashes": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}, {
				Prefix: "/",
			}},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"prefix-exact mixed two slashes": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}, {
				Exact: "/",
			}},
			want: &ExactMatchCondition{Path: "/"},
		},
		"mixed matchconditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a/",
			}, {
				Prefix: "/b",
			}},
			want: &PrefixMatchCondition{Prefix: "/a/b"},
		},
		"prefix-exact mixed matchconditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a/",
			}, {
				Exact: "/b",
			}},
			want: &ExactMatchCondition{Path: "/a/b"},
		},
		"trailing slash prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a/",
			}},
			want: &PrefixMatchCondition{Prefix: "/a/"},
		},
		"trailing slash exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/a/",
			}},
			want: &ExactMatchCondition{Path: "/a/"},
		},
		"trailing slash on second prefix condition": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "/a",
				},
				{
					Prefix: "/b/",
				},
			},
			want: &PrefixMatchCondition{Prefix: "/a/b/"},
		},
		"nothing but slashes prefix": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "///",
				},
				{
					Prefix: "/",
				},
			},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"nothing but slashes one exact": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Exact: "///",
				},
			},
			want: &ExactMatchCondition{Path: "/"},
		},
		"nothing but slashes mixed": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "///",
				},
				{
					Exact: "/",
				},
			},
			want: &ExactMatchCondition{Path: "/"},
		},
		"regex": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/.*",
			}},
			want: &RegexMatchCondition{Regex: "/.*"},
		},
		"empty regexp": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "",
			}},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"regex /": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/",
			}},
			want: &RegexMatchCondition{Regex: "/"},
		},
		"regex-prefix match conditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}, {
				Regex: "/.*",
			}},
			want: &RegexMatchCondition{Regex: "/.*"},
		},
		"regex-prefix with trailing slash match conditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/api/",
			}, {
				Regex: "/v[0-9]+",
			}},
			want: &RegexMatchCondition{Regex: "/api(?:/v[0-9]+)"},
		},
		"exploit scenario - prefix escape via regex alternation": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/x|/admin/.*",
			}},
			want: &RegexMatchCondition{Regex: "/team-a(?:/x|/admin/.*)"},
		},
		"exploit scenario - prefix metacharacter escape": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/v1.0",
			}, {
				Regex: "/.*",
			}},
			want: &RegexMatchCondition{Regex: `/v1\.0(?:/.*)`},
		},
		"child regex with escaped backslash before Q": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: `/\\Qfoo`,
			}},
			want: &RegexMatchCondition{Regex: `/team-a(?:/\\Qfoo)`},
		},
		"regex alternation where every alternative stays in include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/x|/y",
			}},
			want: &RegexMatchCondition{Regex: "/team-a(?:/x|/y)"},
		},
		"regex with capture group alternation in include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/(dev|staging)/.*",
			}},
			want: &RegexMatchCondition{Regex: "/team-a(?:/(dev|staging)/.*)"},
		},
		"regex with repeated leading slash stays in include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/+b/.*",
			}},
			want: &RegexMatchCondition{Regex: "/team-a(?:/+b/.*)"},
		},
		"regex under nested include prefixes": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a/",
			}, {
				Prefix: "/sub/",
			}, {
				Regex: "/v[0-9]+/.*",
			}},
			want: &RegexMatchCondition{Regex: "/team-a/sub(?:/v[0-9]+/.*)"},
		},
		"regex under include prefix with repeated slashes": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a//b",
			}, {
				Regex: "/x",
			}},
			want: &RegexMatchCondition{Regex: "/a/b(?:/x)"},
		},
		"regex under include prefix / is not restricted": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}, {
				Regex: "/x|.*",
			}},
			want: &RegexMatchCondition{Regex: "/x|.*"},
		},
		"header condition": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: new(contour_v1.HeaderMatchCondition),
			}},
			want: &PrefixMatchCondition{Prefix: "/"},
		},
		"header condition with exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: new(contour_v1.HeaderMatchCondition),
				Exact:  "/a",
			}},
			want: &ExactMatchCondition{Path: "/a"},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := mergePathMatchConditions(tc.matchconditions)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPathMatchConditionError(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		wantErr         string
	}{
		"regex invalid after merging with include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: `/\Qfoo`,
			}},
			wantErr: "regex invalid after merging with include prefix",
		},
		"regex alternative without leading slash leaves include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a",
			}, {
				Regex: "/x|dmin.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex optional leading slash leaves include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/a",
			}, {
				Regex: "/?dmin.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex alternative without leading slash leaves include prefix with trailing slash": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a/",
			}, {
				Regex: "/x|b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex optional leading slash leaves include prefix with trailing slash": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a/",
			}, {
				Regex: "/?b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex repeatable leading slash leaves include prefix with trailing slash": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a/",
			}, {
				Regex: "/*b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex alternative without leading slash leaves include prefix without trailing slash": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/x|b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex zero repetitions of leading slash leaves include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/{0}b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex optional repetition of leading slash leaves include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/{0,1}b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex empty alternative leaves include prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Regex: "/|b",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex matching the bare include prefix is rejected": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a/",
			}, {
				Regex: "/?$",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
		"regex leaves include prefix through nested include with prefix /": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/team-a",
			}, {
				Prefix: "/",
			}, {
				Regex: "/?b/.*",
			}},
			wantErr: "regex can match paths outside the include prefix",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := mergePathMatchConditions(tc.matchconditions)
			require.EqualError(t, err, tc.wantErr)
			assert.Nil(t, got)
		})
	}
}

func TestHeaderMatchConditions(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		want            []HeaderMatchCondition
	}{
		"empty condition list": {
			matchconditions: nil,
			want:            nil,
		},
		"prefix": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/",
			}},
			want: nil,
		},
		"header condition empty": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: new(contour_v1.HeaderMatchCondition),
			}},
			want: nil,
		},
		"header present": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:    "x-request-id",
					Present: true,
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "present",
			}},
		},
		"header not present": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:       "x-request-id",
					NotPresent: true,
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "present",
				Invert:    true,
			}},
		},
		"header name but missing condition": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name: "x-request-id",
				},
			}},
			// this should be filtered out beforehand, but in case it leaks
			// through the behavior is to ignore the header contains entry.
			want: nil,
		},
		"header contains": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-request-id",
					Contains: "abcdef",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "contains",
				Value:     "abcdef",
			}},
		},
		"header not contains": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:        "x-request-id",
					NotContains: "abcdef",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "contains",
				Value:     "abcdef",
				Invert:    true,
			}},
		},
		"header exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:  "x-request-id",
					Exact: "abcdef",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "exact",
				Value:     "abcdef",
			}},
		},
		"header not exact": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-request-id",
					NotExact: "abcdef",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "exact",
				Value:     "abcdef",
				Invert:    true,
			}},
		},
		"two header contains": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-request-id",
					Contains: "abcdef",
				},
			}, {
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-request-id",
					Contains: "cedfg",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "contains",
				Value:     "abcdef",
			}, {
				Name:      "x-request-id",
				MatchType: "contains",
				Value:     "cedfg",
			}},
		},
		"two header contains different case": {
			matchconditions: []contour_v1.MatchCondition{{
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-request-id",
					Contains: "abcdef",
				},
			}, {
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "X-Request-Id",
					Contains: "abcdef",
				},
			}},
			want: []HeaderMatchCondition{{
				Name:      "x-request-id",
				MatchType: "contains",
				Value:     "abcdef",
			}, {
				Name:      "X-Request-Id",
				MatchType: "contains",
				Value:     "abcdef",
			}},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			got := mergeHeaderMatchConditions(tc.matchconditions)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestPrefixMatchConditionsValid(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		want            bool
	}{
		"empty condition list": {
			matchconditions: nil,
			want:            true,
		},
		"valid path condition only": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/api",
			}},
			want: true,
		},
		"valid path condition with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}},
			want: true,
		},
		"two prefix matchconditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/api",
			}, {
				Prefix: "/v1",
			}},
			want: false,
		},
		"two prefix matchconditions with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "/api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}, {
				Prefix: "/v1",
			}},
			want: false,
		},
		"invalid prefix condition": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "api",
			}},
			want: false,
		},
		"invalid prefix condition with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Prefix: "api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}},
			want: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := pathMatchConditionsValid(tc.matchconditions)
			assert.Equal(t, tc.want, err == nil)
		})
	}
}

func TestExactMatchConditionsValid(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		want            bool
	}{
		"valid exact condition only": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/api",
			}},
			want: true,
		},
		"valid exact condition with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}},
			want: true,
		},
		"two exact matchconditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/api",
			}, {
				Exact: "/v1",
			}},
			want: false,
		},
		"exact-prefix two matchconditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/api",
			}, {
				Prefix: "/v1",
			}},
			want: false,
		},
		"two exact matchconditions with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "/api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}, {
				Exact: "/v1",
			}},
			want: false,
		},
		"invalid exact condition": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "api",
			}},
			want: false,
		},
		"invalid exact condition with headers": {
			matchconditions: []contour_v1.MatchCondition{{
				Exact: "api",
				Header: &contour_v1.HeaderMatchCondition{
					Name:     "x-header",
					Contains: "abc",
				},
			}},
			want: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := pathMatchConditionsValid(tc.matchconditions)
			assert.Equal(t, tc.want, err == nil)
		})
	}
}

func TestValidateHeaderMatchConditions(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		wantErr         bool
	}{
		"empty condition list": {
			matchconditions: nil,
			wantErr:         false,
		},
		"prefix only": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "/blog",
				},
			},
			wantErr: false,
		},
		"valid matchconditions": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				},
			},
			wantErr: false,
		},
		"prefix matchconditions + valid headers": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "/blog",
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-header",
						NotContains: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "another-header",
						NotContains: "123",
					},
				},
			},
			wantErr: false,
		},
		"multiple 'exact' matchconditions for the same header are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "123",
					},
				},
			},
			wantErr: true,
		},
		"multiple 'exact' matchconditions for different headers are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-different-header",
						Exact: "123",
					},
				},
			},
			wantErr: false,
		},
		"'exact' and 'notexact' matchconditions for the same header with the same value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						NotExact: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'exact' and 'notexact' matchconditions for the same header with different values are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						NotExact: "def",
					},
				},
			},
			wantErr: false,
		},
		"'notexact' with treatMissingAsEmpty and 'exact' for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:                "x-header",
						NotExact:            "abc",
						TreatMissingAsEmpty: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'exact' and 'notexact' with ignoreCase for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:       "x-header",
						Exact:      "abc",
						IgnoreCase: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						NotExact: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'notexact' with ignoreCase and 'exact' for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:       "x-header",
						NotExact:   "abc",
						IgnoreCase: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'notexact' with treatMissingAsEmpty and 'exact' for the same header with different values are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:                "x-header",
						NotExact:            "def",
						TreatMissingAsEmpty: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				},
			},
			wantErr: false,
		},
		"'exact' and 'notexact' matchconditions for different headers with the same value are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-header",
						Exact: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-another-header",
						NotExact: "abc",
					},
				},
			},
			wantErr: false,
		},
		"'contains' and 'notcontains' matchconditions for the same header with the same value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-header",
						NotContains: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'notcontains' with treatMissingAsEmpty and 'contains' for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:                "x-header",
						NotContains:         "abc",
						TreatMissingAsEmpty: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'contains' with ignoreCase and 'notcontains' for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:       "x-header",
						Contains:   "abc",
						IgnoreCase: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-header",
						NotContains: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'notcontains' with ignoreCase and 'contains' for the same header and value are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-header",
						NotContains: "abc",
						IgnoreCase:  true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				},
			},
			wantErr: true,
		},
		"'contains' and 'notcontains' matchconditions for the same header with different values are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-header",
						NotContains: "def",
					},
				},
			},
			wantErr: false,
		},
		"'contains' and 'notcontains' matchconditions for different headers with the same value are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:     "x-header",
						Contains: "abc",
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:        "x-another-header",
						NotContains: "abc",
					},
				},
			},
			wantErr: false,
		},
		"'present' and 'notpresent' matchconditions for the same header are invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:    "x-header",
						Present: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:       "x-header",
						NotPresent: true,
					},
				},
			},
			wantErr: true,
		},
		"'present' and 'notpresent' matchconditions for different headers are valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:    "x-header",
						Present: true,
					},
				}, {
					Header: &contour_v1.HeaderMatchCondition{
						Name:       "x-different-header",
						NotPresent: true,
					},
				},
			},
			wantErr: false,
		},
		"invalid 'regex' value specified": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-different-header",
						Regex: "[",
					},
				},
			},
			wantErr: true,
		},
		"valid 'regex' value specified": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Header: &contour_v1.HeaderMatchCondition{
						Name:  "x-different-header",
						Regex: "foo.*",
					},
				},
			},
			wantErr: false,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			gotErr := headerMatchConditionsValid(tc.matchconditions)

			if !tc.wantErr {
				require.NoError(t, gotErr)
			}

			if tc.wantErr {
				require.Error(t, gotErr)
			}
		})
	}
}

func TestValidateQueryParameterMatchConditions(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		wantErr         bool
	}{
		"empty condition list": {
			matchconditions: nil,
			wantErr:         false,
		},
		"prefix only": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "/blog",
				},
			},
			wantErr: false,
		},
		"valid matchconditions": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:     "param",
						Contains: "abc",
					},
				},
			},
			wantErr: false,
		},
		"prefix matchconditions + valid query parameter": {
			matchconditions: []contour_v1.MatchCondition{
				{
					Prefix: "/blog",
				}, {
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "param",
						Exact: "abc",
					},
				}, {
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:     "another-param",
						Contains: "123",
					},
				},
			},
			wantErr: false,
		},
		"no query parameter matchcondition specified is invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name: "param",
					},
				},
			},
			wantErr: true,
		},
		"multiple query parameter matchconditions in the same branch is invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:    "param",
						Exact:   "abc",
						Present: true,
					},
				},
			},
			wantErr: true,
		},
		"more than one 'exact' condition for the same query parameter is invalid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "param",
						Exact: "abc",
					},
				},
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "param",
						Exact: "def",
					},
				},
			},
			wantErr: true,
		},
		"more than one 'exact' condition for different query parameter is valid": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "param1",
						Exact: "abc",
					},
				},
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "param2",
						Exact: "def",
					},
				},
			},
			wantErr: false,
		},
		"invalid 'regex' value specified": {
			matchconditions: []contour_v1.MatchCondition{
				{
					QueryParameter: &contour_v1.QueryParameterMatchCondition{
						Name:  "x-header",
						Regex: "[",
					},
				},
			},
			wantErr: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			gotErr := queryParameterMatchConditionsValid(tc.matchconditions)

			if !tc.wantErr {
				require.NoError(t, gotErr)
			}

			if tc.wantErr {
				require.Error(t, gotErr)
			}
		})
	}
}

func TestRegexMatchConditionsValid(t *testing.T) {
	tests := map[string]struct {
		matchconditions []contour_v1.MatchCondition
		want            bool
	}{
		"valid regex match condition": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/.*/api",
			}},
			want: true,
		},
		"two regex conditions": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/.*/api",
			}, {
				Regex: "/.*",
			}},
			want: false,
		},
		"Regex and Prefix conditions set": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/.*/api",
			}, {
				Prefix: "/v1",
			}},
			want: false,
		},
		"invalid regex, no slash": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "234",
			}},
			want: false,
		},
		"invalid regex, ": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: "/[a-zA-Z+",
			}},
			want: false,
		},
		"regex with unsupported hex escape": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: `/\x{20AC}`,
			}},
			want: false,
		},
		"regex with unsupported Unicode class": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: `/\pp`,
			}},
			want: false,
		},
		"regex with supported escapes": {
			matchconditions: []contour_v1.MatchCondition{{
				Regex: `/\x41\377\d\\x\.`,
			}},
			want: true,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := pathMatchConditionsValid(tc.matchconditions)
			assert.Equal(t, tc.want, err == nil)
		})
	}
}
