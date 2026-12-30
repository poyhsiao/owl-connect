package comms

import (
	"context"
	"encoding/json"
	"strings"

	"app/services/contract"
	"app/services/mail"
)

var neteaseMailServers = map[string]struct{ imap, smtp string }{
	"163.com":  {"imap.163.com", "smtp.163.com"},
	"126.com":  {"imap.126.com", "smtp.126.com"},
	"yeah.net": {"imap.yeah.net", "smtp.yeah.net"},
}

type neteaseMailCredential struct {
	Email             string `json:"email"`
	AuthorizationCode string `json:"authorizationCode"`
}

func NewNeteaseMailExecutor() *mailProviderExecutor {
	return &mailProviderExecutor{
		service:   "netease_mail",
		protocol:  mail.NewIMAPSMTPProtocol(),
		translate: readNeteaseMailCredential,
	}
}

func readNeteaseMailCredential(_ context.Context, raw string) (mail.Credential, error) {
	var parsed neteaseMailCredential
	if strings.TrimSpace(raw) == "" {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The netease_mail Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The netease_mail Connection credential must be a JSON object.")
	}
	parsed.Email = strings.TrimSpace(parsed.Email)
	parsed.AuthorizationCode = strings.TrimSpace(parsed.AuthorizationCode)
	parts := strings.Split(parsed.Email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(parsed.Email, " \t\r\n") {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "NetEase Mail email must be a valid email address.")
	}
	servers, ok := neteaseMailServers[strings.ToLower(parts[1])]
	if !ok {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "NetEase Mail supports only 163.com, 126.com, and yeah.net personal accounts.")
	}
	if len(parsed.AuthorizationCode) != 16 {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "NetEase Mail authorization code must be 16 characters.")
	}

	return mail.Credential{
		Email:             parsed.Email,
		AuthorizationCode: parsed.AuthorizationCode,
		IMAPHost:          servers.imap,
		SMTPHost:          servers.smtp,
	}, nil
}
