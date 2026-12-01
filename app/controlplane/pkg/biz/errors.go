//
// Copyright 2024-2026 The Chainloop Authors.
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

package biz

import (
	"errors"
	"fmt"
)

type ErrNotFound struct {
	entity string
}

func NewErrNotFound(entity string) ErrNotFound {
	return ErrNotFound{entity}
}

func (e ErrNotFound) Error() string {
	return fmt.Sprintf("%s not found", e.entity)
}

func IsNotFound(err error) bool {
	return errors.As(err, &ErrNotFound{})
}

type ErrInvalidUUID struct {
	err error
}

func NewErrInvalidUUID(err error) ErrInvalidUUID {
	return ErrInvalidUUID{err}
}

func (e ErrInvalidUUID) Error() string {
	return fmt.Sprintf("invalid UUID: %s", e.err.Error())
}

func IsErrInvalidUUID(err error) bool {
	return errors.As(err, &ErrInvalidUUID{})
}

type ErrValidation struct {
	err error
}

func NewErrValidationStr(errMsg string) ErrValidation {
	return ErrValidation{errors.New(errMsg)}
}

func NewErrValidation(err error) ErrValidation {
	return ErrValidation{err}
}

func (e ErrValidation) Error() string {
	return fmt.Sprintf("validation error: %s", e.err.Error())
}

func IsErrValidation(err error) bool {
	return errors.As(err, &ErrValidation{})
}

type ErrNotImplemented struct {
	msg string
}

func NewErrNotImplemented(msg string) ErrNotImplemented {
	return ErrNotImplemented{msg}
}

func (e ErrNotImplemented) Error() string {
	return fmt.Sprintf("not implemented: %s", e.msg)
}

func IsErrNotImplemented(err error) bool {
	return errors.As(err, &ErrNotImplemented{})
}

type ErrUnauthorized struct {
	err error
}

func NewErrUnauthorizedStr(errMsg string) ErrUnauthorized {
	return ErrUnauthorized{errors.New(errMsg)}
}

func NewErrUnauthorized(err error) ErrUnauthorized {
	return ErrUnauthorized{err}
}

func (e ErrUnauthorized) Error() string {
	return fmt.Sprintf("authorization error: %s", e.err.Error())
}

func IsErrUnauthorized(err error) bool {
	return errors.As(err, &ErrUnauthorized{})
}

// A referrer with the same digest points to two different artifact types
// and we require filtering out which one
type ErrAmbiguousReferrer struct {
	digest string
	// what kinds contain duplicates
	kinds []string
}

func NewErrReferrerAmbiguous(digest string, kinds []string) error {
	return ErrAmbiguousReferrer{digest, kinds}
}

func (e ErrAmbiguousReferrer) Error() string {
	return fmt.Sprintf("digest %s present in %d kinds %q", e.digest, len(e.kinds), e.kinds)
}

type ErrInvalidTimeWindow struct {
	err error
}

func NewErrInvalidTimeWindowStr(errMsg string) ErrInvalidTimeWindow {
	return ErrInvalidTimeWindow{errors.New(errMsg)}
}

func NewErrInvalidTimeWindow(err error) ErrInvalidTimeWindow {
	return ErrInvalidTimeWindow{err}
}

func (e ErrInvalidTimeWindow) Error() string {
	return fmt.Sprintf("time window error: %s", e.err.Error())
}

func IsErrInvalidTimeWindow(err error) bool {
	return errors.As(err, &ErrInvalidTimeWindow{})
}

type ErrAttestationStateConflict struct {
	got, want string
}

func NewErrAttestationStateConflict(got, want string) error {
	return &ErrAttestationStateConflict{got, want}
}

func (e *ErrAttestationStateConflict) Error() string {
	return fmt.Sprintf("the provided base digest doesn't match the stored state, it might have changed, got=%q, want=%q", e.got, e.want)
}

func IsErrAttestationStateConflict(err error) bool {
	var e *ErrAttestationStateConflict
	return errors.As(err, &e)
}

// ErrReleasedVersionImmutable is returned when the organization blocks new
// attestations on already-released (immutable) project versions and a push
// targets such a version.
type ErrReleasedVersionImmutable struct {
	version string
}

func NewErrReleasedVersionImmutable(version string) error {
	return &ErrReleasedVersionImmutable{version}
}

func (e *ErrReleasedVersionImmutable) Error() string {
	return fmt.Sprintf("version %q is released and immutable: attestations cannot be added", e.version)
}

func IsErrReleasedVersionImmutable(err error) bool {
	var e *ErrReleasedVersionImmutable
	return errors.As(err, &e)
}

type ErrAlreadyExists struct {
	err error
}

func NewErrAlreadyExists(err error) ErrAlreadyExists {
	return ErrAlreadyExists{err}
}

func NewErrAlreadyExistsStr(errMsg string) ErrAlreadyExists {
	return ErrAlreadyExists{errors.New(errMsg)}
}

func (e ErrAlreadyExists) Error() string {
	return fmt.Sprintf("duplicated: %s", e.err.Error())
}

func IsErrAlreadyExists(err error) bool {
	return errors.As(err, &ErrAlreadyExists{})
}

// ErrInvalidPassphrase is returned when the attestation state stored for a
// workflow run cannot be decrypted with the passphrase derived from the current
// request token. It typically means the state was created by a run that
// authenticated with a different token, for example after the API token was
// rotated.
type ErrInvalidPassphrase struct{}

func NewErrInvalidPassphrase() ErrInvalidPassphrase {
	return ErrInvalidPassphrase{}
}

func (e ErrInvalidPassphrase) Error() string {
	return "the attestation state was created with a different token, use the same token that ran 'attestation init', or reset the attestation and run 'attestation init' again"
}

func IsErrInvalidPassphrase(err error) bool {
	return errors.As(err, &ErrInvalidPassphrase{})
}

// ErrFailedPrecondition is returned when the request is valid but the state of the
// resource does not allow it, for example an event for a run that is no longer in progress.
type ErrFailedPrecondition struct {
	msg string
}

func NewErrFailedPreconditionStr(msg string) ErrFailedPrecondition {
	return ErrFailedPrecondition{msg}
}

func (e ErrFailedPrecondition) Error() string {
	return e.msg
}

func IsErrFailedPrecondition(err error) bool {
	return errors.As(err, &ErrFailedPrecondition{})
}
