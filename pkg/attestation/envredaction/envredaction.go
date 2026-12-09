//
// Copyright 2026 The Chainloop Authors.
//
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

// Package envredaction replaces the values of selected environment variables stored in an
// attestation with a fixed placeholder. The crafter applies it, and the control plane uses
// the same rules to check pushed attestations.
package envredaction

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// RedactedValue replaces the value of a redacted environment variable.
const RedactedValue = "[REDACTED]"

// ValidateNames checks the exact variable names of an organization redaction list.
// An empty name, a name with surrounding whitespace, or a name with "=" never matches a variable, so its value stays clear.
func ValidateNames(names []string) error {
	for _, name := range names {
		trimmed := strings.TrimSpace(name)
		if trimmed == "" {
			return errors.New("redacted env vars contain an empty variable name")
		}
		if trimmed != name {
			return fmt.Errorf("redacted env var name %q has leading or trailing whitespace", name)
		}
		if strings.Contains(name, "=") {
			return fmt.Errorf("redacted env var name %q contains '=', which an environment variable name cannot have", name)
		}
	}
	return nil
}

// Apply replaces, in place, the value of each named variable that is present in env.
// The key stays, so the attestation shows that a value existed and was hidden on purpose.
func Apply(env map[string]string, names []string) {
	for _, name := range names {
		if _, ok := env[name]; ok {
			env[name] = RedactedValue
		}
	}
}

// Violations returns, sorted, the named variables that have a non-empty value other than
// RedactedValue. An absent or empty value reveals nothing.
func Violations(env map[string]string, names []string) []string {
	var out []string
	for _, name := range names {
		if IsClear(env[name]) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// IsClear reports whether a value that the setting redacts still holds data:
// it is not empty and it is not the placeholder.
func IsClear(v string) bool {
	return v != "" && v != RedactedValue
}
