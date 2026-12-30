package comms

import (
	"context"
	"encoding/json"
	"strings"

	"app/services/contract"
	"app/services/mail"
)

type neteaseEnterpriseMailCredential struct {
	Email             string `json:"email"`
	AuthorizationCode string `json:"authorizationCode"`
}

func NewNeteaseEnterpriseMailExecutor() *mailProviderExecutor {
	return &mailProviderExecutor{
		service:   "netease_enterprise_mail",
		protocol:  mail.NewIMAPSMTPProtocol(),
		translate: readNeteaseEnterpriseMailCredential,
	}
}

func readNeteaseEnterpriseMailCredential(_ context.Context, raw string) (mail.Credential, error) {
	var parsed neteaseEnterpriseMailCredential
	if strings.TrimSpace(raw) == "" {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The netease_enterprise_mail Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The netease_enterprise_mail Connection credential must be a JSON object.")
	}
	parsed.Email = strings.TrimSpace(parsed.Email)
	parsed.AuthorizationCode = strings.TrimSpace(parsed.AuthorizationCode)
	parts := strings.Split(parsed.Email, "@")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(parsed.Email, " \t\r\n") {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "NetEase Enterprise Mail email must be a valid email address.")
	}
	if parsed.AuthorizationCode == "" {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "NetEase Enterprise Mail client authorization password must not be empty.")
	}

	secure := true

	return mail.Credential{
		Email:             parsed.Email,
		AuthorizationCode: parsed.AuthorizationCode,
		IMAPHost:          "imaphz.qiye.163.com",
		SMTPHost:          "smtphz.qiye.163.com",
		SMTPPort:          994,
		SMTPSecure:        &secure,
	}, nil
}
