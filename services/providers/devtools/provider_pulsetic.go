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

const pulseticAPIBaseURL = "https://api.pulsetic.com/api/public"

type pulseticExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPulseticExecutor() *pulseticExecutor {
	return &pulseticExecutor{client: http.DefaultClient, baseURL: pulseticAPIBaseURL}
}

var pulseticActionNames = map[string]bool{
	"pulsetic.list_monitors":          true,
	"pulsetic.get_monitor":            true,
	"pulsetic.get_monitor_stats":      true,
	"pulsetic.get_monitor_downtime":   true,
	"pulsetic.list_monitor_snapshots": true,
	"pulsetic.list_monitor_checks":    true,
	"pulsetic.list_monitor_events":    true,
}

func (e *pulseticExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !pulseticActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Pulsetic", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	var path string
	query := url.Values{}
	resultKey := ""
	switch req.ActionID {
	case "pulsetic.list_monitors":
		path, resultKey = "/monitors", "monitors"
		pulseticSetQuery(query, "page", req.Input["page"])
		pulseticSetQuery(query, "per_page", req.Input["perPage"])
	case "pulsetic.get_monitor":
		id, err := pulseticMonitorID(req.Input)
		if err != nil {
			return nil, err
		}
		path, resultKey = "/monitors/"+strconv.Itoa(id), "monitor"
	case "pulsetic.get_monitor_stats":
		id, err := pulseticMonitorID(req.Input)
		if err != nil {
			return nil, err
		}
		path, resultKey = "/monitors/"+strconv.Itoa(id)+"/stats", "stats"
	case "pulsetic.get_monitor_downtime":
		id, err := pulseticMonitorID(req.Input)
		if err != nil {
			return nil, err
		}
		path = "/monitors/" + strconv.Itoa(id) + "/downtime"
		pulseticSetQuery(query, "seconds", req.Input["seconds"])
	case "pulsetic.list_monitor_snapshots", "pulsetic.list_monitor_checks", "pulsetic.list_monitor_events":
		id, err := pulseticMonitorID(req.Input)
		if err != nil {
			return nil, err
		}
		startTime, err := providers.ProviderInputString(req.Input, "startTime")
		if err != nil {
			return nil, err
		}
		endTime, err := providers.ProviderInputString(req.Input, "endTime")
		if err != nil {
			return nil, err
		}
		query.Set("start_dt", startTime)
		query.Set("end_dt", endTime)
		resource := "snapshots"
		resultKey = "snapshots"
		switch req.ActionID {
		case "pulsetic.list_monitor_checks":
			resource, resultKey = "checks", "checks"
		case "pulsetic.list_monitor_events":
			resource, resultKey = "events", "events"
			pulseticSetQuery(query, "monitor_event_type", req.Input["eventType"])
		}
		if resource == "snapshots" {
			pulseticSetQuery(query, "page", req.Input["page"])
			pulseticSetQuery(query, "per_page", req.Input["perPage"])
		}
		pulseticAppendArray(query, "nodes[]", req.Input["nodes"])
		pulseticAppendArray(query, "response_codes[]", req.Input["responseCodes"])
		path = "/monitors/" + strconv.Itoa(id) + "/" + resource
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if req.ActionID == "pulsetic.get_monitor_downtime" {
		seconds, ok := payload.(float64)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pulsetic monitor downtime response must be a number.")
		}
		return map[string]any{"downtimeSeconds": seconds}, nil
	}
	if resultKey != "monitors" && resultKey != "monitor" && resultKey != "stats" {
		if _, ok := payload.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pulsetic %s response must be an array.", resultKey)
		}
		return map[string]any{resultKey: payload}, nil
	}
	if resultKey == "monitors" {
		if _, ok := payload.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pulsetic monitors response must be an array.")
		}
	} else if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pulsetic %s response must be an object.", resultKey)
	}
	return map[string]any{resultKey: payload}, nil
}

func pulseticMonitorID(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "monitorId")
	if err != nil {
		return 0, err
	}
	if !ok || id < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "monitorId must be a positive integer.")
	}
	return id, nil
}

func pulseticSetQuery(query url.Values, name string, value any) {
	switch typed := value.(type) {
	case nil:
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(name, typed)
		}
	case float64:
		query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
	case int:
		query.Set(name, strconv.Itoa(typed))
	case bool:
		query.Set(name, strconv.FormatBool(typed))
	}
}

func pulseticAppendArray(query url.Values, name string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		switch typed := item.(type) {
		case string:
			query.Add(name, typed)
		case float64:
			query.Add(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Add(name, strconv.Itoa(typed))
		case bool:
			query.Add(name, strconv.FormatBool(typed))
		}
	}
}
