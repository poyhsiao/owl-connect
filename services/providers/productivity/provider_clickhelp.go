package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const clickhelpRequestTimeout = 60 * time.Second

type clickhelpExecutor struct {
	client  *http.Client
	baseURL string
	// AllowPrivateNetwork disables the public-target check for portalUrl.
	AllowPrivateNetwork bool
}

func NewClickhelpExecutor() *clickhelpExecutor {
	return &clickhelpExecutor{client: http.DefaultClient, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

// redirectClient re-checks every redirect target unless private networks are
// explicitly allowed, so a public ClickHelp portal cannot bounce into a private host.
func (e *clickhelpExecutor) redirectClient() *http.Client {
	client := *e.client
	previous := client.CheckRedirect
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		if previous != nil {
			if err := previous(request, via); err != nil {
				return err
			}
		}
		if e.AllowPrivateNetwork {
			return nil
		}

		return providers.CheckPublicProviderTarget(request.URL.Hostname())
	}

	return &client
}

func (e *clickhelpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ClickHelp", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	login, portalURL, err := clickhelpCredentialFields(req.Credentials)
	if err != nil {
		return nil, err
	}
	normalized, err := clickhelpNormalizeBaseURL(portalURL, e.AllowPrivateNetwork)
	if err != nil {
		return nil, err
	}
	baseURL := normalized
	if e.baseURL != "" {
		// Tests point the executor at a local server; production uses the portal.
		baseURL = e.baseURL
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(login+":"+secret))
	call := func(method, path string, query url.Values, body map[string]any) (any, error) {
		return e.request(ctx, baseURL, authorization, secret, method, path, query, body)
	}

	switch req.ActionID {
	case "clickhelp.list_projects":
		query := clickhelpQuery(req.Input, map[string]string{"type": "types", "parentId": "parentId"})
		payload, err := call(http.MethodGet, "projects", query, nil)
		if err != nil {
			return nil, err
		}
		projects, err := clickhelpObjectArray(payload, "project list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"projects": projects}, nil
	case "clickhelp.get_project":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "projects/"+url.PathEscape(projectID), nil, nil)
		if err != nil {
			return nil, err
		}
		project, err := clickhelpObject(payload, "project")
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": project}, nil
	case "clickhelp.list_topics":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		query := clickhelpQuery(req.Input, map[string]string{
			"query": "q", "returnSnippets": "isReturnSnippets", "count": "count", "format": "format",
		})
		payload, err := call(http.MethodGet, "projects/"+url.PathEscape(projectID)+"/articles", query, nil)
		if err != nil {
			return nil, err
		}
		topics, err := clickhelpObjectArray(payload, "topic list")
		if err != nil {
			return nil, err
		}
		return map[string]any{"topics": topics}, nil
	case "clickhelp.get_topic":
		projectID, topicID, err := clickhelpTopicPath(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, clickhelpArticlePath(projectID, topicID), clickhelpQuery(req.Input, map[string]string{"format": "format"}), nil)
		if err != nil {
			return nil, err
		}
		topic, err := clickhelpObject(payload, "topic")
		if err != nil {
			return nil, err
		}
		return map[string]any{"topic": topic}, nil
	case "clickhelp.create_topic":
		projectID, err := providers.ProviderInputString(req.Input, "projectId")
		if err != nil {
			return nil, err
		}
		topicID, err := providers.ProviderInputString(req.Input, "topicId")
		if err != nil {
			return nil, err
		}
		body := clickhelpCompact(req.Input, map[string]string{
			"title": "title", "body": "body", "assigneeUserName": "assigneeUserName",
			"ownerUserName": "ownerUserName", "statusName": "statusName", "showInToc": "isShowInToc",
			"parentTocNodeId": "parentTocNodeId", "tocNodeCaption": "tocNodeCaption",
			"tocNodeOrdinalNo": "tocNodeOrdinalNo", "indexKeywords": "indexKeywords",
		})
		body["id"] = topicID
		payload, err := call(http.MethodPost, "projects/"+url.PathEscape(projectID)+"/articles", nil, body)
		if err != nil {
			return nil, err
		}
		topic, err := clickhelpObject(payload, "created topic")
		if err != nil {
			return nil, err
		}
		return map[string]any{"topic": topic}, nil
	case "clickhelp.update_topic":
		projectID, topicID, err := clickhelpTopicPath(req.Input)
		if err != nil {
			return nil, err
		}
		fields := []string{}
		for _, field := range []string{"assigneeUserName", "body", "ownerUserName", "statusName", "title", "indexKeywords"} {
			if _, ok := req.Input[field]; ok {
				fields = append(fields, field)
			}
		}
		if len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "provide at least one topic field to update.")
		}
		body := clickhelpCompact(req.Input, map[string]string{
			"title": "title", "body": "body", "assigneeUserName": "assigneeUserName",
			"ownerUserName": "ownerUserName", "statusName": "statusName", "indexKeywords": "indexKeywords",
		})
		body["updatedFields"] = strings.Join(fields, ",")
		payload, err := call(http.MethodPatch, clickhelpArticlePath(projectID, topicID), nil, body)
		if err != nil {
			return nil, err
		}
		topic, err := clickhelpObject(payload, "updated topic")
		if err != nil {
			return nil, err
		}
		return map[string]any{"topic": topic}, nil
	case "clickhelp.search_portal":
		query := clickhelpQuery(req.Input, map[string]string{
			"query": "q", "count": "count", "language": "lang", "returnSnippets": "isReturnSnippets", "format": "format",
		})
		if ids := clickhelpStringArray(req.Input["projectIds"]); len(ids) > 0 {
			query.Set("projectIds", strings.Join(ids, ","))
		}
		payload, err := call(http.MethodGet, "search", query, nil)
		if err != nil {
			return nil, err
		}
		topics, err := clickhelpObjectArray(payload, "portal search")
		if err != nil {
			return nil, err
		}
		return map[string]any{"topics": topics}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *clickhelpExecutor) request(ctx context.Context, baseURL, authorization, secret, method, path string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var requestBody any
	if body != nil {
		requestBody = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.redirectClient(), providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    requestBody,
		Headers: map[string]string{"accept": "application/json", "authorization": authorization},
		Timeout: clickhelpRequestTimeout,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		message := clickhelpErrorMessage(payload)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}

	return payload, nil
}

