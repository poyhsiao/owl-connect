package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const agilityBaseURL = "https://api.aglty.io"

type agilityExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAgilityExecutor() *agilityExecutor {
	return &agilityExecutor{client: http.DefaultClient, baseURL: agilityBaseURL}
}

func (e *agilityExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Agility CMS", providers.APIKeyHeader("APIKey", ""))
	if err != nil {
		return nil, err
	}

	guid, err := providers.ProviderInputString(req.Input, "guid")
	if err != nil {
		return nil, err
	}
	apiType, err := agilityAPIType(req.Input)
	if err != nil {
		return nil, err
	}
	prefix := "/" + url.PathEscape(guid) + "/" + url.PathEscape(apiType)
	query := url.Values{}
	path := ""

	switch req.ActionID {
	case "agility.list_content_models":
		path = prefix + "/contentmodels"
		if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "lastModifiedDate")); value != "" {
			query.Set("lastModifiedDate", value)
		}
	case "agility.get_content_list":
		locale, err := providers.ProviderInputString(req.Input, "locale")
		if err != nil {
			return nil, err
		}
		referenceName, err := providers.ProviderInputString(req.Input, "referenceName")
		if err != nil {
			return nil, err
		}
		path = prefix + "/" + url.PathEscape(locale) + "/list/" + url.PathEscape(referenceName)
		if err := agilitySetContentLinkDepth(query, req.Input); err != nil {
			return nil, err
		}
		agilitySetBool(query, "ExpandAllContentLinks", req.Input["expandAllContentLinks"])
		agilitySetString(query, "Fields", req.Input["fields"])
		if take, ok, err := providers.ProviderOptionalInt(req.Input, "take"); err != nil {
			return nil, err
		} else if ok {
			if take < 1 || take > 250 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "take must be between 1 and 250.")
			}
			query.Set("Take", strconv.Itoa(take))
		}
		if skip, ok, err := providers.ProviderOptionalInt(req.Input, "skip"); err != nil {
			return nil, err
		} else if ok {
			if skip < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "skip must be a non-negative integer.")
			}
			query.Set("Skip", strconv.Itoa(skip))
		}
		agilitySetString(query, "Filter", req.Input["filter"])
		agilitySetString(query, "Sort", req.Input["sort"])
		agilitySetString(query, "Direction", req.Input["direction"])
	case "agility.get_content_item", "agility.get_page":
		locale, err := providers.ProviderInputString(req.Input, "locale")
		if err != nil {
			return nil, err
		}
		id, err := agilityInputID(req.Input)
		if err != nil {
			return nil, err
		}
		segment := "item"
		if req.ActionID == "agility.get_page" {
			segment = "page"
		}
		path = prefix + "/" + url.PathEscape(locale) + "/" + segment + "/" + strconv.Itoa(id)
		if err := agilitySetContentLinkDepth(query, req.Input); err != nil {
			return nil, err
		}
		agilitySetBool(query, "expandAllContentLinks", req.Input["expandAllContentLinks"])
	case "agility.get_flat_sitemap", "agility.get_nested_sitemap":
		locale, err := providers.ProviderInputString(req.Input, "locale")
		if err != nil {
			return nil, err
		}
		channelName, err := providers.ProviderInputString(req.Input, "channelName")
		if err != nil {
			return nil, err
		}
		segment := "flat"
		if req.ActionID == "agility.get_nested_sitemap" {
			segment = "nested"
		}
		path = prefix + "/" + url.PathEscape(locale) + "/sitemap/" + segment + "/" + url.PathEscape(channelName)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := e.request(ctx, auth, secret, path, query, false)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "agility.list_content_models":
		models, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agility CMS returned invalid content models")
		}
		return map[string]any{"models": models, "raw": payload}, nil
	case "agility.get_content_list":
		return map[string]any{"list": payload, "raw": payload}, nil
	case "agility.get_content_item":
		return map[string]any{"item": payload, "raw": payload}, nil
	case "agility.get_page":
		return map[string]any{"page": payload, "raw": payload}, nil
	case "agility.get_flat_sitemap":
		sitemap, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agility CMS returned invalid flat sitemap")
		}
		return map[string]any{"sitemap": sitemap, "raw": payload}, nil
	default:
		sitemap, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agility CMS returned invalid nested sitemap")
		}
		return map[string]any{"sitemap": sitemap, "raw": payload}, nil
	}
}

// QueryIdentity checks the key against content models when the optional guid
// extra field is present. Without a guid there is nothing to verify.
func (e *agilityExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Agility CMS", providers.APIKeyHeader("APIKey", ""))
	if err != nil {
		return "", err
	}
	var extra struct {
		Guid string `json:"guid"`
	}
	_ = json.Unmarshal([]byte(credential), &extra)
	guid := strings.TrimSpace(extra.Guid)
	if guid == "" {
		return "", nil
	}
	payload, err := e.request(ctx, auth, secret, "/"+url.PathEscape(guid)+"/fetch/contentmodels", nil, true)
	if err != nil {
		return "", err
	}
	if _, ok := payload.([]any); !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Agility CMS returned invalid content models")
	}

	return guid, nil
}

func (e *agilityExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, query url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Agility CMS returned invalid JSON")
		}
	}
	if status < 200 || status >= 300 {
		message := agilityErrorMessage(payload)
		if message == "" {
			message = "Agility CMS request failed with " + strconv.Itoa(status)
		}
		message = providers.ProviderRedactKey(message, secret)
		switch {
		case status == http.StatusTooManyRequests:
			return nil, providers.ProviderStatusError(status, message)
		case validate && (status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusNotFound):
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		case status == http.StatusUnauthorized || status == http.StatusForbidden:
			return nil, providers.ProviderStatusError(status, message)
		case status >= 400 && status < 500:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		default:
			return nil, providers.ProviderStatusError(status, message)
		}
	}

	return payload, nil
}

func agilityAPIType(input map[string]any) (string, error) {
	apiType, err := providers.ProviderInputString(input, "apiType")
	if err != nil {
		return "", err
	}
	if apiType != "fetch" && apiType != "preview" {
		return "", contract.Errorf(contract.ErrInvalidInput, "apiType must be fetch or preview.")
	}

	return apiType, nil
}

func agilityInputID(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "id")
	if err != nil {
		return 0, err
	}
	if !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "id must be a positive integer.")
	}

	return id, nil
}

func agilitySetContentLinkDepth(query url.Values, input map[string]any) error {
	depth, ok, err := providers.ProviderOptionalInt(input, "contentLinkDepth")
	if err != nil {
		return err
	}
	if !ok {
		return nil
	}
	if depth < 0 || depth > 5 {
		return contract.Errorf(contract.ErrInvalidInput, "contentLinkDepth must be between 0 and 5.")
	}
	query.Set("ContentLinkDepth", strconv.Itoa(depth))

	return nil
}

func agilitySetBool(query url.Values, name string, value any) {
	if typed, ok := value.(bool); ok {
		query.Set(name, strconv.FormatBool(typed))
	}
}

func agilitySetString(query url.Values, name string, value any) {
	if typed, ok := value.(string); ok && typed != "" {
		query.Set(name, typed)
	}
}

func agilityErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"message", "error", "detail", "title"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}

	return ""
}
