//
// Copyright 2023-2026 The Chainloop Authors.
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

package backend

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	v1 "github.com/chainloop-dev/chainloop/app/artifact-cas/api/cas/v1"
	"github.com/google/go-containerregistry/pkg/v1/types"
)

const (
	AuthorAnnotation = "chainloop.dev"
	// Default prefix for the blobmanager
	DefaultPrefix = "chainloop"
)

type Uploader interface {
	Upload(ctx context.Context, r io.Reader, resource *v1.CASResource) error
	Exists(ctx context.Context, digest string) (bool, error)
	CheckWritePermissions(ctx context.Context) error
}

type UploaderDownloader interface {
	Uploader
	Downloader
	Describer
	ReceiptStore
}

// ReceiptStore records which projects uploaded the full content of an artifact.
// Client uploads are stored under their digest, so a client can not create a receipt.
type ReceiptStore interface {
	// SaveReceipt must be called only after the content sent by the project was verified
	SaveReceipt(ctx context.Context, projectID, digest string) error
	// HasReceipt returns an error when the storage can not tell if the receipt exists
	HasReceipt(ctx context.Context, projectID, digest string) (bool, error)
}

// ReceiptName returns the name of the receipt of a project for the hex digest of an artifact.
// The name starts with the type of the owner, to leave room for other types.
func ReceiptName(projectID, digest string) (string, error) {
	if projectID == "" || digest == "" {
		return "", errors.New("a receipt needs a project and a digest")
	}

	return fmt.Sprintf("receipt-project-%s-%s", projectID, digest), nil
}

type Describer interface {
	Describe(ctx context.Context, digest string) (*v1.CASResource, error)
}

type Downloader interface {
	Download(ctx context.Context, w io.Writer, digest string) error
}

var ErrValidation = errors.New("credentials validation error")

// Provider is an interface that allows to create a backend from a secret
type Provider interface {
	// Provider identifier
	ID() string
	// retrieve a downloader/uploader from a secret
	FromCredentials(ctx context.Context, secretName string) (UploaderDownloader, error)
	// validate and extract credentials from raw json
	ValidateAndExtractCredentials(location string, credsJSON []byte) (any, error)
}

type Providers map[string]Provider

// Detect the media type based on the provided content
func DetectedMediaType(b []byte) types.MediaType {
	return types.MediaType(strings.Split(http.DetectContentType(b), ";")[0])
}
