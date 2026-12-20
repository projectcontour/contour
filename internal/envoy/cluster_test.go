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

package envoy

import (
	"testing"

	"github.com/stretchr/testify/assert"
	core_v1 "k8s.io/api/core/v1"
	meta_v1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/projectcontour/contour/internal/dag"
)

func TestTruncatedPath(t *testing.T) {
	tests := map[string]struct {
		parts []string
		want  string
	}{
		"short":      {parts: []string{"default", "kuard", "80"}, want: "default/kuard/80"},
		"exactly 15": {parts: []string{"fifteen-chars-x", "kuard"}, want: "fifteen-chars-x/kuard"},
		"long":       {parts: []string{"long-namespace-name", "long-service-name", "8080"}, want: "long-namespace-/long-service-na/8080"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, truncatedPath(tc.parts...))
		})
	}
}

func TestAnyPositive(t *testing.T) {
	assert.False(t, AnyPositive(0))
	assert.True(t, AnyPositive(1))
	assert.False(t, AnyPositive(0, 0))
	assert.True(t, AnyPositive(1, 0))
	assert.True(t, AnyPositive(0, 1))
}

func TestSecretnameUnique(t *testing.T) {
	secret := func(ns, name string) *dag.Secret {
		return &dag.Secret{Object: &core_v1.Secret{
			ObjectMeta: meta_v1.ObjectMeta{Namespace: ns, Name: name},
			Data:       map[string][]byte{core_v1.TLSCertKey: []byte("cert")},
		}}
	}
	assert.NotEqual(t,
		Secretname(secret("long-namespace-name-number-one", "long-secret-name-one")),
		Secretname(secret("long-namespace-name-number-two", "long-secret-name-two")))
	assert.Regexp(t, `^default/secret/[0-9a-f]{20}$`, Secretname(secret("default", "secret")))
}
