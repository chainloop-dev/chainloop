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

package biz

import (
	"context"
	"errors"
	"fmt"

	"github.com/chainloop-dev/chainloop/pkg/otelx"
	"github.com/google/uuid"
)

// ExternalIdentity is an identity authenticated by an external provider
type ExternalIdentity struct {
	Issuer string
	// Subject is the stable identifier of the identity in the issuer. It is empty when the provider
	// gives no usable one, then each login depends on the email
	Subject string
	Email   string
}

// ErrLoginRefused is returned when an authenticated identity can not be matched safely to an account
type ErrLoginRefused struct {
	// message is safe to show to the user
	message string
	// Reason is for the server log only, it can reveal that an account exists
	Reason string
}

func (e *ErrLoginRefused) Error() string {
	return e.message
}

const (
	loginRefusedNoEmail = "your identity provider did not send an email address, please contact your administrator"
	loginRefusedNoMatch = "we could not log you in with this login method. If you have used Chainloop before with a different one, please log in with that one. Otherwise, contact your administrator"
)

// UpsertByIdentity finds or creates the user of an external identity.
//
// A linked identity always resolves to its user, whatever its email is now. The email is used only once, to
// link an identity that we have not seen before to an existing user or to a new one. Users created before
// identities existed get linked this way at their next login.
//
// A user has one identity for each issuer.
func (uc *UserUseCase) UpsertByIdentity(ctx context.Context, identity *ExternalIdentity, opts *UpsertByEmailOpts) (*User, error) {
	ctx, span := otelx.Start(ctx, userTracer, "UserUseCase.UpsertByIdentity")
	defer span.End()

	if identity == nil || identity.Issuer == "" {
		return nil, NewErrValidationStr("an identity with an issuer is required")
	}

	if opts == nil {
		opts = &UpsertByEmailOpts{}
	}

	if identity.Subject != "" {
		u, err := uc.userRepo.FindByIdentity(ctx, identity.Issuer, identity.Subject)
		if err != nil {
			return nil, err
		}

		if u != nil {
			return uc.completeLogin(ctx, u, false, opts)
		}
	}

	if identity.Email == "" {
		return nil, &ErrLoginRefused{message: loginRefusedNoEmail, Reason: "no email in the identity"}
	}

	u, created, err := uc.findOrCreateByEmail(ctx, identity.Email, opts)
	if err != nil {
		return nil, err
	}

	if identity.Subject == "" {
		// There is nothing to link, but it can't open an account that belongs to an identity either
		linked, err := uc.hasIdentityFrom(ctx, u, identity.Issuer)
		if err != nil {
			return nil, err
		}
		if linked {
			return nil, &ErrLoginRefused{message: loginRefusedNoMatch, Reason: "no usable subject and the user is linked to an identity of this issuer"}
		}
	} else {
		if err := uc.userRepo.LinkIdentity(ctx, uuid.MustParse(u.ID), identity.Issuer, identity.Subject); err != nil {
			if IsErrAlreadyExists(err) {
				return nil, &ErrLoginRefused{message: loginRefusedNoMatch, Reason: err.Error()}
			}
			return nil, fmt.Errorf("failed to link identity: %w", err)
		}

		uc.logger.Infow("msg", "identity linked", "user_id", u.ID, "issuer", identity.Issuer, "subject", identity.Subject, "new_user", created)
	}

	return uc.completeLogin(ctx, u, created, opts)
}

func (uc *UserUseCase) hasIdentityFrom(ctx context.Context, u *User, issuer string) (bool, error) {
	linked, err := uc.userRepo.HasIdentityFrom(ctx, uuid.MustParse(u.ID), issuer)
	if err != nil {
		return false, fmt.Errorf("failed to find identities: %w", err)
	}

	return linked, nil
}

// AsErrLoginRefused returns the refusal in the error chain, if any
func AsErrLoginRefused(err error) (*ErrLoginRefused, bool) {
	var refused *ErrLoginRefused
	ok := errors.As(err, &refused)
	return refused, ok
}
