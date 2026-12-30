package comms

import (
	"context"
	"encoding/json"
	"net/netip"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers"
)

type genericIMAPCredential struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	IMAPHost string `json:"imapHost"`
	SMTPHost string `json:"smtpHost"`
	SMTPPort string `json:"smtpPort"`
}

func NewGenericIMAPExecutor() *mailProviderExecutor {
	return &mailProviderExecutor{
		service:   "generic_imap",
		protocol:  mail.NewIMAPSMTPProtocol(),
		translate: readGenericIMAPCredential,
	}
}

func readGenericIMAPCredential(ctx context.Context, raw string) (mail.Credential, error) {
	var parsed genericIMAPCredential
	if strings.TrimSpace(raw) == "" {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The generic_imap Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "The generic_imap Connection credential must be a JSON object.")
	}
	parsed.Email = strings.TrimSpace(parsed.Email)
	parsed.IMAPHost = strings.TrimSpace(parsed.IMAPHost)
	parsed.SMTPHost = strings.TrimSpace(parsed.SMTPHost)
	parsed.SMTPPort = strings.TrimSpace(parsed.SMTPPort)
	if !strings.Contains(parsed.Email, "@") || strings.ContainsAny(parsed.Email, " \t\r\n") ||
		len(strings.Split(parsed.Email, "@")) != 2 {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "IMAP mailbox email must be a valid email address.")
	}
	if parsed.Password == "" {
		return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "IMAP mailbox password must not be empty.")
	}
	allowPrivate := providers.AllowPrivateNetworkForContext(ctx)
	imapHost, err := validateMailHost(parsed.IMAPHost, "IMAP host", allowPrivate)
	if err != nil {
		return mail.Credential{}, err
	}
	smtpHost := parsed.SMTPHost
	if smtpHost == "" {
		smtpHost = imapHost
		if strings.HasPrefix(imapHost, "imap.") || strings.HasPrefix(imapHost, "imap-") {
			smtpHost = "smtp" + imapHost[4:]
		}
	}
	smtpHost, err = validateMailHost(smtpHost, "SMTP host", allowPrivate)
	if err != nil {
		return mail.Credential{}, err
	}
	var smtpPort int
	if parsed.SMTPPort != "" {
		port, err := strconv.Atoi(parsed.SMTPPort)
		if err != nil || port < 1 || port > 65535 {
			return mail.Credential{}, contract.Errorf(contract.ErrCredentialInvalid, "SMTP port must be a port number between 1 and 65535.")
		}
		smtpPort = port
	}

	return mail.Credential{
		Email:             parsed.Email,
		AuthorizationCode: parsed.Password,
		IMAPHost:          imapHost,
		SMTPHost:          smtpHost,
		SMTPPort:          smtpPort,
	}, nil
}

func validateMailHost(value, label string, allowPrivate bool) (string, error) {
	if value == "" || strings.ContainsAny(value, " /:@?#") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "%s must be a valid hostname.", label)
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(value); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "%s must resolve to a public address.", label)
		}
	} else if _, err := netip.ParseAddr(value); err == nil {
		return value, nil
	}

	return strings.ToLower(value), nil
}
