package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cnbAPIBaseURL = "https://api.cnb.cool"

type cnbRoute struct {
	method string
	suffix string
	list   bool
}

var cnbRoutes = map[string]cnbRoute{
	"cnb.list_repositories":    {method: http.MethodGet, suffix: "/user/repos", list: true},
	"cnb.get_repository":       {method: http.MethodGet, suffix: ""},
	"cnb.list_issues":          {method: http.MethodGet, suffix: "/-/issues", list: true},
	"cnb.get_issue":            {method: http.MethodGet, suffix: "/-/issues/{number}"},
	"cnb.create_issue":         {method: http.MethodPost, suffix: "/-/issues"},
	"cnb.update_issue":         {method: http.MethodPatch, suffix: "/-/issues/{number}"},
	"cnb.list_issue_comments":  {method: http.MethodGet, suffix: "/-/issues/{number}/comments", list: true},
	"cnb.create_issue_comment": {method: http.MethodPost, suffix: "/-/issues/{number}/comments"},
	"cnb.list_pull_requests":   {method: http.MethodGet, suffix: "/-/pulls", list: true},
	"cnb.get_pull_request":     {method: http.MethodGet, suffix: "/-/pulls/{number}"},
	"cnb.create_pull_request":  {method: http.MethodPost, suffix: "/-/pulls"},
	"cnb.update_pull_request":  {method: http.MethodPatch, suffix: "/-/pulls/{number}"},
	"cnb.list_builds":          {method: http.MethodGet, suffix: "/-/build/logs"},
	"cnb.get_build_status":     {method: http.MethodGet, suffix: "/-/build/status/{sn}"},
}

// CnbExecutor implements CNB repository, issue, pull request and build actions.
type CnbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCnbExecutor() *CnbExecutor {
	return &CnbExecutor{client: http.DefaultClient, baseURL: cnbAPIBaseURL}
}

func (e *CnbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := cnbRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "CNB", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	params := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		params[key] = value
	}
	repo, _ := params["repo"].(string)
	delete(params, "repo")
	number, hasNumber := params["number"]
	delete(params, "number")
	if hasNumber {
		text := providers.ProviderStringValue(number)
		for _, r := range text {
			if r < '0' || r > '9' {
				return nil, contract.Errorf(contract.ErrInvalidInput, "number must be a decimal string.")
			}
		}
		if text == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "number must be a decimal string.")
		}
	}

	path := route.suffix
	if hasNumber {
		segment, err := cnbSegment(providers.ProviderStringValue(number))
		if err != nil {
			return nil, err
		}
		path = strings.Replace(path, "{number}", segment, 1)
	}
	if req.ActionID == "cnb.get_build_status" {
		sn, err := providers.ProviderInputString(req.Input, "sn")
		if err != nil {
			return nil, err
		}
		if _, err := cnbSegment(sn); err != nil {
			return nil, err
		}
		path = strings.Replace(path, "{sn}", providers.JSEncode(sn), 1)
		delete(params, "sn")
	}
	if route.list || req.ActionID == "cnb.list_builds" {
		if _, ok := params["page"]; !ok {
			params["page"] = 1
		}
		if _, ok := params["page_size"]; !ok {
			params["page_size"] = 30
			if route.list {
				params["page_size"] = 10
			}
		}
	}
	if req.ActionID == "cnb.list_repositories" {
		if _, ok := params["role"]; !ok {
			params["role"] = "Guest"
		}
	}
	if req.ActionID == "cnb.update_issue" {
		state, _ := params["state"].(string)
		reason, _ := params["state_reason"].(string)
		if state != "" || reason != "" {
			valid := state == "open" && reason == "reopened" ||
				state == "closed" && (reason == "completed" || reason == "not_planned")
			if !valid {
				return nil, contract.Errorf(contract.ErrInvalidInput, "CNB issue state and state_reason do not match.")
			}
		}
	}
	if repo != "" {
		segments := strings.Split(repo, "/")
		if len(segments) < 2 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "CNB repo must include an organization and repository.")
		}
		encoded := make([]string, 0, len(segments))
		for _, segment := range segments {
			clean, err := cnbSegment(segment)
			if err != nil {
				return nil, err
			}
			encoded = append(encoded, clean)
		}
		path = "/" + strings.Join(encoded, "/") + path
	}

	query := url.Values{}
	var body map[string]any
	if route.method == http.MethodGet {
		for key, value := range params {
			query.Set(key, cnbParamString(value))
		}
	} else {
		body = params
	}

	call := providers.JSONAPIRequest{
		Method:                 route.method,
		BaseURL:                e.baseURL,
		Path:                   path,
		Query:                  query,
		Body:                   body,
		Headers:                map[string]string{"accept": "application/vnd.cnb.api+json"},
		ErrorMessageFields:     []string{"errmsg", "message", "error"},
		NotFoundAsInvalidInput: true,
	}
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "CNB", call)
	if err != nil {
		return nil, err
	}
	if object, ok := payload.(map[string]any); ok {
		if errcode, ok := object["errcode"].(float64); ok && errcode != 0 {
			message := providers.ProviderRedactKey(cnbErrcodeMessage(object, errcode), secret)
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "CNB request failed (errcode "+strconv.Itoa(int(errcode))+"): "+message)
		}
	}
	if route.list {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "CNB returned an invalid list response.")
		}
		return map[string]any{"items": items}, nil
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CNB returned a non-object JSON response.")
	}

	return payload, nil
}

func cnbSegment(value string) (string, error) {
	if value == "" || value == "." || value == ".." || strings.Contains(value, "\\") {
		return "", contract.Errorf(contract.ErrInvalidInput, "Invalid CNB path segment.")
	}

	return providers.JSEncode(value), nil
}

func cnbParamString(value any) string {
	switch typed := value.(type) {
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

func cnbErrcodeMessage(payload any, errcode float64) string {
	record, _ := payload.(map[string]any)
	if message, ok := record["errmsg"].(string); ok && strings.TrimSpace(message) != "" {
		return strings.TrimSpace(message)
	}

	return "HTTP 502"
}
