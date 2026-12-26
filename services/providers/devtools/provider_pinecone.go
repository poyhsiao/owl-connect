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

const (
	pineconeDefaultBaseURL = "https://api.pinecone.io"
	pineconeAPIVersion     = "2026-04"
)

type pineconeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPineconeExecutor() *pineconeExecutor {
	return &pineconeExecutor{client: http.DefaultClient, baseURL: pineconeDefaultBaseURL}
}

func (e *pineconeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pinecone", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pinecone Connection credential needs an apiKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var base, path, method string
	var query url.Values
	var body map[string]any
	switch req.ActionID {
	case "pinecone.list_indexes":
		base, path, method = e.baseURL, "/indexes", http.MethodGet
	case "pinecone.describe_index":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		base, path, method = e.baseURL, "/indexes/"+url.PathEscape(name), http.MethodGet
	case "pinecone.create_index":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		cloud, err := providers.ProviderInputString(input, "cloud")
		if err != nil {
			return nil, err
		}
		region, err := providers.ProviderInputString(input, "region")
		if err != nil {
			return nil, err
		}
		body = map[string]any{
			"name": name,
			"spec": map[string]any{"serverless": map[string]any{"cloud": cloud, "region": region}},
		}
		pineconeSetNumber(body, "dimension", input)
		pineconeSetString(body, "metric", input, "metric")
		pineconeSetString(body, "vector_type", input, "vectorType")
		pineconeSetString(body, "deletion_protection", input, "deletionProtection")
		if tags, ok, err := providers.ProviderObject(input, "tags"); err != nil {
			return nil, err
		} else if ok {
			body["tags"] = tags
		}
		base, path, method = e.baseURL, "/indexes", http.MethodPost
	case "pinecone.configure_index":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body = map[string]any{}
		pineconeSetString(body, "deletion_protection", input, "deletionProtection")
		if tags, ok, err := providers.ProviderObject(input, "tags"); err != nil {
			return nil, err
		} else if ok {
			body["tags"] = tags
		}
		if readCapacity, ok, err := providers.ProviderObject(input, "readCapacity"); err != nil {
			return nil, err
		} else if ok {
			body["spec"] = map[string]any{"serverless": map[string]any{"read_capacity": readCapacity}}
		}
		base, path, method = e.baseURL, "/indexes/"+url.PathEscape(name), http.MethodPatch
	case "pinecone.delete_index":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		base, path, method = e.baseURL, "/indexes/"+url.PathEscape(name), http.MethodDelete
	case "pinecone.get_index_stats":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		path, method, body = "/describe_index_stats", http.MethodPost, map[string]any{}
		if filter, ok, err := providers.ProviderObject(input, "filter"); err != nil {
			return nil, err
		} else if ok {
			body["filter"] = filter
		}
	case "pinecone.upsert_vectors":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		vectors, ok := input["vectors"].([]any)
		if !ok || len(vectors) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "vectors must be a non-empty array.")
		}
		path, method, body = "/vectors/upsert", http.MethodPost, map[string]any{"vectors": vectors}
		pineconeSetString(body, "namespace", input, "namespace")
	case "pinecone.query_vectors":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		if _, hasValues := input["values"]; !hasValues {
			if _, hasSparse := input["sparseValues"]; !hasSparse {
				if id := providers.ProviderOptionalString(input, "id"); id == "" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "query_vectors requires values, sparseValues, or id.")
				}
			}
		}
		topK, _, err := providers.ProviderOptionalNumber(input, "topK")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"topK": topK}
		if values, ok := input["values"]; ok {
			body["vector"] = values
		}
		if sparse, ok := input["sparseValues"]; ok {
			body["sparseVector"] = sparse
		}
		pineconeSetString(body, "id", input, "id")
		pineconeSetString(body, "namespace", input, "namespace")
		if filter, ok, err := providers.ProviderObject(input, "filter"); err != nil {
			return nil, err
		} else if ok {
			body["filter"] = filter
		}
		pineconeSetBool(body, "includeValues", input)
		pineconeSetBool(body, "includeMetadata", input)
		path, method = "/query", http.MethodPost
	case "pinecone.fetch_vectors":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		ids, ok := input["ids"].([]any)
		if !ok || len(ids) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be a non-empty array.")
		}
		names := make([]string, 0, len(ids))
		for _, item := range ids {
			name, ok := item.(string)
			if !ok || name == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "ids must contain non-empty strings.")
			}
			names = append(names, name)
		}
		query = url.Values{}
		for _, name := range names {
			query.Add("ids", name)
		}
		if ns := providers.ProviderOptionalString(input, "namespace"); ns != "" {
			query.Set("namespace", ns)
		}
		path, method = "/vectors/fetch", http.MethodGet
	case "pinecone.list_vector_ids":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		query = url.Values{}
		for _, field := range []string{"namespace", "prefix", "paginationToken"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				query.Set(field, value)
			}
		}
		if limit, ok, err := providers.ProviderOptionalNumber(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", providers.ProviderStringValue(limit))
		}
		path, method = "/vectors/list", http.MethodGet
	case "pinecone.delete_vectors":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		_, hasIDs := input["ids"]
		_, hasFilter := input["filter"]
		deleteAll, _, err := providers.ProviderOptionalBool(input, "deleteAll")
		if err != nil {
			return nil, err
		}
		if !hasIDs && !hasFilter && !deleteAll {
			return nil, contract.Errorf(contract.ErrInvalidInput, "delete_vectors requires ids, filter, or deleteAll.")
		}
		body = map[string]any{}
		if hasIDs {
			body["ids"] = input["ids"]
		}
		if filter, ok, err := providers.ProviderObject(input, "filter"); err != nil {
			return nil, err
		} else if ok {
			body["filter"] = filter
		}
		pineconeSetBool(body, "deleteAll", input)
		pineconeSetString(body, "namespace", input, "namespace")
		path, method = "/vectors/delete", http.MethodPost
	case "pinecone.update_vector":
		base, err = pineconeIndexHost(input)
		if err != nil {
			return nil, err
		}
		if providers.ProviderOptionalString(input, "id") == "" {
			if _, ok, err := providers.ProviderObject(input, "filter"); err != nil || !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "update_vector requires id or filter.")
			}
		}
		body = map[string]any{}
		pineconeSetString(body, "id", input, "id")
		pineconeSetString(body, "namespace", input, "namespace")
		pineconeSetBool(body, "dryRun", input)
		if _, ok := input["values"]; ok {
			body["values"] = input["values"]
		}
		if _, ok := input["sparseValues"]; ok {
			body["sparseValues"] = input["sparseValues"]
		}
		if meta, ok, err := providers.ProviderObject(input, "setMetadata"); err != nil {
			return nil, err
		} else if ok {
			body["setMetadata"] = meta
		}
		if filter, ok, err := providers.ProviderObject(input, "filter"); err != nil {
			return nil, err
		} else if ok {
			body["filter"] = filter
		}
		path, method = "/vectors/update", http.MethodPost
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	headers := map[string]string{
		"accept":                 "application/json",
		"api-key":                secret,
		"x-pinecone-api-version": pineconeAPIVersion,
	}
	var rawBody string
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Pinecone request body is invalid.")
		}
		rawBody = string(encoded)
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(base, "/"), "/"+strings.TrimPrefix(path, "/"), query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Pinecone")
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinecone returned invalid JSON.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinecone response must be a JSON object.")
	}
	switch req.ActionID {
	case "pinecone.list_indexes":
		indexes, _ := record["indexes"].([]any)
		return map[string]any{"indexes": pineconeArrayOrEmpty(indexes)}, nil
	case "pinecone.describe_index", "pinecone.create_index", "pinecone.configure_index":
		return map[string]any{"index": record}, nil
	case "pinecone.delete_index":
		return map[string]any{"accepted": true}, nil
	case "pinecone.get_index_stats":
		return map[string]any{"stats": record}, nil
	case "pinecone.upsert_vectors":
		count, _ := record["upsertedCount"].(float64)
		return map[string]any{"upsertedCount": count, "raw": record}, nil
	case "pinecone.query_vectors":
		matches, _ := record["matches"].([]any)
		return map[string]any{
			"matches":   pineconeArrayOrEmpty(matches),
			"namespace": providers.ProviderNullableString(record["namespace"]),
			"usage":     providers.ProviderNullableObject(record["usage"]),
			"raw":       record,
		}, nil
	case "pinecone.fetch_vectors":
		return map[string]any{
			"vectors":   providers.ProviderNullableObject(record["vectors"]),
			"namespace": providers.ProviderNullableString(record["namespace"]),
			"usage":     providers.ProviderNullableObject(record["usage"]),
			"raw":       record,
		}, nil
	case "pinecone.list_vector_ids":
		vectors, _ := record["vectors"].([]any)
		return map[string]any{
			"vectors":    pineconeArrayOrEmpty(vectors),
			"pagination": providers.ProviderNullableObject(record["pagination"]),
			"raw":        record,
		}, nil
	case "pinecone.update_vector":
		matched, ok := record["matchedRecords"].(float64)
		var value any
		if ok {
			value = matched
		}
		return map[string]any{"matchedRecords": value, "raw": record}, nil
	default:
		return map[string]any{"raw": record}, nil
	}
}

func pineconeArrayOrEmpty(items []any) []any {
	if items == nil {
		return []any{}
	}
	return items
}

func pineconeSetString(body map[string]any, key string, input map[string]any, field string) {
	if value := providers.ProviderOptionalString(input, field); value != "" {
		body[key] = value
	}
}

func pineconeSetNumber(body map[string]any, key string, input map[string]any) {
	if value, ok, err := providers.ProviderOptionalNumber(input, key); err == nil && ok {
		body[key] = value
	}
}

func pineconeSetBool(body map[string]any, key string, input map[string]any) {
	if value, ok, err := providers.ProviderOptionalBool(input, key); err == nil && ok {
		body[key] = value
	}
}

func pineconeIndexHost(input map[string]any) (string, error) {
	raw, err := providers.ProviderInputString(input, "indexHost")
	if err != nil {
		return "", err
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "indexHost must be a valid absolute URL without credentials.")
	}
	if parsed.Scheme != "https" && !(parsed.Scheme == "http" && (parsed.Hostname() == "127.0.0.1" || parsed.Hostname() == "localhost")) {
		return "", contract.Errorf(contract.ErrInvalidInput, "indexHost must use https.")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return strings.TrimRight(parsed.String(), "/"), nil
}
