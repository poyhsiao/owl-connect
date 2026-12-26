package devtools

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

var influxDBCloudAllowedOrigins = []string{
	"https://us-east-1-1.aws.cloud2.influxdata.com",
	"https://eu-central-1-1.aws.cloud2.influxdata.com",
}

// influxDBCloudExecutor implements InfluxDB Cloud bucket, query and write actions.
type influxDBCloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInfluxDBCloudExecutor() *influxDBCloudExecutor {
	return &influxDBCloudExecutor{client: http.DefaultClient}
}

func (e *influxDBCloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "influxdb_cloud.list_buckets", "influxdb_cloud.get_bucket", "influxdb_cloud.query_influxql", "influxdb_cloud.write_line_protocol":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "InfluxDB Cloud", providers.APIKeyHeader("authorization", "Token "))
	if err != nil {
		return nil, err
	}
	base, err := influxDBCloudResolveBaseURL(req.Credentials)
	if err != nil {
		return nil, err
	}
	if e.baseURL != "" {
		base = e.baseURL
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var rawBody string
	input := req.Input
	switch req.ActionID {
	case "influxdb_cloud.list_buckets":
		path = "/api/v2/buckets"
		for _, field := range []string{"after", "name", "id"} {
			if text := providers.ProviderOptionalString(input, field); text != "" {
				query.Set(field, text)
			}
		}
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 || limit > 100 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 100.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
			return nil, err
		} else if ok {
			if offset < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be at least 0.")
			}
			query.Set("offset", strconv.Itoa(offset))
		}
	case "influxdb_cloud.get_bucket":
		id, err := providers.ProviderInputString(input, "bucketId")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/buckets/" + providers.JSEncode(id)
	case "influxdb_cloud.query_influxql":
		database, err := providers.ProviderInputString(input, "database")
		if err != nil {
			return nil, err
		}
		statement, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		path = "/query"
		query.Set("db", database)
		query.Set("q", statement)
		for _, field := range []string{"retentionPolicy", "epoch"} {
			text := providers.ProviderOptionalString(input, field)
			if field == "epoch" {
				switch text {
				case "", "ns", "us", "ms", "s", "m", "h":
				default:
					return nil, contract.Errorf(contract.ErrInvalidInput, "epoch is not valid.")
				}
			}
			if text != "" {
				key := field
				if field == "retentionPolicy" {
					key = "rp"
				}
				query.Set(key, text)
			}
		}
	case "influxdb_cloud.write_line_protocol":
		database, err := providers.ProviderInputString(input, "database")
		if err != nil {
			return nil, err
		}
		line, err := providers.ProviderInputString(input, "lineProtocol")
		if err != nil {
			return nil, err
		}
		method, path, rawBody = http.MethodPost, "/write", line
		query.Set("db", database)
		if rp := providers.ProviderOptionalString(input, "retentionPolicy"); rp != "" {
			query.Set("rp", rp)
		}
		if precision := providers.ProviderOptionalString(input, "precision"); precision != "" {
			switch precision {
			case "ns", "us", "ms", "s":
			default:
				return nil, contract.Errorf(contract.ErrInvalidInput, "precision must be ns, us, ms or s.")
			}
			query.Set("precision", precision)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + strings.ReplaceAll(query.Encode(), "%2A", "*")
	}
	headers := map[string]string{"authorization": auth.HeaderValue}
	if rawBody != "" {
		headers["content-type"] = "text/plain; charset=utf-8"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		RawBody: rawBody,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := influxDBCloudPayload(raw)
	if req.ActionID == "influxdb_cloud.write_line_protocol" {
		switch status {
		case http.StatusNoContent:
			return map[string]any{"written": true, "partial": false, "rejected": nil}, nil
		case http.StatusCreated:
			rejected, ok := payload.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "InfluxDB Cloud partial write response must be an object.")
			}
			return map[string]any{"written": true, "partial": true, "rejected": rejected}, nil
		}
	}
	if status < 200 || status >= 300 {
		mapped := status
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			mapped = http.StatusBadRequest
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, influxDBCloudMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "InfluxDB Cloud response must be a JSON object.")
	}
	switch req.ActionID {
	case "influxdb_cloud.list_buckets":
		buckets, ok := record["buckets"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "InfluxDB Cloud response is missing a valid buckets array.")
		}
		links, _ := record["links"].(map[string]any)
		if links == nil {
			links = map[string]any{}
		}
		return map[string]any{"buckets": buckets, "links": links}, nil
	case "influxdb_cloud.get_bucket":
		return map[string]any{"bucket": record}, nil
	default:
		results, ok := record["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "InfluxDB Cloud response is missing a valid results array.")
		}
		return map[string]any{"results": results}, nil
	}
}

func influxDBCloudResolveBaseURL(credentials string) (string, error) {
	var credential struct {
		APIBaseURL string `json:"apiBaseUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "InfluxDB Cloud credential must include apiBaseUrl.")
	}
	raw := strings.TrimSpace(credential.APIBaseURL)
	if raw == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "InfluxDB Cloud API Base URL is required.")
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.Path != "" && parsed.Path != "/" ||
		parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "InfluxDB Cloud API Base URL must be an allowed region origin.")
	}
	for _, allowed := range influxDBCloudAllowedOrigins {
		if parsed.Scheme+"://"+parsed.Host == allowed {
			return allowed, nil
		}
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "unsupported InfluxDB Cloud API Base URL: %s", raw)
}

func influxDBCloudPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func influxDBCloudMessage(payload any, status int) string {
	switch value := payload.(type) {
	case string:
		if strings.TrimSpace(value) != "" {
			return value
		}
	case map[string]any:
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "InfluxDB Cloud request failed with " + strconv.Itoa(status)
}
