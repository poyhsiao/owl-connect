package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const qdrantHostnameSuffix = ".cloud.qdrant.io"

var (
	qdrantUUIDPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	qdrantDistances   = map[string]bool{"Cosine": true, "Euclid": true, "Dot": true, "Manhattan": true}
	qdrantWriteStatus = map[string]bool{"acknowledged": true, "completed": true, "wait_timeout": true}
)

type qdrantCredential struct {
	ClusterURL string `json:"clusterUrl"`
	APIKey     string `json:"apiKey"`
}

// qdrantExecutor implements the Qdrant Cloud collection and point actions,
// the collections identity query, and the Qdrant proxy.
type qdrantExecutor struct {
	client     *http.Client
	hostSuffix string // overridden in tests
}

func NewQdrantExecutor() *qdrantExecutor {
	return &qdrantExecutor{client: http.DefaultClient}
}

func (e *qdrantExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	clusterURL, apiKey, err := e.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "qdrant.list_collections":
		result, err := e.request(ctx, clusterURL, apiKey, "/collections", http.MethodGet, nil, false)
		if err != nil {
			return nil, err
		}
		record, err := qdrantObject(result, "Qdrant collections response")
		if err != nil {
			return nil, err
		}
		collections, _ := record["collections"].([]any)
		if collections == nil {
			collections = []any{}
		}
		return map[string]any{"collections": collections}, nil
	case "qdrant.get_collection":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		result, err := e.request(ctx, clusterURL, apiKey, "/collections/"+url.PathEscape(name), http.MethodGet, nil, false)
		if err != nil {
			return nil, err
		}
		collection, err := qdrantObject(result, "Qdrant collection response")
		return map[string]any{"collection": collection}, err
	case "qdrant.create_collection":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		size, err := qdrantPositiveInteger(req.Input["vectorSize"], "vectorSize")
		if err != nil {
			return nil, err
		}
		distance, err := providers.ProviderInputString(req.Input, "distance")
		if err != nil {
			return nil, err
		}
		if !qdrantDistances[distance] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "distance must be Cosine, Euclid, Dot, or Manhattan.")
		}
		result, err := e.request(ctx, clusterURL, apiKey, "/collections/"+url.PathEscape(name), http.MethodPut,
			map[string]any{"vectors": map[string]any{"size": size, "distance": distance}}, false)
		if err != nil {
			return nil, err
		}
		created, ok := result.(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant returned an invalid create collection result.")
		}
		return map[string]any{"created": created}, nil
	case "qdrant.upsert_points":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		points, err := qdrantPoints(req.Input["points"])
		if err != nil {
			return nil, err
		}
		result, err := e.request(ctx, clusterURL, apiKey, "/collections/"+url.PathEscape(name)+"/points?wait=true", http.MethodPut,
			map[string]any{"points": points}, false)
		if err != nil {
			return nil, err
		}
		record, err := qdrantObject(result, "Qdrant upsert response")
		if err != nil {
			return nil, err
		}
		status, ok := record["status"].(string)
		if !ok || !qdrantWriteStatus[status] {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant returned an invalid write status.")
		}
		return map[string]any{"operationId": qdrantNullableInteger(record["operation_id"], "operation_id"), "status": status}, nil
	case "qdrant.get_point":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		pointID, err := qdrantPointID(req.Input["id"], contract.ErrInvalidInput)
		if err != nil {
			return nil, err
		}
		result, err := e.request(ctx, clusterURL, apiKey,
			"/collections/"+url.PathEscape(name)+"/points/"+url.PathEscape(pointID), http.MethodGet, nil, false)
		if err != nil {
			return nil, err
		}
		point, err := qdrantObject(result, "Qdrant point response")
		if err != nil {
			return nil, err
		}
		if _, err := qdrantPointID(point["id"], contract.ErrProviderRequest); err != nil {
			return nil, err
		}
		return map[string]any{"point": point}, nil
	case "qdrant.query_points":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		vector, err := qdrantVector(req.Input["vector"], "vector")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"query": vector}
		if err := qdrantCommonQueryBody(req.Input, body); err != nil {
			return nil, err
		}
		result, err := e.request(ctx, clusterURL, apiKey, "/collections/"+url.PathEscape(name)+"/points/query", http.MethodPost, body, false)
		if err != nil {
			return nil, err
		}
		record, err := qdrantObject(result, "Qdrant query response")
		if err != nil {
			return nil, err
		}
		points, err := qdrantPointRecords(record["points"], "query")
		if err != nil {
			return nil, err
		}
		return map[string]any{"points": points}, nil
	case "qdrant.scroll_points":
		name, err := qdrantCollectionName(req.Input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if raw, ok := req.Input["offset"]; ok && raw != nil {
			pointID, err := qdrantPointID(raw, contract.ErrInvalidInput)
			if err != nil {
				return nil, err
			}
			body["offset"] = pointID
		}
		if err := qdrantCommonQueryBody(req.Input, body); err != nil {
			return nil, err
		}
		result, err := e.request(ctx, clusterURL, apiKey, "/collections/"+url.PathEscape(name)+"/points/scroll", http.MethodPost, body, false)
		if err != nil {
			return nil, err
		}
		record, err := qdrantObject(result, "Qdrant scroll response")
		if err != nil {
			return nil, err
		}
		points, err := qdrantPointRecords(record["points"], "scroll")
		if err != nil {
			return nil, err
		}
		nextOffset, err := qdrantNullablePointID(record["next_page_offset"])
		if err != nil {
			return nil, err
		}
		return map[string]any{"points": points, "nextOffset": nextOffset, "complete": nextOffset == nil}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity lists collections to prove the cluster URL and API key work.
func (e *qdrantExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	clusterURL, apiKey, err := e.readCredential(credential)
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, clusterURL, apiKey, "/collections", http.MethodGet, nil, true); err != nil {
		return "", err
	}

	return "qdrant:" + clusterURL.Hostname(), nil
}

