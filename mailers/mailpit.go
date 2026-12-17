package mailers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	"go.laravel.com/mail"
)

const DefaultMailpitEndpoint = "http://mailpit:8025"

// Mailpit sends mail through the Mailpit HTTP API for local and test environments.
type Mailpit struct {
	Endpoint string
}

type mailpitAddress struct {
	Name  string `json:"Name,omitempty"`
	Email string `json:"Email"`
}

type mailpitAttachment struct {
	Content     string `json:"Content"`
	Filename    string `json:"Filename"`
	ContentType string `json:"ContentType"`
	ContentID   string `json:"ContentID,omitempty"`
}

type mailpitMessage struct {
	From        mailpitAddress      `json:"From"`
	To          []mailpitAddress    `json:"To,omitempty"`
	CC          []mailpitAddress    `json:"CC,omitempty"`
	BCC         []mailpitAddress    `json:"BCC,omitempty"`
	ReplyTo     []mailpitAddress    `json:"ReplyTo,omitempty"`
	Subject     string              `json:"Subject,omitempty"`
	Text        string              `json:"Text,omitempty"`
	HTML        string              `json:"HTML,omitempty"`
	Attachments []mailpitAttachment `json:"Attachments,omitempty"`
	Tags        []string            `json:"Tags,omitempty"`
	Headers     map[string]string   `json:"Headers,omitempty"`
}

func (m *Mailpit) Send(ctx context.Context, email *mail.Email) error {
	message, err := m.message(ctx, email)
	if err != nil {
		return err
	}

	body, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("mailpit: encode message: %w", err)
	}

	endpoint := strings.TrimRight(m.Endpoint, "/")
	if endpoint == "" {
		endpoint = DefaultMailpitEndpoint
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/api/v1/send", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("mailpit: create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("mailpit: send message: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		detail, _ := io.ReadAll(io.LimitReader(res.Body, 1024))
		return fmt.Errorf("mailpit: %s: %s", res.Status, strings.TrimSpace(string(detail)))
	}

	return nil
}

func (m *Mailpit) message(ctx context.Context, email *mail.Email) (mailpitMessage, error) {
	message := mailpitMessage{
		From:    toMailpitAddress(email.From),
		To:      toMailpitAddresses(email.To),
		CC:      toMailpitAddresses(email.CC),
		BCC:     toMailpitAddresses(email.BCC),
		ReplyTo: toMailpitAddresses(email.ReplyTo),
		Subject: email.Subject,
		Text:    email.Text,
		HTML:    email.HTML,
		Headers: email.Headers,
		Tags:    mailpitTags(email.Tags),
	}

	for _, attachment := range email.Attachments {
		data, err := attachment.Read(ctx)
		if err != nil {
			return mailpitMessage{}, err
		}
		message.Attachments = append(message.Attachments, mailpitAttachment{
			Content:     base64.StdEncoding.EncodeToString(data),
			Filename:    attachment.Name(),
			ContentType: attachment.ContentType(),
			ContentID:   attachment.ContentID(),
		})
	}

	return message, nil
}

func toMailpitAddress(address mail.Address) mailpitAddress {
	return mailpitAddress{Name: address.Name, Email: address.Email}
}

func toMailpitAddresses(addresses []mail.Address) []mailpitAddress {
	if len(addresses) == 0 {
		return nil
	}
	result := make([]mailpitAddress, 0, len(addresses))
	for _, address := range addresses {
		result = append(result, toMailpitAddress(address))
	}
	return result
}

func mailpitTags(tags map[string]string) []string {
	if len(tags) == 0 {
		return nil
	}
	result := make([]string, 0, len(tags))
	for name, value := range tags {
		result = append(result, name+":"+value)
	}
	sort.Strings(result)
	return result
}
