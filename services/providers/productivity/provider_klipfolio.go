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

const klipfolioBaseURL = "https://api.klipfolio.com/api/1.0"

type klipfolioAsset struct {
	path      string
	listKey   string
	singleKey string
	output    string
}

var klipfolioAssets = map[string]klipfolioAsset{
	"klipfolio.list_clients":      {path: "/clients", listKey: "clients", output: "clients"},
	"klipfolio.get_client":        {path: "/clients", singleKey: "client", output: "client"},
	"klipfolio.list_dashboards":   {path: "/dashboards", listKey: "dashboards", output: "dashboards"},
	"klipfolio.get_dashboard":     {path: "/dashboards", singleKey: "dashboard", output: "dashboard"},
	"klipfolio.list_klips":        {path: "/klips", listKey: "klips", output: "klips"},
	"klipfolio.get_klip":          {path: "/klips", singleKey: "klip", output: "klip"},
	"klipfolio.list_data_sources": {path: "/datasources", listKey: "datasources", output: "data_sources"},
	"klipfolio.get_data_source":   {path: "/datasources", singleKey: "datasource", output: "data_source"},
}

// klipfolioExecutor implements the Klipfolio v1 asset read actions.
type klipfolioExecutor struct {
	client  *http.Client
	baseURL string
}

func NewKlipfolioExecutor() *klipfolioExecutor {
	return &klipfolioExecutor{client: http.DefaultClient, baseURL: klipfolioBaseURL}
}

func (e *klipfolioExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	asset, ok := klipfolioAssets[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Klipfolio", providers.APIKeyHeader("kf-api-key", ""))
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + asset.path
	query := url.Values{}
	if asset.listKey != "" {
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			if offset < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
			}
			query.Set("offset", strconv.Itoa(offset))
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
	} else {
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		if id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "id must not be a dot path segment.")
		}
		target += "/" + providers.JSEncode(id)
	}
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "Accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, klipfolioStatusError(raw, status, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Klipfolio response was not an object.")
	}
	if status < 200 || status >= 300 {
		return nil, klipfolioStatusError(raw, status, secret)
	}

	if asset.listKey != "" {
		items := klipfolioListItems(object, asset.path)
		assets := make([]any, 0, len(items))
		for _, item := range items {
			assets = append(assets, klipfolioNormalizeAsset(item))
		}
		return map[string]any{asset.output: assets, "raw": object}, nil
	}

	candidate := object[asset.singleKey]
	if candidate == nil {
		candidate = object["data"]
	}
	record, ok := candidate.(map[string]any)
	if !ok {
		record = object
	}

	return map[string]any{asset.output: klipfolioNormalizeAsset(record), "raw": object}, nil
}

func klipfolioListItems(object map[string]any, path string) []any {
	assetKey := strings.TrimPrefix(path, "/")
	for _, key := range []string{assetKey, "data", "results", "items"} {
		if items, ok := object[key].([]any); ok {
			return items
		}
	}

	return []any{}
}

func klipfolioNormalizeAsset(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	out := make(map[string]any, len(record))
	for k, v := range record {
		out[k] = v
	}
	id := klipfolioScalarString(record["id"])
	if id == "" {
		id = klipfolioScalarString(record["_id"])
	}
	out["id"] = id
	out["name"] = klipfolioNonEmptyString(record["name"], record["title"])
	out["description"] = klipfolioNonEmptyString(record["description"])

	return out
}

func klipfolioScalarString(value any) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	if num, ok := value.(float64); ok {
		return strconv.FormatFloat(num, 'f', -1, 64)
	}

	return ""
}

func klipfolioNonEmptyString(values ...any) string {
	for _, value := range values {
		if text, ok := value.(string); ok && text != "" {
			return text
		}
	}

	return ""
}

func klipfolioStatusError(raw []byte, status int, secret string) error {
	message := ""
	if value, err := providers.ProviderJSONValue(raw); err == nil {
		if object, ok := value.(map[string]any); ok {
			for _, field := range []string{"message", "error", "error_description"} {
				if text, _ := object[field].(string); text != "" {
					message = text
					break
				}
			}
			if message == "" {
				if errors, ok := object["errors"].([]any); ok && len(errors) > 0 {
					switch first := errors[0].(type) {
					case string:
						message = first
					case map[string]any:
						message = klipfolioNonEmptyString(first["message"], first["detail"])
					}
				}
			}
		}
	}
	if message == "" {
		message = "Klipfolio request failed with HTTP " + strconv.Itoa(status)
	}

	return providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
}
