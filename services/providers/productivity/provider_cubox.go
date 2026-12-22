package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cuboxAPIHost = "cubox.pro"

var cuboxSavePath = regexp.MustCompile(`^/c/api/save/[^/]+/?$`)

type cuboxCredential struct {
	APIURL string `json:"apiUrl"`
}

// cuboxExecutor implements the Cubox save action.
type cuboxExecutor struct {
	client              *http.Client
	AllowPrivateNetwork bool
}

func NewCuboxExecutor() *cuboxExecutor {
	return &cuboxExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *cuboxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiURL, err := readCuboxCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "cubox.save_url":
		contentURL, err := e.publicURL(req.Input["url"])
		if err != nil {
			return nil, err
		}
		body := map[string]any{"type": "url", "content": contentURL}
		for field, name := range map[string]string{"title": "title", "description": "description", "folder": "folder"} {
			if text, ok := req.Input[field].(string); ok {
				body[name] = text
			}
		}
		if tags, ok := req.Input["tags"].([]any); ok {
			normalized := make([]any, 0, len(tags))
			for _, tag := range tags {
				if text, ok := tag.(string); ok {
					normalized = append(normalized, text)
				}
			}
			body["tags"] = normalized
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodPost,
			URL:     apiURL,
			Body:    body,
			Headers: map[string]string{"accept": "application/json"},
		})
		if err != nil {
			return nil, err
		}
		var payload map[string]any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &payload); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Cubox returned an invalid JSON response.")
			}
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderStatusError(status, "Cubox request failed with HTTP "+strconv.Itoa(status)+".")
		}
		if code, ok := payload["code"].(float64); !ok || code != 200 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cubox did not accept the page.")
		}
		return map[string]any{"queued": true}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cuboxExecutor) save(ctx context.Context, apiURL string, body map[string]any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     apiURL,
		Body:    body,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cubox returned an invalid JSON response.")
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, "Cubox request failed with HTTP "+strconv.Itoa(status)+".")
	}
	if code, ok := payload["code"].(float64); !ok || code != 200 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Cubox did not accept the page.")
	}

	return map[string]any{"queued": true}, nil
}

func readCuboxCredential(credentials string) (string, error) {
	if strings.TrimSpace(credentials) == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Cubox Connection credential is required.")
	}
	var credential cuboxCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Cubox Connection credential must be a JSON object.")
	}

	return normalizeCuboxAPIURL(credential.APIURL)
}

// normalizeCuboxAPIURL accepts only the personal API Extension save URL on
// cubox.pro.
func normalizeCuboxAPIURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl is required")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl must be an absolute URL")
	}
	if parsed.Scheme != "https" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl must use https")
	}
	if parsed.Hostname() != cuboxAPIHost || parsed.Port() != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl must use https://cubox.pro")
	}
	if parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl must not include URL credentials")
	}
	if !cuboxSavePath.MatchString(parsed.Path) || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "apiUrl must be a Cubox API Extension save URL")
	}

	return parsed.String(), nil
}

// publicURL validates the page URL before saving it, blocking private targets.
func (e *cuboxExecutor) publicURL(value any) (string, error) {
	text, ok := value.(string)
	text = strings.TrimSpace(text)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "url is required")
	}
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "url must be an absolute http(s) URL")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "url must not target a private address")
		}
	}

	return parsed.String(), nil
}
