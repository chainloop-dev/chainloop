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

package smtp

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	nsmtp "net/smtp"
	"time"

	"github.com/chainloop-dev/chainloop/app/controlplane/plugins/sdk/v1"
	"github.com/chainloop-dev/chainloop/pkg/errorsx"
	"github.com/chainloop-dev/chainloop/pkg/netguard"
	"github.com/go-kratos/kratos/v2/log"
)

type Integration struct {
	*sdk.FanOutIntegration
	// dial opens the connection to the SMTP server
	dial netguard.DialFunc
}

const dialTimeout = 10 * time.Second

type registrationRequest struct {
	To       string `json:"to" jsonschema:"format=email,description=The email address to send the email to."`
	From     string `json:"from" jsonschema:"format=email,description=The email address of the sender."`
	User     string `json:"user" jsonschema:"minLength=1,description=The username to use for the SMTP authentication."`
	Password string `json:"password" jsonschema:"format=password,description=The password to use for the SMTP authentication."`
	Host     string `json:"host" jsonschema:"description=The host to use for the SMTP authentication."`
	// TODO: Make the port an integer
	Port string `json:"port" jsonschema:"description=The port to use for the SMTP authentication"`
}

type registrationState struct {
	To   string `json:"to"`
	From string `json:"from"`
	User string `json:"user"`
	Host string `json:"host"`
	Port string `json:"port"`
}

type attachmentRequest struct {
	CC string `json:"cc,omitempty" jsonschema:"format=email,description=The email address of the carbon copy recipient."`
}

type attachmentState struct {
	CC string `json:"cc"`
}

const description = "Send emails with information about a received attestation"

// New creates the SMTP integration. netPolicy applies to the connections to the
// SMTP server set in the registration.
func New(l log.Logger, netPolicy sdk.NetworkPolicy) (sdk.FanOut, error) {
	base, err := sdk.NewFanOut(
		&sdk.NewParams{
			ID:          "smtp",
			Version:     "1.0",
			Description: description,
			Logger:      l,
			InputSchema: &sdk.InputSchema{
				Registration: registrationRequest{},
				Attachment:   attachmentRequest{},
			},
		},
	)

	if err != nil {
		return nil, err
	}

	dial := (&net.Dialer{Timeout: dialTimeout}).DialContext
	if netPolicy.BlockPrivateTargets {
		dial = netguard.PublicOnlyDialContext(net.DefaultResolver.LookupIPAddr, dial)
	}

	return &Integration{FanOutIntegration: base, dial: dial}, nil
}

// Register is executed when a operator wants to register a specific instance of this integration with their Chainloop organization
func (i *Integration) Register(ctx context.Context, req *sdk.RegistrationRequest) (*sdk.RegistrationResponse, error) {
	i.Logger.Info("registration requested")

	// Unmarshal the request
	var request *registrationRequest
	if err := sdk.FromConfig(req.Payload, &request); err != nil {
		return nil, fmt.Errorf("invalid registration request: %w", err)
	}

	to, from, user, password, host, port := request.To, request.From, request.User, request.Password, request.Host, request.Port

	// validate and notify
	subject := "[chainloop] New SMTP integration added!"
	tpl := `
	We successfully registered a new SMTP integration in your Chainloop organization.

	Plugin: %s version: %s
	- Host: %s
	- Port: %s
	- User: %s
	- From: %s
	- To: %s
	`
	body := fmt.Sprintf(tpl, i.Describe().ID, i.Describe().Version, host, port, user, from, to)
	err := i.sendEmail(ctx, host, port, user, password, from, to, "", subject, body)
	if err != nil {
		return nil, fmt.Errorf("sending an email: %w", err)
	}

	response := &sdk.RegistrationResponse{}
	rawConfig, err := sdk.ToConfig(&registrationState{To: to, From: from, User: user, Host: host, Port: port})
	if err != nil {
		return nil, fmt.Errorf("marshalling configuration: %w", err)
	}
	response.Configuration = rawConfig
	response.Credentials = &sdk.Credentials{Password: password}

	return response, nil
}

