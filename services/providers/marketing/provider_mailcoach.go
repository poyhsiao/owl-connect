package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type mailcoachExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMailcoachExecutor() *mailcoachExecutor {
	return &mailcoachExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

type mailcoachCredential struct {
	apiKey  string
	baseURL string
}

func (e *mailcoachExecutor) resolveCredential(credentials string) (mailcoachCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Mailcoach")
	if err != nil {
		return mailcoachCredential{}, err
	}
	var parsed struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mailcoachCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection credential must be JSON with an apiKey and baseUrl.")
	}
	baseURL, err := e.normalizeBaseURL(parsed.BaseURL)
	if err != nil {
		return mailcoachCredential{}, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	return mailcoachCredential{apiKey: apiKey, baseURL: baseURL}, nil
}

func (e *mailcoachExecutor) normalizeBaseURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection credential needs baseUrl.")
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection baseUrl must be an absolute URL.")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection baseUrl must use HTTPS.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection baseUrl must not include credentials, query, or fragment.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Mailcoach Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(path, "/api") {
		path = strings.TrimRight(strings.TrimSuffix(path, "/api"), "/")
	}
	if path == "/" {
		path = ""
	}

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func (e *mailcoachExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": "Bearer " + credential.apiKey},
	}
	var query url.Values
	var noContent bool
	switch req.ActionID {
	case "mailcoach.list_email_lists":
		call.Method, call.URL = http.MethodGet, credential.baseURL+"/api/email-lists"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"search": "filter[search]", "name": "filter[name]", "sort": "sort", "page": "page",
		})
	case "mailcoach.get_email_list":
		uuid, err := providers.ProviderInputString(req.Input, "email_list_uuid")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, credential.baseURL+"/api/email-lists/"+providers.JSEncode(uuid)
	case "mailcoach.create_email_list":
		body, err := mailcoachEmailListBody(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, credential.baseURL+"/api/email-lists", body
	case "mailcoach.update_email_list":
		uuid, err := providers.ProviderInputString(req.Input, "email_list_uuid")
		if err != nil {
			return nil, err
		}
		body, err := mailcoachEmailListBody(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPut, credential.baseURL+"/api/email-lists/"+providers.JSEncode(uuid), body
	case "mailcoach.delete_email_list":
		uuid, err := providers.ProviderInputString(req.Input, "email_list_uuid")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, noContent = http.MethodDelete, credential.baseURL+"/api/email-lists/"+providers.JSEncode(uuid), true
	case "mailcoach.list_subscribers":
		uuid, err := providers.ProviderInputString(req.Input, "email_list_uuid")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, credential.baseURL+"/api/email-lists/"+providers.JSEncode(uuid)+"/subscribers"
		query = mailcoachSubscriberQuery(req.Input)
	case "mailcoach.get_subscriber":
		uuid, err := providers.ProviderInputString(req.Input, "subscriber_uuid")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodGet, credential.baseURL+"/api/subscribers/"+providers.JSEncode(uuid)
	case "mailcoach.subscribe":
		uuid, err := providers.ProviderInputString(req.Input, "email_list_uuid")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body, err := mailcoachNullableFields(req.Input)
		if err != nil {
			return nil, err
		}
		body["email"] = email
		call.Method, call.URL, call.Body = http.MethodPost, credential.baseURL+"/api/email-lists/"+providers.JSEncode(uuid)+"/subscribers", providers.ProviderCompactMap(body)
		if strict, ok, err := providers.ProviderOptionalBool(req.Input, "strict"); err != nil {
			return nil, err
		} else if ok {
			query = url.Values{"strict": {providers.ProviderStringValue(strict)}}
		}
	case "mailcoach.update_subscriber":
		uuid, err := providers.ProviderInputString(req.Input, "subscriber_uuid")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		body, err := mailcoachNullableFields(req.Input)
		if err != nil {
			return nil, err
		}
		body["email"] = email
		if appendTags, ok, err := providers.ProviderOptionalBool(req.Input, "append_tags"); err != nil {
			return nil, err
		} else if ok {
			body["append_tags"] = appendTags
		}
		call.Method, call.URL, call.Body = http.MethodPatch, credential.baseURL+"/api/subscribers/"+providers.JSEncode(uuid), providers.ProviderCompactMap(body)
	case "mailcoach.delete_subscriber", "mailcoach.confirm_subscriber",
		"mailcoach.unsubscribe_subscriber", "mailcoach.resend_subscriber_confirmation":
		uuid, err := providers.ProviderInputString(req.Input, "subscriber_uuid")
		if err != nil {
			return nil, err
		}
		path := credential.baseURL + "/api/subscribers/" + providers.JSEncode(uuid)
		if req.ActionID == "mailcoach.delete_subscriber" {
			call.Method = http.MethodDelete
		} else {
			call.Method = http.MethodPost
			switch req.ActionID {
			case "mailcoach.confirm_subscriber":
				path += "/confirm"
			case "mailcoach.unsubscribe_subscriber":
				path += "/unsubscribe"
			case "mailcoach.resend_subscriber_confirmation":
				path += "/resend-confirmation"
			}
		}
		call.URL, noContent = path, true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailcoach", credential.apiKey, true)
	if err != nil {
		return nil, err
	}
	if noContent {
		return map[string]any{"success": true}, nil
	}

	return providers.ProviderJSONObject(raw, "Mailcoach response")
}

func mailcoachEmailListBody(input map[string]any) (map[string]any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	fromEmail, err := providers.ProviderInputString(input, "default_from_email")
	if err != nil {
		return nil, err
	}
	body := providers.ProviderPickMap(input, "default_from_name", "default_reply_to_email", "default_reply_to_name",
		"campaign_mailer", "automation_mailer", "transactional_mailer", "report_recipients",
		"redirect_after_subscribed", "redirect_after_already_subscribed", "redirect_after_subscription_pending",
		"redirect_after_unsubscribed", "confirmation_mail", "confirmation_mail_subject", "confirmation_mail_content")
	for _, flag := range []string{
		"campaigns_feed_enabled", "report_campaign_sent", "report_campaign_summary",
		"report_email_list_summary", "allow_form_subscriptions", "requires_confirmation",
	} {
		value, ok, err := providers.ProviderOptionalBool(input, flag)
		if err != nil {
			return nil, err
		}
		if ok {
			body[flag] = value
		}
	}
	if tags, exists := input["allowed_form_subscription_tags"]; exists && tags != nil {
		values, err := providers.ProviderStringSlice(tags, "allowed_form_subscription_tags")
		if err != nil {
			return nil, err
		}
		body["allowed_form_subscription_tags"] = values
	}
	body["name"] = name
	body["default_from_email"] = fromEmail

	return providers.ProviderCompactMap(body), nil
}

func mailcoachSubscriberQuery(input map[string]any) url.Values {
	query := url.Values{}
	setOptionalQuery(query, input, map[string]string{
		"email": "filter[email]", "search": "filter[search]", "status": "filter[status]", "sort": "sort", "page": "page",
	})

	return query
}

func mailcoachNullableFields(input map[string]any) (map[string]any, error) {
	body := providers.ProviderPickMap(input, "extra_attributes")
	for _, flag := range []string{"skip_confirmation", "append_tags"} {
		value, ok, err := providers.ProviderOptionalBool(input, flag)
		if err != nil {
			return nil, err
		}
		if ok {
			body[flag] = value
		}
	}
	for _, field := range []string{"first_name", "last_name"} {
		if value, exists := input[field]; exists {
			body[field] = value
		}
	}
	if tags, exists := input["tags"]; exists && tags != nil {
		values, err := providers.ProviderStringSlice(tags, "tags")
		if err != nil {
			return nil, err
		}
		body["tags"] = values
	}

	return body, nil
}