func clickhelpCredentialFields(credentials string) (string, string, error) {
	var credential struct {
		Login     string `json:"login"`
		PortalURL string `json:"portalUrl"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHelp Connection credential must be JSON.")
	}
	login := strings.TrimSpace(credential.Login)
	if login == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHelp Connection credential needs a login.")
	}
	if strings.TrimSpace(credential.PortalURL) == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The ClickHelp Connection credential needs a portalUrl.")
	}

	return login, credential.PortalURL, nil
}

func clickhelpNormalizeBaseURL(value string, allowPrivateNetwork bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "portalUrl must be a valid HTTPS URL.")
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "portalUrl must not include credentials, query parameters, or a fragment.")
	}
	if !allowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "portalUrl must not target a private address.")
		}
	}
	parsed.Path = "/api/v2/"

	return parsed.String(), nil
}

func clickhelpQuery(input map[string]any, names map[string]string) url.Values {
	query := url.Values{}
	for field, name := range names {
		value, ok := input[field]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			query.Set(name, typed)
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		}
	}

	return query
}

func clickhelpCompact(input map[string]any, names map[string]string) map[string]any {
	output := map[string]any{}
	for field, name := range names {
		if value, ok := input[field]; ok && value != nil {
			output[name] = value
		}
	}

	return output
}

func clickhelpStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	output := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			output = append(output, text)
		}
	}

	return output
}

func clickhelpTopicPath(input map[string]any) (string, string, error) {
	projectID, err := providers.ProviderInputString(input, "projectId")
	if err != nil {
		return "", "", err
	}
	topicID, err := providers.ProviderInputString(input, "topicId")
	if err != nil {
		return "", "", err
	}

	return projectID, topicID, nil
}

func clickhelpArticlePath(projectID, topicID string) string {
	return "projects/" + url.PathEscape(projectID) + "/articles/" + url.PathEscape(topicID)
}

func clickhelpObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHelp returned an invalid %s.", label)
	}

	return record, nil
}

func clickhelpObjectArray(value any, label string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHelp returned an invalid %s.", label)
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ClickHelp returned an invalid %s.", label)
		}
	}

	return items, nil
}

func clickhelpErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return "ClickHelp request failed"
	}
	for _, field := range []string{"Message", "message"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return "ClickHelp request failed"
}
