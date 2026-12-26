package comms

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

type discourseExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewDiscourseExecutor() *discourseExecutor {
	return &discourseExecutor{AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

type discourseCredential struct {
	APIKey      string `json:"apiKey"`
	APIUsername string `json:"apiUsername"`
	BaseURL     string `json:"baseUrl"`
}

func (e *discourseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential discourseCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection credential must be JSON with baseUrl, apiKey and apiUsername.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APIUsername = strings.TrimSpace(credential.APIUsername)
	if credential.APIKey == "" || credential.APIUsername == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection credential needs apiKey and apiUsername.")
	}
	base, err := e.resolveBaseURL(credential.BaseURL)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "discourse.list_latest_topics":
		query := url.Values{}
		discourseSetQuery(query, "order", req.Input["order"])
		discourseSetQuery(query, "per_page", req.Input["perPage"])
		if ascending, ok, err := providers.ProviderOptionalBool(req.Input, "ascending"); err != nil {
			return nil, err
		} else if ok && ascending {
			query.Set("ascending", "true")
		}
		payload, err := e.call(ctx, credential, base, http.MethodGet, "/latest.json", query, nil)
		if err != nil {
			return nil, err
		}
		return discourseTopicList(payload)
	case "discourse.list_categories":
		query := url.Values{}
		if sub, ok, err := providers.ProviderOptionalBool(req.Input, "includeSubcategories"); err != nil {
			return nil, err
		} else if ok && sub {
			query.Set("include_subcategories", "true")
		}
		payload, err := e.call(ctx, credential, base, http.MethodGet, "/categories.json", query, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Discourse returned an invalid category list.")
		}
		list, _ := record["category_list"].(map[string]any)
		categories, _ := list["categories"].([]any)
		return map[string]any{"categories": categories, "raw": record}, nil
	case "discourse.list_category_topics":
		slug, err := providers.ProviderInputString(req.Input, "slug")
		if err != nil {
			return nil, err
		}
		id, err := discoursePositiveID(req.Input, "categoryId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, base, http.MethodGet, "/c/"+providers.JSEncode(slug)+"/"+id+".json", nil, nil)
		if err != nil {
			return nil, err
		}
		return discourseTopicList(payload)
	case "discourse.get_topic":
		id, err := discoursePositiveID(req.Input, "topicId")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, credential, base, http.MethodGet, "/t/"+id+".json", nil, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Discourse returned an invalid topic.")
		}
		return map[string]any{"topic": record}, nil
	case "discourse.search":
		queryStr, err := providers.ProviderInputString(req.Input, "query")
		if err != nil {
			return nil, err
		}
		query := url.Values{"q": {queryStr}}
		discourseSetQuery(query, "page", req.Input["page"])
		payload, err := e.call(ctx, credential, base, http.MethodGet, "/search.json", query, nil)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Discourse returned an invalid search response.")
		}
		return map[string]any{
			"posts":               discourseObjectArray(record["posts"]),
			"topics":              discourseObjectArray(record["topics"]),
			"users":               discourseObjectArray(record["users"]),
			"categories":          discourseObjectArray(record["categories"]),
			"groupedSearchResult": providers.ProviderNullableObject(record["grouped_search_result"]),
			"raw":                 record,
		}, nil
	case "discourse.create_topic":
		title, err := providers.ProviderInputString(req.Input, "title")
		if err != nil {
			return nil, err
		}
		raw, err := providers.ProviderInputString(req.Input, "raw")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"title": title, "raw": raw}
		discourseSetBody(body, "category", req.Input["categoryId"])
		discourseSetBody(body, "embed_url", req.Input["embedUrl"])
		discourseSetBody(body, "external_id", req.Input["externalId"])
		discourseSetBody(body, "created_at", req.Input["createdAt"])
		if autoTrack, ok, err := providers.ProviderOptionalBool(req.Input, "autoTrack"); err != nil {
			return nil, err
		} else if ok {
			body["auto_track"] = autoTrack
		}
		payload, err := e.call(ctx, credential, base, http.MethodPost, "/posts.json", nil, body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"post": payload, "raw": payload}, nil
	case "discourse.create_post":
		id, ok, err := providers.ProviderOptionalInt(req.Input, "topicId")
		if err != nil || !ok || id < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "topicId must be a positive integer.")
		}
		raw, err := providers.ProviderInputString(req.Input, "raw")
		if err != nil {
			return nil, err
		}
		body := map[string]any{"topic_id": id, "raw": raw}
		discourseSetBody(body, "reply_to_post_number", req.Input["replyToPostNumber"])
		discourseSetBody(body, "created_at", req.Input["createdAt"])
		payload, err := e.call(ctx, credential, base, http.MethodPost, "/posts.json", nil, body)
		if err != nil {
			return nil, err
		}
		return map[string]any{"post": payload, "raw": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *discourseExecutor) resolveBaseURL(value string) (string, error) {
	if strings.TrimSpace(value) == "" {
		if e.baseURL != "" && e.AllowPrivateNetwork {
			return strings.TrimRight(e.baseURL, "/"), nil
		}
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection credential needs a baseUrl.")
	}
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection baseUrl must be a valid http or https URL without credentials.")
	}
	if parsed.Scheme != "https" && !e.AllowPrivateNetwork {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection baseUrl must use HTTPS.")
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "The Discourse Connection baseUrl must not target a private address.")
		}
	}

	return parsed.Scheme + "://" + parsed.Host + strings.TrimRight(parsed.Path, "/"), nil
}

func (e *discourseExecutor) call(ctx context.Context, credential discourseCredential, base, method, path string, query url.Values, body any) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	headers := providers.ProviderRequestHeaders(providers.APIKeyAuth{}, map[string]string{
		"api-key":      credential.APIKey,
		"api-username": credential.APIUsername,
	})
	target := providers.ProviderURL(base, path, query)
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	}, "Discourse", credential.APIKey)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIUsername)
	}

	return payload, nil
}

func discourseTopicList(payload any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Discourse returned an invalid topic list.")
	}
	list, ok := record["topic_list"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Discourse returned an invalid topic_list.")
	}
	topics, _ := list["topics"].([]any)
	return map[string]any{
		"canCreateTopic": providers.ProviderNullableBool(list["can_create_topic"]),
		"perPage":        providers.ProviderNullableNumber(list["per_page"]),
		"moreTopicsUrl":  providers.ProviderNullableString(list["more_topics_url"]),
		"topics":         topics,
		"users":          discourseObjectArray(record["users"]),
		"raw":            record,
	}, nil
}

func discourseObjectArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}

	return items
}

func discoursePositiveID(input map[string]any, name string) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return strconv.Itoa(id), nil
}

func discourseSetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			query.Set(key, typed)
		}
	case float64:
		query.Set(key, providers.ProviderStringValue(typed))
	case int:
		query.Set(key, strconv.Itoa(typed))
	}
}

func discourseSetBody(body map[string]any, key string, value any) {
	if value != nil && value != "" {
		body[key] = value
	}
}
