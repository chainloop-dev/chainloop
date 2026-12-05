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
)

// jsonNull is the raw form of a JSON null
const jsonNull = "null"

// jsonObject keeps the fields of a JSON object that the redaction does not change as they are
type jsonObject map[string]json.RawMessage

// RedactIdentities replaces the login of the author and of each reviewer of PR info
// evidence with placeholder. All other fields keep their value and their form, so an
// author string of the older schemas stays a string, and the evidence stays valid
// for the schema it names.
func RedactIdentities(evidence []byte, placeholder string) ([]byte, error) {
	var doc jsonObject
	if err := json.Unmarshal(evidence, &doc); err != nil {
		return nil, fmt.Errorf("decoding evidence: %w", err)
	}

	var data jsonObject
	if err := json.Unmarshal(doc["data"], &data); err != nil {
		return nil, fmt.Errorf("decoding data: %w", err)
	}

	login, err := json.Marshal(placeholder)
	if err != nil {
		return nil, err
	}

	if author, ok := data["author"]; ok && string(author) != jsonNull {
		if data["author"], err = redactAuthor(author, login); err != nil {
			return nil, err
		}
	}

	if raw, ok := data["reviewers"]; ok && string(raw) != jsonNull {
		var reviewers []jsonObject
		if err := json.Unmarshal(raw, &reviewers); err != nil {
			return nil, fmt.Errorf("decoding reviewers: %w", err)
		}

		for _, r := range reviewers {
			r["login"] = login
		}

		if data["reviewers"], err = json.Marshal(reviewers); err != nil {
			return nil, err
		}
	}

	if doc["data"], err = json.Marshal(data); err != nil {
		return nil, err
	}

	return json.Marshal(doc)
}

// redactAuthor replaces the author login. The author is a string in the schemas
// 1.0 to 1.2, and an object in later ones, as Data.UnmarshalJSON also accepts.
// It keeps the form, which a round trip through Data would turn into an object.
func redactAuthor(author, login json.RawMessage) (json.RawMessage, error) {
	var s string
	if err := json.Unmarshal(author, &s); err == nil {
		return login, nil
	}

	var obj jsonObject
	if err := json.Unmarshal(author, &obj); err != nil {
		return nil, fmt.Errorf("author field must be a string or an object: %w", err)
	}

	obj["login"] = login
	return json.Marshal(obj)
}
