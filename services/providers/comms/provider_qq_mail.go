package comms

import (
	"context"
	"encoding/json"
	stdmail "net/mail"
	"strings"

	"app/services/contract"
	"app/services/mail"
	"app/services/providers"
)

const (
	qqMailIMAPHost = "imap.qq.com"
	qqMailSMTPHost = "smtp.qq.com"
)

var qqMailActions = map[string]string{
	"qq_mail.list_folders":        mail.MailActionListFolders,
	"qq_mail.send_email":          mail.MailActionSendEmail,
	"qq_mail.search_emails":       mail.MailActionSearchEmails,
	"qq_mail.get_email":           mail.MailActionGetEmail,
	"qq_mail.download_attachment": mail.MailActionDownloadAttachment,
	"qq_mail.mark_email_read":     mail.MailActionMarkEmailRead,
	"qq_mail.mark_email_unread":   mail.MailActionMarkEmailUnread,
	"qq_mail.move_email":          mail.MailActionMoveEmail,
	"qq_mail.delete_email":        mail.MailActionDeleteEmail,
	"qq_mail.get_folder_status":   mail.MailActionGetFolderStatus,
	"qq_mail.reply_email":         mail.MailActionReplyEmail,
	"qq_mail.forward_email":       mail.MailActionForwardEmail,
}

type qqMailCredential struct {
	Email             string `json:"email"`
	AuthorizationCode string `json:"authorizationCode"`
}

type qqMailExecutor struct {
	Protocol mail.Protocol
}

func NewQQMailExecutor() *qqMailExecutor {
	return &qqMailExecutor{Protocol: mail.NewIMAPSMTPProtocol()}
}

func (e *qqMailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := qqMailActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential qqMailCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The QQ Mail Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The QQ Mail Connection credential must be a JSON object.")
	}
	credential.Email = strings.TrimSpace(credential.Email)
	credential.AuthorizationCode = strings.TrimSpace(credential.AuthorizationCode)
	if parts := strings.Split(credential.Email, "@"); len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(credential.Email, " \t\r\n") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "QQ Mail email must be a valid email address.")
	}
	if parsed, err := stdmail.ParseAddress(credential.Email); err != nil || parsed.Address != credential.Email {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "QQ Mail email must be a valid email address.")
	}
	if len(credential.AuthorizationCode) != 16 {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "QQ Mail authorization code must be 16 characters.")
	}

	protocol := e.Protocol
	if protocol == nil {
		protocol = mail.NewIMAPSMTPProtocol()
	}
	delegated, err := json.Marshal(mail.Credential{
		Email:             credential.Email,
		AuthorizationCode: credential.AuthorizationCode,
		IMAPHost:          qqMailIMAPHost,
		SMTPHost:          qqMailSMTPHost,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The QQ Mail Connection credential could not be prepared.")
	}
	executor := mail.MailProvider(mail.ProviderOptions{Protocol: protocol}).Executor
	result, err := executor.Execute(ctx, contract.ExecuteRequest{
		ActionID:    action,
		Credentials: string(delegated),
		Input:       req.Input,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.AuthorizationCode)
	}

	return result, nil
}

func mustQQMailCredentialJSON(credential mail.Credential) string {
	raw, err := json.Marshal(credential)
	if err != nil {
		panic(err)
	}

	return string(raw)
}