// Attachment is executed when to attach a registered instance of this integration to a specific workflow
func (i *Integration) Attach(_ context.Context, req *sdk.AttachmentRequest) (*sdk.AttachmentResponse, error) {
	i.Logger.Info("attachment requested")

	// Parse the request that has already been validated against the input schema
	var request *attachmentRequest
	if err := sdk.FromConfig(req.Payload, &request); err != nil {
		return nil, fmt.Errorf("invalid attachment request: %w", err)
	}

	response := &sdk.AttachmentResponse{}
	rawConfig, err := sdk.ToConfig(&attachmentState{CC: request.CC})
	if err != nil {
		return nil, fmt.Errorf("marshalling configuration: %w", err)
	}
	response.Configuration = rawConfig

	return response, nil
}

// Send the SBOM to the configured Dependency Track instance
func (i *Integration) Execute(ctx context.Context, req *sdk.ExecutionRequest) error {
	i.Logger.Info("execution requested")

	if err := validateExecuteRequest(req); err != nil {
		return fmt.Errorf("running validation for workflow id %s: %w", req.Workflow.ID, err)
	}

	var rc *registrationState
	if err := sdk.FromConfig(req.RegistrationInfo.Configuration, &rc); err != nil {
		return errors.New("invalid registration configuration")
	}

	var ac *attachmentState
	if err := sdk.FromConfig(req.AttachmentInfo.Configuration, &ac); err != nil {
		return errors.New("invalid attachment configuration")
	}

	summary, err := sdk.SummaryTable(req)
	if err != nil {
		return fmt.Errorf("generating summary table: %w", err)
	}

	// send the email
	to, from, user, password, host, port := rc.To, rc.From, rc.User, req.RegistrationInfo.Credentials.Password, rc.Host, rc.Port
	subject := "[chainloop] New workflow run finished successfully!"
	if err := i.sendEmail(ctx, host, port, user, password, from, to, ac.CC, subject,
		"<pre>"+summary+"</pre>"); err != nil {
		return fmt.Errorf("sending an email: %w", err)
	}

	return nil
}

func validateExecuteRequest(req *sdk.ExecutionRequest) error {
	if req == nil || req.Input == nil || req.Input.Attestation == nil {
		return errors.New("invalid input")
	}

	if req.RegistrationInfo == nil || req.RegistrationInfo.Configuration == nil {
		return errors.New("missing registration configuration")
	}

	if req.RegistrationInfo.Credentials == nil {
		return errors.New("missing credentials")
	}

	if req.AttachmentInfo == nil || req.AttachmentInfo.Configuration == nil {
		return errors.New("missing attachment configuration")
	}

	return nil
}

func (i *Integration) sendEmail(ctx context.Context, host string, port string, user, password, from, to, cc, subject, body string) error {
	message := "From: " + from + "\n" +
		"To: " + to + "\n" +
		"CC: " + cc + "\n" +
		"MIME-version: 1.0;\nContent-Type: text/html; charset=\"UTF-8\";\n" +
		"Subject: " + subject + "\n\n" +
		body

	auth := nsmtp.PlainAuth("", user, password, host)
	conn, err := i.dial(ctx, "tcp", host+":"+port)
	if err != nil {
		return errorsx.Errorf("error connecting to the SMTP server: %w", err)
	}

	if err := deliver(conn, host, auth, from, to, []byte(message)); err != nil {
		return errorsx.Errorf("error sending email: %w", err)
	}

	return nil
}

// deliver sends a message over conn and closes it. It follows the same steps as
// smtp.SendMail, which does not accept an existing connection.
func deliver(conn net.Conn, host string, auth nsmtp.Auth, from, to string, message []byte) error {
	c, err := nsmtp.NewClient(conn, host)
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()

	if ok, _ := c.Extension("STARTTLS"); ok {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return err
		}
	}

	if ok, _ := c.Extension("AUTH"); !ok {
		return errors.New("smtp: server doesn't support AUTH")
	}

	if err := c.Auth(auth); err != nil {
		return err
	}

	if err := c.Mail(from); err != nil {
		return err
	}

	if err := c.Rcpt(to); err != nil {
		return err
	}

	w, err := c.Data()
	if err != nil {
		return err
	}

	if _, err := w.Write(message); err != nil {
		return err
	}

	if err := w.Close(); err != nil {
		return err
	}

	return c.Quit()
}
