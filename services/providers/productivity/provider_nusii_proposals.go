package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const nusiiProposalsDefaultBaseURL = "https://app.nusii.com/api/v2/"

type nusiiProposalsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNusiiProposalsExecutor() *nusiiProposalsExecutor {
	return &nusiiProposalsExecutor{client: http.DefaultClient}
}

var nusiiProposalsActionNames = map[string]bool{
	"nusii_proposals.get_account":      true,
	"nusii_proposals.list_clients":     true,
	"nusii_proposals.get_client":       true,
	"nusii_proposals.create_client":    true,
	"nusii_proposals.list_proposals":   true,
	"nusii_proposals.get_proposal":     true,
	"nusii_proposals.create_proposal":  true,
	"nusii_proposals.update_proposal":  true,
	"nusii_proposals.archive_proposal": true,
	"nusii_proposals.send_proposal":    true,
	"nusii_proposals.list_templates":   true,
	"nusii_proposals.get_template":     true,
	"nusii_proposals.list_users":       true,
	"nusii_proposals.list_themes":      true,
}

var nusiiProposalsStatuses = map[string]bool{
	"draft": true, "pending": true, "accepted": true, "rejected": true, "clarification": true,
}

var nusiiProposalsClientFields = []string{
	"email", "name", "surname", "currency", "business", "locale", "pdf_page_size", "web",
	"telephone", "address", "city", "postcode", "country", "state",
}

var nusiiProposalsProposalCreateFields = []string{
	"title", "client_id", "client_email", "template_id", "document_section_title", "prepared_by_id",
	"expires_at", "display_date", "report", "exclude_total", "exclude_total_in_pdf", "theme",
}

var nusiiProposalsProposalUpdateFields = []string{
	"title", "client_id", "client_email", "document_section_title", "prepared_by_id",
	"expires_at", "display_date", "report", "exclude_total", "exclude_total_in_pdf", "theme",
}

var nusiiProposalsSendFields = []string{
	"email", "recipients", "cc", "bcc", "subject", "message", "save_email_template", "sender_id", "sender_email",
}

func (e *nusiiProposalsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !nusiiProposalsActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Nusii Proposals", providers.APIKeyHeader("authorization", "Token token="))
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == "" {
		baseURL = nusiiProposalsDefaultBaseURL
	}
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	input := req.Input

	switch req.ActionID {
	case "nusii_proposals.get_account":
		path = "account/me"
	case "nusii_proposals.list_clients", "nusii_proposals.list_proposals", "nusii_proposals.list_templates", "nusii_proposals.list_users":
		if err := nusiiProposalsPagedQuery(input, query); err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "nusii_proposals.list_clients":
			path = "clients"
		case "nusii_proposals.list_users":
			path = "users"
		case "nusii_proposals.list_templates":
			path = "templates"
			if value, ok := input["public_templates"].(bool); ok {
				query.Set("public_templates", strconv.FormatBool(value))
			}
		case "nusii_proposals.list_proposals":
			path = "proposals"
			if status := providers.ProviderOptionalString(input, "status"); status != "" {
				if !nusiiProposalsStatuses[status] {
					return nil, contract.Errorf(contract.ErrInvalidInput, "status must be one of draft, pending, accepted, rejected, clarification.")
				}
				query.Set("status", status)
			}
			if value, ok := input["archived"].(bool); ok {
				query.Set("archived", strconv.FormatBool(value))
			}
			if email := providers.ProviderOptionalString(input, "recipient_email"); email != "" {
				query.Set("recipient_email", email)
			}
			if emails := providers.ProviderStringListQuery(input["recipient_emails"]); emails != "" {
				query.Set("recipient_emails", emails)
			}
		}
	case "nusii_proposals.create_client":
		if err := nusiiProposalsRequireStrings(input, "email", "name"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "clients"
		body = map[string]any{"client": nusiiProposalsPick(input, nusiiProposalsClientFields)}
	case "nusii_proposals.create_proposal":
		method, path = http.MethodPost, "proposals"
		body = map[string]any{"proposal": nusiiProposalsPick(input, nusiiProposalsProposalCreateFields)}
	case "nusii_proposals.list_themes":
		path = "themes"
	default:
		id, err := nusiiProposalsResourceID(input)
		if err != nil {
			return nil, err
		}
		switch req.ActionID {
		case "nusii_proposals.get_client":
			path = "clients/" + id
		case "nusii_proposals.get_proposal":
			path = "proposals/" + id
		case "nusii_proposals.get_template":
			path = "templates/" + id
		case "nusii_proposals.update_proposal":
			method = http.MethodPut
			path = "proposals/" + id
			body = nusiiProposalsPick(input, nusiiProposalsProposalUpdateFields)
			if len(body.(map[string]any)) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "Provide at least one proposal field to update.")
			}
		case "nusii_proposals.archive_proposal":
			method, path = http.MethodPut, "proposals/"+id+"/archive"
		case "nusii_proposals.send_proposal":
			if _, hasEmail := input["email"]; !hasEmail {
				if recipients, ok := input["recipients"].([]any); !ok || len(recipients) == 0 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Provide email or at least one recipient.")
				}
			}
			method, path = http.MethodPut, "proposals/"+id+"/send_proposal"
			body = nusiiProposalsPick(input, nusiiProposalsSendFields)
		}
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		return nil, nusiiProposalsError(raw, status, secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if _, ok := value.(string); ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Nusii returned invalid JSON."), secret)
	}
	return value, nil
}

func nusiiProposalsPagedQuery(input map[string]any, query url.Values) error {
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil || ok && page < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "page must be at least 1.")
	} else if ok {
		query.Set("page", nusiiIntToString(page))
	}
	if per, ok, err := providers.ProviderOptionalInt(input, "per"); err != nil || ok && per < 1 {
		return contract.Errorf(contract.ErrInvalidInput, "per must be at least 1.")
	} else if ok {
		query.Set("per", nusiiIntToString(per))
	}
	return nil
}

func nusiiProposalsResourceID(input map[string]any) (string, error) {
	switch value := input["id"].(type) {
	case string:
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return providers.JSEncode(trimmed), nil
		}
	case float64:
		return nusiiIntToString(int(value)), nil
	case int:
		return nusiiIntToString(value), nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "id is required.")
}

func nusiiProposalsPick(input map[string]any, fields []string) map[string]any {
	body := make(map[string]any, len(fields))
	for _, field := range fields {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	return body
}

func nusiiProposalsRequireStrings(input map[string]any, fields ...string) error {
	for _, field := range fields {
		if _, err := providers.ProviderInputString(input, field); err != nil {
			return err
		}
	}
	return nil
}

func nusiiIntToString(value int) string {
	return strconv.Itoa(value)
}

func nusiiProposalsError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Nusii request failed with status " + nusiiIntToString(status) + "."
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderRedactError(&contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}, secret)
	}
	if status >= http.StatusBadRequest && status < http.StatusInternalServerError {
		return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
}
