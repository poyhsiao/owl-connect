package marketing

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

const (
	mixpanelDefaultBaseURL       = "https://mixpanel.com"
	mixpanelDefaultExportBaseURL = "https://data.mixpanel.com"
)

type mixpanelExecutor struct {
	client        *http.Client
	baseURL       string
	exportBaseURL string
}

func NewMixpanelExecutor() *mixpanelExecutor {
	return &mixpanelExecutor{
		client:        http.DefaultClient,
		baseURL:       mixpanelDefaultBaseURL,
		exportBaseURL: mixpanelDefaultExportBaseURL,
	}
}

type mixpanelCredential struct {
	secret                 string
	serviceAccountUsername string
	projectID              string
	baseURL                string
	exportBaseURL          string
}

func mixpanelParseCredential(raw, label string) (mixpanelCredential, error) {
	_, secret, err := providers.ResolveAPIKeySecret(raw, label, providers.APIKeyHeader("Authorization", "Basic "))
	if err != nil {
		return mixpanelCredential{}, err
	}
	var fields map[string]any
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return mixpanelCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "%s credential must be a JSON object.", label)
	}
	cred := mixpanelCredential{
		secret:                 secret,
		serviceAccountUsername: strings.TrimSpace(providers.ProviderOptionalString(fields, "serviceAccountUsername")),
		projectID:              strings.TrimSpace(providers.ProviderOptionalString(fields, "projectId")),
		baseURL:                mixpanelNormalizeBaseURL(providers.ProviderOptionalString(fields, "baseUrl"), mixpanelDefaultBaseURL),
		exportBaseURL:          mixpanelNormalizeBaseURL(providers.ProviderOptionalString(fields, "exportBaseUrl"), mixpanelDefaultExportBaseURL),
	}
	if cred.serviceAccountUsername == "" {
		return mixpanelCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "%s serviceAccountUsername is required.", label)
	}
	if cred.projectID == "" {
		return mixpanelCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "%s projectId is required.", label)
	}
	return cred, nil
}

func mixpanelNormalizeBaseURL(raw, fallback string) string {
	value := strings.TrimSpace(raw)
	if value == "" {
		return fallback
	}
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return fallback
	}
	return strings.TrimRight(value, "/")
}

func (e *mixpanelExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := mixpanelParseCredential(req.Credentials, "Mixpanel")
	if err != nil {
		return nil, err
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(cred.serviceAccountUsername+":"+cred.secret))

	path, query, form, export, err := mixpanelBuildRequest(req.ActionID, req.Input, cred.projectID)
	if err != nil {
		return nil, err
	}
	baseURL := e.baseURL
	if baseURL == mixpanelDefaultBaseURL && cred.baseURL != "" {
		baseURL = cred.baseURL
	}
	if export {
		baseURL = e.exportBaseURL
		if baseURL == mixpanelDefaultExportBaseURL && cred.exportBaseURL != "" {
			baseURL = cred.exportBaseURL
		}
	}
	requestURL := baseURL + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}

	headers := map[string]string{
		"Authorization": authorization,
		"Accept":        "application/json",
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     requestURL,
		Headers: headers,
	}
	if form != nil {
		call.Method = http.MethodPost
		call.Form = form
	}
	if req.ActionID == "mixpanel.list_saved_cohorts" {
		call.Method = http.MethodPost
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, cred.secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, mixpanelErrorMessage(payload)), cred.secret)
	}

	if req.ActionID == "mixpanel.export_events" {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		events := make([]any, 0, len(lines))
		for _, line := range lines {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			var event any
			if err := json.Unmarshal([]byte(line), &event); err != nil {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Mixpanel export returned invalid JSON.")
			}
			events = append(events, event)
		}
		return map[string]any{"jsonl": string(raw), "event_count": float64(len(events)), "events": events}, nil
	}

	if payload == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mixpanel returned an empty response body.")
	}
	return map[string]any{"raw": payload}, nil
}

