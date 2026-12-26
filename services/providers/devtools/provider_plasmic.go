package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const plasmicDefaultBaseURL = "https://data.plasmic.app"

type plasmicExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlasmicExecutor() *plasmicExecutor {
	return &plasmicExecutor{client: http.DefaultClient, baseURL: plasmicDefaultBaseURL}
}

type plasmicCredential struct {
	APIKey   string            `json:"apiKey"`
	CmsID    string            `json:"cmsId"`
	Values   map[string]string `json:"values"`
	Metadata map[string]any    `json:"metadata"`
}

func (e *plasmicExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential plasmicCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Plasmic Connection credential must be JSON with an apiKey.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	cmsID := strings.TrimSpace(credential.CmsID)
	if cmsID == "" {
		cmsID = strings.TrimSpace(credential.Values["cmsId"])
	}
	if cmsID == "" {
		if stored, ok := credential.Metadata["cmsId"].(string); ok {
			cmsID = strings.TrimSpace(stored)
		}
	}
	if apiKey == "" || cmsID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Plasmic Connection credential needs an apiKey and cmsId.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var suffix string
	switch req.ActionID {
	case "plasmic.list_items":
		suffix = "/query"
	case "plasmic.count_items":
		suffix = "/count"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	modelID, err := providers.ProviderInputString(input, "modelId")
	if err != nil {
		return nil, err
	}
	endpoint := "/api/v1/cms/databases/" + url.PathEscape(cmsID) + "/tables/" + url.PathEscape(modelID) + suffix
	query := url.Values{}
	if filter, ok, err := providers.ProviderObject(input, "query"); err != nil {
		return nil, err
	} else if ok {
		encoded, err := json.Marshal(filter)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query must be JSON serializable.")
		}
		query.Set("q", string(encoded))
	}
	if draft, ok, err := providers.ProviderOptionalBool(input, "draft"); err != nil {
		return nil, err
	} else if ok && draft {
		query.Set("draft", "1")
	}
	if locale := providers.ProviderOptionalString(input, "locale"); locale != "" {
		query.Set("locale", locale)
	}
	secret := cmsID + ":" + apiKey
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), endpoint, query),
		Headers: map[string]string{"accept": "application/json", "x-plasmic-api-cms-tokens": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "plasmic request failed"
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			status = http.StatusForbidden
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, "plasmic request failed: "+message), secret, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "invalid JSON returned by plasmic.")
	}
	return payload, nil
}