func (e *qdrantExecutor) readCredential(credentials string) (*url.URL, string, error) {
	if strings.TrimSpace(credentials) == "" {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection credential is required.")
	}
	var credential qdrantCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection credential must be a JSON object.")
	}
	clusterURL, err := e.normalizeClusterURL(credential.ClusterURL)
	if err != nil {
		return nil, "", err
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	if apiKey == "" {
		return nil, "", contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection credential needs apiKey.")
	}

	return clusterURL, apiKey, nil
}

// normalizeClusterURL accepts only an https Qdrant Cloud root URL on port 443
// or 6333, without credentials, path, query, or fragment.
func (e *qdrantExecutor) normalizeClusterURL(value string) (*url.URL, error) {
	suffix := e.hostSuffix
	if suffix == "" {
		suffix = qdrantHostnameSuffix
	}
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection credential needs clusterUrl.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must be an absolute https URL.")
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case parsed.Scheme != "https":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must use https.")
	case parsed.User != nil:
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must not include credentials.")
	case parsed.Port() != "" && parsed.Port() != "6333":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must use port 443 or 6333.")
	case parsed.Path != "" && parsed.Path != "/":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must not include a path.")
	case parsed.RawQuery != "" || parsed.Fragment != "":
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must not include a query or fragment.")
	case !strings.HasSuffix(host, suffix) || host == strings.TrimPrefix(suffix, "."):
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection clusterUrl must use an official cloud.qdrant.io endpoint.")
	}
	parsed.Path = ""

	return parsed, nil
}

// request calls Qdrant and unwraps its {status, result} envelope. validate maps
// a rejected key onto contract.ErrCredentialInvalid for the identity query.
func (e *qdrantExecutor) request(ctx context.Context, clusterURL *url.URL, apiKey, path, method string, body map[string]any, validate bool) (any, error) {
	target := clusterURL.String() + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"api-key": apiKey},
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 {
		message := qdrantErrorMessage(record)
		if message == "" {
			message = fmt.Sprintf("Qdrant request failed with status %d.", status)
		}
		if validate && (status == http.StatusUnauthorized || status == http.StatusForbidden) {
			return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant returned invalid JSON.")
	}
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant response must be an object.")
	}
	if statusRecord, ok := record["status"].(map[string]any); ok {
		if message, ok := statusRecord["error"].(string); ok && message != "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
		}
	}
	if message, ok := record["error"].(string); ok && message != "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	result, ok := record["result"]
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant response is missing result.")
	}

	return result, nil
}

