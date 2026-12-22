package services

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

const route4meBaseURL = "https://api.route4me.com/api.v4"

// route4meExecutor implements the Route4Me optimization actions.
type route4meExecutor struct {
	client  *http.Client
	baseURL string
}

func newRoute4meExecutor() *route4meExecutor {
	return &route4meExecutor{client: http.DefaultClient, baseURL: route4meBaseURL}
}

func (e *route4meExecutor) Execute(ctx context.Context, req ExecuteRequest) (any, error) {
	auth, err := resolveAPIKey(req.Credentials, "Route4Me", apiKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	params := url.Values{}
	var body any
	switch req.ActionID {
	case "route4me.create_optimization":
		parameters, ok := req.Input["parameters"].(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrInvalidInput, "parameters must be an object.")
		}
		addresses, ok := req.Input["addresses"].([]any)
		if !ok || len(addresses) == 0 {
			return nil, runtimeErr(ErrInvalidInput, "addresses must be a non-empty array.")
		}
		method = http.MethodPost
		body = map[string]any{"parameters": parameters, "addresses": addresses}
	case "route4me.list_optimizations":
		for name, field := range map[string]string{
			"optimization_problem_id": "optimizationProblemId",
			"start_date":              "startDate",
			"end_date":                "endDate",
		} {
			if value := providerOptionalString(req.Input, field); value != "" {
				params.Set(name, value)
			}
		}
		for name, field := range map[string]string{"state": "state", "limit": "limit", "offset": "offset"} {
			value, ok, err := providerOptionalInt(req.Input, field)
			if err != nil {
				return nil, err
			}
			if ok {
				if value < 0 {
					return nil, runtimeErr(ErrInvalidInput, "%s must not be negative.", field)
				}
				params.Set(name, strconv.Itoa(value))
			}
		}
	case "route4me.delete_optimizations":
		items, ok := req.Input["optimizationProblemIds"].([]any)
		if !ok || len(items) == 0 {
			return nil, runtimeErr(ErrInvalidInput, "optimizationProblemIds must be a non-empty string array.")
		}
		ids := make([]string, 0, len(items))
		for index, item := range items {
			text, ok := item.(string)
			if !ok || text == "" {
				return nil, runtimeErr(ErrInvalidInput, "optimizationProblemIds[%d] must be a non-empty string.", index)
			}
			ids = append(ids, text)
		}
		method = http.MethodDelete
		body = map[string]any{"optimization_problem_ids": ids}
	default:
		return nil, runtimeErr(ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set(auth.QueryName, auth.QueryValue)
	raw, status, err := doProviderCall(ctx, e.client, providerCall{
		Method: method,
		URL:    e.baseURL + "/optimization_problem.php?" + params.Encode(),
		Body:   body,
	})
	if err != nil {
		return nil, providerRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providerJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, route4meResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}

	switch req.ActionID {
	case "route4me.create_optimization":
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an invalid optimization response.")
		}

		return route4meSummary(object)
	case "route4me.list_optimizations":
		items, ok := payload.([]any)
		if !ok {
			items = []any{payload}
		}
		optimizations := make([]any, 0, len(items))
		for index, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an invalid optimization at index %d.", index)
			}
			summary, err := route4meSummary(object)
			if err != nil {
				return nil, err
			}
			optimizations = append(optimizations, summary)
		}

		return map[string]any{"optimizations": optimizations}, nil
	default:
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an invalid delete response.")
		}
		statusValue, ok := object["status"].(bool)
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an invalid delete status.")
		}
		removed, ok := integerValue(object["removed"])
		if !ok {
			return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an invalid removed count.")
		}

		return map[string]any{"status": statusValue, "removed": removed, "raw": object}, nil
	}
}

func route4meSummary(object map[string]any) (map[string]any, error) {
	id := stringOrEmpty(object["optimization_problem_id"])
	if id == "" {
		return nil, runtimeErr(ErrProviderRequest, "Route4Me returned an optimization without an id.")
	}
	routes, _ := object["routes"].([]any)
	routeIDs := make([]any, 0, len(routes))
	for _, item := range routes {
		if route, ok := item.(map[string]any); ok {
			if routeID := stringOrEmpty(route["route_id"]); routeID != "" {
				routeIDs = append(routeIDs, routeID)
			}
		}
	}
	addresses, _ := object["addresses"].([]any)
	var state any
	if number, ok := object["state"].(float64); ok {
		state = int(number)
	}

	return map[string]any{
		"optimizationProblemId": id,
		"state":                 state,
		"routeIds":              routeIDs,
		"routeCount":            len(routes),
		"addressCount":          len(addresses),
		"raw":                   object,
	}, nil
}

func route4meResponseError(payload any, raw []byte, status int) error {
	message := ""
	switch value := payload.(type) {
	case string:
		message = value
	case map[string]any:
		message = stringOrEmpty(value["message"])
		if message == "" {
			message = stringOrEmpty(value["error"])
		}
		if message == "" {
			message = stringOrEmpty(value["status_message"])
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' && raw[0] != '[' {
		message = string(raw)
	}

	return providerStatusError(status, message)
}
