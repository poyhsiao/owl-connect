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

type mailwizzExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewMailwizzExecutor() *mailwizzExecutor {
	return &mailwizzExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

type mailwizzCredential struct {
	apiKey  string
	baseURL string
}

func (e *mailwizzExecutor) resolveCredential(credentials string) (mailwizzCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "MailWizz")
	if err != nil {
		return mailwizzCredential{}, err
	}
	var parsed struct {
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mailwizzCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The MailWizz Connection credential must be JSON with an apiKey and baseUrl.")
	}
	baseURL, err := e.normalizeBaseURL(parsed.BaseURL)
	if err != nil {
		return mailwizzCredential{}, err
	}
	if e.baseURL != "" {
		baseURL = e.baseURL
	}

	return mailwizzCredential{apiKey: apiKey, baseURL: baseURL}, nil
}

func (e *mailwizzExecutor) normalizeBaseURL(value string) (string, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MailWizz Connection credential needs baseUrl.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MailWizz Connection baseUrl must be an absolute URL.")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MailWizz Connection baseUrl must not include credentials.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The MailWizz Connection baseUrl must not target a private address.")
		}
	}
	path := strings.TrimRight(parsed.Path, "/")

	return parsed.Scheme + "://" + parsed.Host + path, nil
}

func (e *mailwizzExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := e.resolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"x-api-key": credential.apiKey},
		Method:  http.MethodGet,
	}
	var query url.Values
	switch req.ActionID {
	case "mailwizz.list_lists":
		call.URL = credential.baseURL + "/lists"
		query = mailwizzPagination(req.Input)
	case "mailwizz.get_list":
		listUID, err := providers.ProviderInputString(req.Input, "listUid")
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/lists/" + providers.JSEncode(listUID)
	case "mailwizz.list_subscribers":
		listUID, err := providers.ProviderInputString(req.Input, "listUid")
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/lists/" + providers.JSEncode(listUID) + "/subscribers"
		query = mailwizzPagination(req.Input)
	case "mailwizz.get_subscriber":
		listUID, subscriberUID, err := mailwizzSubscriberPath(req.Input)
		if err != nil {
			return nil, err
		}
		call.URL = credential.baseURL + "/lists/" + providers.JSEncode(listUID) + "/subscribers/" + providers.JSEncode(subscriberUID)
	case "mailwizz.create_or_update_subscriber":
		listUID, err := providers.ProviderInputString(req.Input, "listUid")
		if err != nil {
			return nil, err
		}
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		form := url.Values{"EMAIL": {email}}
		if fields, ok := req.Input["fields"].(map[string]any); ok {
			for key, value := range fields {
				form.Set(key, providers.ProviderQueryString(value))
			}
		}
		call.Method, call.URL, call.Form = http.MethodPost, credential.baseURL+"/lists/"+providers.JSEncode(listUID)+"/subscribers", form
	case "mailwizz.unsubscribe_subscriber":
		listUID, subscriberUID, err := mailwizzSubscriberPath(req.Input)
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodPut, credential.baseURL+"/lists/"+providers.JSEncode(listUID)+"/subscribers/"+providers.JSEncode(subscriberUID)+"/unsubscribe"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "MailWizz", credential.apiKey, false)
	if err != nil {
		return nil, err
	}

	return providers.ProviderJSONValue(raw)
}

func mailwizzPagination(input map[string]any) url.Values {
	query := url.Values{}
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		query.Set("page", providers.ProviderQueryString(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "perPage"); err == nil && ok {
		query.Set("per_page", providers.ProviderQueryString(value))
	}

	return query
}

func mailwizzSubscriberPath(input map[string]any) (string, string, error) {
	listUID, err := providers.ProviderInputString(input, "listUid")
	if err != nil {
		return "", "", err
	}
	subscriberUID, err := providers.ProviderInputString(input, "subscriberUid")
	if err != nil {
		return "", "", err
	}

	return listUID, subscriberUID, nil
}
