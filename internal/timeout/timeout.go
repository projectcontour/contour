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

package timeout

import (
	"fmt"
	"math"
	"time"
)

// maxEnvoySeconds is the longest timeout, in seconds, that Envoy accepts.
// Envoy stores timeouts as nanoseconds in an int64.
// https://github.com/envoyproxy/envoy/blob/v1.40.2/source/common/protobuf/utility.cc#L37-L52
const maxEnvoySeconds = (math.MaxInt64 - 999999999) / int64(time.Second)

// Setting describes a timeout setting that can be exactly one of:
// disable the timeout entirely, use the default, or use a specific
// value. The zero value is a Setting representing "use the default".
type Setting struct {
	val      time.Duration
	valset   bool
	disabled bool
}

// IsDisabled returns whether the timeout should be disabled entirely.
func (s Setting) IsDisabled() bool {
	return s.disabled
}

// UseDefault returns whether the default proxy timeout value should be
// used.
func (s Setting) UseDefault() bool {
	return !s.disabled && !s.valset
}

// Duration returns the explicit timeout value if one exists.
func (s Setting) Duration() time.Duration {
	return s.val
}

// DefaultSetting returns a Setting representing "use the default".
func DefaultSetting() Setting {
	return Setting{}
}

// DisabledSetting returns a Setting representing "disable the timeout".
func DisabledSetting() Setting {
	return Setting{disabled: true}
}

// DurationSetting returns a timeout setting with the given duration.
func DurationSetting(duration time.Duration) Setting {
	if duration == 0 {
		return DefaultSetting()
	}
	return Setting{val: duration, valset: true}
}

// Parse parses string representations of timeout settings that we pass
// in various places in a standard way:
//   - an empty string means "use the default".
//   - any valid representation of "0" means "use the default".
//   - a valid Go duration string is used as the specific timeout value.
//   - "infinity" or "infinite" means "disable the timeout".
//   - any other value, including a negative duration, results in an error.
func Parse(timeout string) (Setting, error) {
	// An empty string is interpreted as no explicit timeout specified, so
	// use the Envoy default.
	if timeout == "" {
		return DefaultSetting(), nil
	}

	// Interpret "infinity" or "infinite" as a disabled/infinite timeout, which envoy config
	// usually expects as an explicit value of 0.
	if timeout == "infinity" || timeout == "infinite" {
		return DisabledSetting(), nil
	}

	d, err := time.ParseDuration(timeout)
	if err != nil {
		return Setting{}, fmt.Errorf("unable to parse timeout string %q: %w", timeout, err)
	}

	// Envoy rejects negative durations, which would cause the whole
	// configuration update containing the timeout to be rejected.
	if d < 0 {
		return Setting{}, fmt.Errorf("invalid timeout string %q: duration must not be negative", timeout)
	}

	// Envoy rejects durations that cannot be stored as nanoseconds in an int64.
	if int64(d/time.Second) > maxEnvoySeconds {
		return Setting{}, fmt.Errorf("invalid timeout string %q: duration must be less than %ds", timeout, maxEnvoySeconds+1)
	}

	if d == 0 {
		return DefaultSetting(), nil
	}

	return DurationSetting(d), nil
}

// ParseMaxAge parses string representations of "max age" values used mostly
// in cache related settings. An example of this is the MaxAge field of the
// CORS policy:
//   - an empty string means "use the default".
//   - 0 means "disable cache".
//   - a valid Go duration string is used as the specific timeout value.
//   - any other input means "use the default".
func ParseMaxAge(timeout string) (Setting, error) {
	if timeout == "" {
		return DefaultSetting(), nil
	}

	d, err := time.ParseDuration(timeout)
	if err != nil {
		return Setting{}, fmt.Errorf("unable to parse timeout string %q: %w", timeout, err)
	}
	if d < 0 {
		return Setting{}, fmt.Errorf("invalid timeout string %q: duration must not be negative", timeout)
	}
	if d == 0 {
		return DisabledSetting(), nil
	}
	return DurationSetting(d), nil
}
