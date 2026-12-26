package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const healthchecksIOAPIBaseURL = "https://healthchecks.io/api/v3"

var healthchecksIOUpdateFields = []string{
	"name", "slug", "tags", "desc", "timeout", "grace", "schedule", "tz", "manual_resume",
	"methods", "channels", "start_kw", "success_kw", "failure_kw",
	"filter_subject", "filter_body", "filter_http_body", "filter_default_fail",
}

type healthchecksIOExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHealthchecksIOExecutor() *healthchecksIOExecutor {
	return &healthchecksIOExecutor{client: http.DefaultClient, baseURL: healthchecksIOAPIBaseURL}
}

func (e *healthchecksIOExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Healthchecks.io", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body any
	emptyBody := false
	switch req.ActionID {
	case "healthchecks_io.list_checks":
		path = "/checks/"
		healthchecksIOSet(query, "slug", req.Input["slug"])
	case "healthchecks_io.get_check":
		id, err := providers.ProviderInputString(req.Input, "check_id")
		if err != nil {
			return nil, err
		}
		path = "/checks/" + providers.JSEncode(id)
	case "healthchecks_io.create_check":
		if req.Input["timeout"] == nil && req.Input["schedule"] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Either timeout or schedule must be provided.")
		}
		method, path, body = http.MethodPost, "/checks/", healthchecksIOCheckBody(req.Input, false)
	case "healthchecks_io.update_check":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		found := false
		for _, key := range healthchecksIOUpdateFields {
			if req.Input[key] != nil {
				found = true
				break
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one update field must be provided.")
		}
		method, path, body = http.MethodPost, "/checks/"+providers.JSEncode(uuid), healthchecksIOCheckBody(req.Input, true)
	case "healthchecks_io.pause_check", "healthchecks_io.resume_check":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		method, emptyBody = http.MethodPost, true
		if req.ActionID == "healthchecks_io.pause_check" {
			path = "/checks/" + providers.JSEncode(uuid) + "/pause"
		} else {
			path = "/checks/" + providers.JSEncode(uuid) + "/resume"
		}
	case "healthchecks_io.delete_check":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/checks/"+providers.JSEncode(uuid)
	case "healthchecks_io.list_pings":
		uuid, err := providers.ProviderInputString(req.Input, "uuid")
		if err != nil {
			return nil, err
		}
		path = "/checks/" + providers.JSEncode(uuid) + "/pings/"
	case "healthchecks_io.list_flips":
		id, err := providers.ProviderInputString(req.Input, "check_id")
		if err != nil {
			return nil, err
		}
		path = "/checks/" + providers.JSEncode(id) + "/flips/"
		for _, key := range []string{"seconds", "start", "end"} {
			healthchecksIOSet(query, key, req.Input[key])
		}
	case "healthchecks_io.list_channels":
		path = "/channels/"
	case "healthchecks_io.list_badges":
		path = "/badges/"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"x-api-key": secret, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	call := providers.ProviderCall{Method: method, URL: target, Body: body, Headers: headers}
	if emptyBody {
		call.RawBody = ""
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(healthchecksIOErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Healthchecks.io response must be an object.")
	}

	switch req.ActionID {
	case "healthchecks_io.list_checks":
		return map[string]any{"checks": record["checks"]}, nil
	case "healthchecks_io.get_check", "healthchecks_io.create_check", "healthchecks_io.update_check",
		"healthchecks_io.pause_check", "healthchecks_io.resume_check":
		return map[string]any{"check": record}, nil
	case "healthchecks_io.delete_check":
		return map[string]any{"deleted": true, "check": record}, nil
	case "healthchecks_io.list_pings":
		return map[string]any{"pings": record["pings"]}, nil
	case "healthchecks_io.list_flips":
		return map[string]any{"flips": record["flips"]}, nil
	case "healthchecks_io.list_channels":
		return map[string]any{"channels": record["channels"]}, nil
	case "healthchecks_io.list_badges":
		return map[string]any{"badges": record["badges"]}, nil
	default:
		return record, nil
	}
}

func healthchecksIOCheckBody(input map[string]any, skipUUID bool) map[string]any {
	body := map[string]any{}
	for _, key := range healthchecksIOUpdateFields {
		if value, ok := input[key]; ok && value != nil {
			body[key] = value
		}
	}
	if !skipUUID {
		if value, ok := input["uuid"]; ok && value != nil {
			body["uuid"] = value
		}
	}

	return body
}

func healthchecksIOSet(query url.Values, key string, value any) {
	if text := healthchecksIOScalar(value); text != "" {
		query.Set(key, text)
	}
}

func healthchecksIOScalar(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case int:
		return strconv.Itoa(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(typed)
	default:
		return ""
	}
}

func healthchecksIOErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"detail", "error", "message"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}

	return fmt.Sprintf("Healthchecks.io request failed with status %d", status)
}