func qdrantErrorMessage(record map[string]any) string {
	if status, ok := record["status"].(map[string]any); ok {
		if message, ok := status["error"].(string); ok && message != "" {
			return message
		}
	}
	for _, field := range []string{"error", "message"} {
		if message, ok := record[field].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func qdrantCollectionName(input map[string]any) (string, error) {
	name := providers.ProviderOptionalString(input, "collectionName")
	if name == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "collectionName is required.")
	}
	if name == "." || name == ".." {
		return "", contract.Errorf(contract.ErrInvalidInput, "collectionName must not be . or ..")
	}

	return name, nil
}

func qdrantVector(value any, fieldName string) ([]any, error) {
	components, ok := value.([]any)
	if !ok || len(components) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty numeric array.", fieldName)
	}
	for _, component := range components {
		if _, ok := component.(float64); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty numeric array.", fieldName)
		}
	}

	return components, nil
}

func qdrantPointID(value any, sentinel *contract.RuntimeError) (string, error) {
	switch typed := value.(type) {
	case string:
		if qdrantUUIDPattern.MatchString(typed) {
			return typed, nil
		}
	case float64:
		if typed >= 0 && typed == float64(int64(typed)) {
			return strconv.FormatFloat(typed, 'f', -1, 64), nil
		}
	}

	return "", contract.Errorf(sentinel, "id must be a non-negative safe integer or UUID.")
}

func qdrantNullablePointID(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	pointID, err := qdrantPointID(value, contract.ErrProviderRequest)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant returned an invalid next_page_offset.")
	}

	return pointID, nil
}

func qdrantPointRecords(value any, operation string) ([]any, error) {
	points, ok := value.([]any)
	if !ok {
		points = []any{}
	}
	for _, point := range points {
		record, _ := point.(map[string]any)
		if _, err := qdrantPointID(record["id"], contract.ErrProviderRequest); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Qdrant returned an invalid %s point ID.", operation)
		}
	}

	return points, nil
}

func qdrantPoints(value any) ([]any, error) {
	points, ok := value.([]any)
	if !ok || len(points) == 0 || len(points) > 1000 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "points must contain between 1 and 1000 points.")
	}
	out := make([]any, 0, len(points))
	for _, point := range points {
		record, ok := point.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each point must be an object.")
		}
		for key := range record {
			if key != "id" && key != "vector" && key != "payload" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "point contains unsupported fields: %s.", key)
			}
		}
		id, err := qdrantPointID(record["id"], contract.ErrInvalidInput)
		if err != nil {
			return nil, err
		}
		vector, err := qdrantVector(record["vector"], "point.vector")
		if err != nil {
			return nil, err
		}
		normalized := map[string]any{"id": id, "vector": vector}
		if payload, ok := record["payload"]; ok {
			if _, ok := payload.(map[string]any); !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "point.payload must be a JSON object.")
			}
			normalized["payload"] = payload
		}
		out = append(out, normalized)
	}

	return out, nil
}

func qdrantCommonQueryBody(input map[string]any, body map[string]any) error {
	if filter, ok := input["filter"].(map[string]any); ok {
		body["filter"] = filter
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
		}
		body["limit"] = limit
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return err
	} else if ok {
		if offset < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "offset must be non-negative.")
		}
		body["offset"] = offset
	}
	if threshold, ok, err := providers.ProviderOptionalNumber(input, "scoreThreshold"); err != nil {
		return err
	} else if ok {
		body["score_threshold"] = threshold
	}
	for field, name := range map[string]string{"withPayload": "with_payload", "withVector": "with_vector"} {
		if value, ok := input[field].(bool); ok {
			body[name] = value
		}
	}

	return nil
}

func qdrantObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func qdrantPositiveInteger(value any, fieldName string) (int, error) {
	number, ok := value.(float64)
	if !ok || number < 1 || number != float64(int(number)) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", fieldName)
	}

	return int(number), nil
}

func qdrantNullableInteger(value any, fieldName string) any {
	if value == nil {
		return nil
	}
	number, ok := value.(float64)
	if !ok || number < 0 || number != float64(int64(number)) {
		return nil
	}

	return int64(number)
}

// qdrantProxy forwards caller requests to the Qdrant cluster with the api-key
// header, reusing the bounded generic proxy.
type qdrantProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewQdrantProxy() *qdrantProxy {
	return &qdrantProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "api-key", apiKey
		},
	}}
}

func (p *qdrantProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	executor := &qdrantExecutor{}
	clusterURL, apiKey, err := executor.readCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": clusterURL.String(), "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Qdrant Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
