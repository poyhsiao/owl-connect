package comms

import (
	"context"
	"encoding/json"
	"strings"

	"app/services/contract"
	"app/services/mail"
)

// mailProviderExecutor adapts a service-prefixed mailbox provider onto the
// shared IMAP/SMTP mail executor.
type mailProviderExecutor struct {
	service   string
	protocol  mail.Protocol
	translate func(ctx context.Context, raw string) (mail.Credential, error)
	transit   mail.TransitUploader
}

func (e *mailProviderExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	prefix := e.service + "."
	if !strings.HasPrefix(req.ActionID, prefix) {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := e.translate(ctx, req.Credentials)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The %s Connection credential is invalid.", e.service)
	}
	req.ActionID = "mail." + strings.TrimPrefix(req.ActionID, prefix)
	req.Credentials = string(encoded)

	return mail.NewExecutor(mail.ProviderOptions{Protocol: e.protocol, UploadTransit: e.transit}).Execute(ctx, req)
}
