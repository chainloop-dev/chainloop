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

package prinfo

import (
	"encoding/json"
	"fmt"
	"strings"
)

// jsonNull is the raw form of a JSON null
const jsonNull = "null"

// jsonObject keeps the fields of a JSON object that the redaction does not change as they are
type jsonObject map[string]json.RawMessage

// keys returns the keys of the object that match name. Like encoding/json, which the
// validation before the redaction uses, the match ignores case.
func (o jsonObject) keys(name string) []string {
	var out []string
	for k := range o {
		if strings.EqualFold(k, name) {
			out = append(out, k)
		}
	}
	return out
}

// RedactIdentities replaces the login of the author and of each reviewer of PR info
// evidence with placeholder. All other fields keep their value and their form, so an
// author string of the older schemas stays a string, and the evidence stays valid
// for the schema it names.
func RedactIdentities(evidence []byte, placeholder string) ([]byte, error) {
	login, err := json.Marshal(placeholder)
	if err != nil {
		return nil, err
	}

	var doc jsonObject
	if err := json.Unmarshal(evidence, &doc); err != nil {
		return nil, fmt.Errorf("decoding evidence: %w", err)
	}

	for _, dataKey := range doc.keys("data") {
		var data jsonObject
		if err := json.Unmarshal(doc[dataKey], &data); err != nil {
			return nil, fmt.Errorf("decoding data: %w", err)
		}

		for _, k := range data.keys("author") {
			if data[k], err = redactAuthor(data[k], login); err != nil {
				return nil, err
			}
		}

		for _, k := range data.keys("reviewers") {
			if data[k], err = redactReviewers(data[k], login); err != nil {
				return nil, err
			}
		}

		if doc[dataKey], err = json.Marshal(data); err != nil {
			return nil, err
		}
	}

	return json.Marshal(doc)
}

// redactAuthor replaces the author login. The author is a string in the schemas
// 1.0 to 1.2, and an object in later ones, as Data.UnmarshalJSON also accepts.
// It keeps the form, which a round trip through Data would turn into an object.
func redactAuthor(author, login json.RawMessage) (json.RawMessage, error) {
	if string(author) == jsonNull {
		return author, nil
	}

	var s string
	if err := json.Unmarshal(author, &s); err == nil {
		return login, nil
	}

	var obj jsonObject
	if err := json.Unmarshal(author, &obj); err != nil {
		return nil, fmt.Errorf("author field must be a string or an object: %w", err)
	}

	setLogin(obj, login)
	return json.Marshal(obj)
}

// redactReviewers replaces the login of each reviewer
func redactReviewers(raw, login json.RawMessage) (json.RawMessage, error) {
	if string(raw) == jsonNull {
		return raw, nil
	}

	var reviewers []jsonObject
	if err := json.Unmarshal(raw, &reviewers); err != nil {
		return nil, fmt.Errorf("decoding reviewers: %w", err)
	}

	for _, r := range reviewers {
		setLogin(r, login)
	}

	return json.Marshal(reviewers)
}

// setLogin replaces each login field of an account object, in any letter case.
// The schema requires the field, so it adds it when the object has none.
func setLogin(obj jsonObject, login json.RawMessage) {
	keys := obj.keys("login")
	if len(keys) == 0 {
		keys = []string{"login"}
	}

	for _, k := range keys {
		obj[k] = login
	}
}
