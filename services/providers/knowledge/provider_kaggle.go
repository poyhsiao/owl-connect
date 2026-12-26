package knowledge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const kaggleDefaultBaseURL = "https://www.kaggle.com/api/v1"

type kaggleActionSpec struct {
	path    string
	listKey string
	query   []string
	enums   map[string][]string
}

var kaggleActions = map[string]kaggleActionSpec{
	"list_competitions": {
		path: "/competitions/list", listKey: "competitions",
		query: []string{"group", "category", "sortBy", "page", "pageSize", "pageToken", "search"},
		enums: map[string][]string{
			"group":    {"general", "entered", "inClass"},
			"category": {"all", "featured", "research", "recruitment", "gettingStarted", "masters", "playground"},
			"sortBy":   {"grouped", "prize", "earliestDeadline", "latestDeadline", "numberOfTeams", "recentlyCreated"},
		},
	},
	"list_datasets": {
		path: "/datasets/list", listKey: "datasets",
		query: []string{"sortBy", "filetype", "license", "tag_ids", "search", "mine", "user", "page", "maxSize", "minSize"},
		enums: map[string][]string{
			"sortBy":   {"hottest", "votes", "updated", "active", "published"},
			"filetype": {"all", "csv", "sqlite", "json", "bigQuery", "parquet"},
			"license":  {"all", "cc", "gpl", "odb", "other"},
		},
	},
	"list_kernels": {
		path: "/kernels/list", listKey: "kernels",
		query: []string{"mine", "page", "pageSize", "search", "parent", "competition", "dataset", "user",
			"language", "kernelType", "outputType", "sortBy"},
		enums: map[string][]string{
			"language":   {"all", "python", "r", "sqlite", "julia"},
			"kernelType": {"all", "script", "notebook"},
			"outputType": {"all", "visualizations", "data"},
			"sortBy":     {"hotness", "commentCount", "dateCreated", "dateRun", "relevance", "scoreAscending", "scoreDescending", "viewCount", "voteCount"},
		},
	},
	"list_models": {
		path: "/models/list", listKey: "models",
		query: []string{"owner", "sortBy", "search", "pageSize", "pageToken"},
		enums: map[string][]string{
			"sortBy": {"hotness", "downloadCount", "voteCount", "notebookCount", "createTime"},
		},
	},
}

// KaggleExecutor implements the Kaggle legacy API list actions.
type KaggleExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewKaggleExecutor() *KaggleExecutor {
	return &KaggleExecutor{Client: http.DefaultClient, BaseURL: kaggleDefaultBaseURL}
}

func (e *KaggleExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return kaggleDefaultBaseURL
	}
	return strings.TrimRight(e.BaseURL, "/")
}

func (e *KaggleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey   string `json:"apiKey"`
		Username string `json:"username"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kaggle Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kaggle Connection credential must be JSON with an apiKey and username.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	username := strings.ToLower(strings.TrimSpace(credential.Username))
	if apiKey == "" || username == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Kaggle Connection credential needs an apiKey and username.")
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+apiKey))

	action := strings.TrimPrefix(req.ActionID, "kaggle.")
	spec, ok := kaggleActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query := url.Values{}
	for field, allowed := range spec.enums {
		if value, ok := req.Input[field].(string); ok && value != "" {
			found := false
			for _, candidate := range allowed {
				if value == candidate {
					found = true
					break
				}
			}
			if !found {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be one of %s.", field, strings.Join(allowed, ", "))
			}
		}
	}
	for _, field := range spec.query {
		if value, ok := req.Input[field]; ok && value != nil {
			if field == "tag_ids" {
				if items, ok := value.([]any); ok {
					parts := make([]string, 0, len(items))
					for _, item := range items {
						parts = append(parts, providers.ProviderStringValue(item))
					}
					query.Set(field, strings.Join(parts, ","))
					continue
				}
			}
			query.Set(field, kaggleStringValue(value))
		}
	}
	target := e.baseURL() + spec.path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	client := e.Client
	if client == nil {
		client = http.DefaultClient
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{"Authorization": authorization},
	})
	if err != nil {
		return nil, kaggleRedact(err, apiKey, authorization)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, kaggleRedact(err, apiKey, authorization)
	}
	record, _ := payload.(map[string]any)
	embedded, _, _ := providers.ProviderOptionalInt(record, "code")
	if status < 200 || status >= 300 || embedded >= 400 {
		return nil, kaggleRedact(providers.ProviderStatusError(status, kaggleErrorMessage(payload)), apiKey, authorization)
	}
	var items []any
	if array, ok := payload.([]any); ok {
		items = array
	} else if array, ok := record[spec.listKey].([]any); ok {
		items = array
	} else {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Kaggle response missing %s list.", spec.listKey)
	}
	out := map[string]any{spec.listKey: items}
	if record != nil {
		if token, ok := record["nextPageToken"].(string); ok {
			out["nextPageToken"] = token
		} else if token, ok := record["next_page_token"].(string); ok {
			out["nextPageToken"] = token
		}
	}
	return out, nil
}

func kaggleStringValue(value any) string {
	switch typed := value.(type) {
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return providers.ProviderStringValue(value)
	}
}

func kaggleErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ""
}

func kaggleRedact(err error, secrets ...string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}
	return err
}