func mixpanelBuildRequest(action string, input map[string]any, defaultProjectID string) (string, url.Values, url.Values, bool, error) {
	q := url.Values{}
	projectID := mixpanelInputID(input, "project_id", defaultProjectID)
	if projectID != "" {
		q.Set("project_id", projectID)
	}
	if workspace := mixpanelInputID(input, "workspace_id", ""); workspace != "" {
		q.Set("workspace_id", workspace)
	}
	addRequiredString := func(name string) error {
<<<<<<< HEAD
		value := providers.ProviderQueryString(input[name])
=======
		value := strings.TrimSpace(providers.ProviderStringValue(input[name]))
>>>>>>> integration/implement-spec-github
		if value == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
		q.Set(name, value)
		return nil
	}
	addOptionalString := func(name string) {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			q.Set(name, value)
		}
	}
	addOptionalInt := func(name string) error {
		n, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			q.Set(name, strconv.Itoa(n))
		}
		return nil
	}
	addOptionalBool := func(name string) {
		if value, ok := input[name].(bool); ok {
			q.Set(name, strconv.FormatBool(value))
		}
	}
	switch action {
	case "mixpanel.list_saved_cohorts":
		return "/api/query/cohorts/list", q, nil, false, nil
	case "mixpanel.list_funnels":
		return "/api/query/funnels/list", q, nil, false, nil
	case "mixpanel.query_funnel":
		if err := addRequiredString("funnel_id"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addOptionalInt("length"); err != nil {
			return "", nil, nil, false, err
		}
		addOptionalString("length_unit")
		if err := addOptionalInt("interval"); err != nil {
			return "", nil, nil, false, err
		}
		addOptionalString("unit")
		addOptionalString("on")
		addOptionalString("where")
		if err := addOptionalInt("limit"); err != nil {
			return "", nil, nil, false, err
		}
		return "/api/query/funnels", q, nil, false, nil
	case "mixpanel.query_retention_report":
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		for _, name := range []string{"retention_type", "born_event", "event", "born_where", "where", "unit", "on"} {
			addOptionalString(name)
		}
		for _, name := range []string{"interval", "interval_count", "limit"} {
			if err := addOptionalInt(name); err != nil {
				return "", nil, nil, false, err
			}
		}
		addOptionalBool("unbounded_retention")
		return "/api/query/retention", q, nil, false, nil
	case "mixpanel.query_frequency_report":
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("unit"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("addiction_unit"); err != nil {
			return "", nil, nil, false, err
		}
		addOptionalString("event")
		addOptionalString("where")
		addOptionalString("on")
		if err := addOptionalInt("limit"); err != nil {
			return "", nil, nil, false, err
		}
		return "/api/query/retention/addiction", q, nil, false, nil
	case "mixpanel.query_numeric_sum", "mixpanel.query_numeric_average":
		if err := addRequiredString("event"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("on"); err != nil {
			return "", nil, nil, false, err
		}
		addOptionalString("unit")
		addOptionalString("where")
		suffix := "/api/query/segmentation/sum"
		if action == "mixpanel.query_numeric_average" {
			suffix = "/api/query/segmentation/average"
		}
		return suffix, q, nil, false, nil
	case "mixpanel.query_top_events":
		if err := addRequiredString("type"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addOptionalInt("limit"); err != nil {
			return "", nil, nil, false, err
		}
		return "/api/query/events/top", q, nil, false, nil
	case "mixpanel.query_segmentation_report":
		if err := addRequiredString("event"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		addOptionalString("on")
		addOptionalString("unit")
		addOptionalString("type")
		return "/api/query/segmentation", q, nil, false, nil
	case "mixpanel.query_saved_report":
		if err := addRequiredString("bookmark_id"); err != nil {
			return "", nil, nil, false, err
		}
		return "/api/query/insights", q, nil, false, nil
	case "mixpanel.query_profiles":
		form := url.Values{}
		if distinct := mixpanelStringArrayOrNil(input["distinct_ids"]); distinct != nil {
			encoded, _ := json.Marshal(distinct)
			form.Set("distinct_ids", string(encoded))
		}
		addOptionalString("where")
		if props := mixpanelStringArrayOrNil(input["output_properties"]); props != nil {
			encoded, _ := json.Marshal(props)
			form.Set("output_properties", string(encoded))
		}
		addOptionalString("session_id")
		if n, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return "", nil, nil, false, err
		} else if ok {
			form.Set("page", strconv.Itoa(n))
		}
		return "/api/query/engage", q, form, false, nil
	case "mixpanel.profile_event_activity":
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		ids := mixpanelStringArray(input["distinct_ids"])
		if len(ids) == 0 {
			return "", nil, nil, false, contract.Errorf(contract.ErrInvalidInput, "distinct_ids is required.")
		}
		encoded, _ := json.Marshal(ids)
		q.Set("distinct_ids", string(encoded))
		return "/api/query/stream/query", q, nil, false, nil
	case "mixpanel.export_events":
		if err := addRequiredString("from_date"); err != nil {
			return "", nil, nil, false, err
		}
		if err := addRequiredString("to_date"); err != nil {
			return "", nil, nil, false, err
		}
		if events := mixpanelStringArrayOrNil(input["event"]); events != nil {
			encoded, _ := json.Marshal(events)
			q.Set("event", string(encoded))
		}
		addOptionalString("where")
		return "/api/2.0/export", q, nil, true, nil
	default:
		return "", nil, nil, false, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func mixpanelInputID(input map[string]any, key, fallback string) string {
	if value := providers.ProviderStringValue(input[key]); value != "" {
		return value
	}
	return fallback
}

func mixpanelStringArrayOrNil(value any) []string {
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text := providers.ProviderStringValue(item); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func mixpanelStringArray(value any) []string {
	out := mixpanelStringArrayOrNil(value)
	if out == nil {
		out = []string{}
	}
	return out
}

func mixpanelErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"error", "message", "detail"} {
		if message := providers.ProviderOptionalString(record, key); message != "" {
			return message
		}
	}
	return ""
}
