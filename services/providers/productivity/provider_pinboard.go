package productivity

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

const pinboardDefaultBaseURL = "https://api.pinboard.in/v1"

type pinboardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPinboardExecutor() *pinboardExecutor {
	return &pinboardExecutor{client: http.DefaultClient, baseURL: pinboardDefaultBaseURL}
}

func (e *pinboardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pinboard", true)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pinboard Connection credential apiKey must use the username:TOKEN format.")
	}
	colon := strings.Index(secret, ":")
	if colon <= 0 || colon == len(secret)-1 {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pinboard Connection credential apiKey must use the username:TOKEN format.")
	}
	token := secret[colon+1:]
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{"format": {"json"}, "auth_token": {token}}
	var path string
	switch req.ActionID {
	case "pinboard.get_last_update":
		path = "/posts/update"
	case "pinboard.list_recent_bookmarks":
		path = "/posts/recent"
		if tag, ok, err := pinboardOptionalTag(input, "tag"); err != nil {
			return nil, err
		} else if ok {
			query.Set("tag", tag)
		}
		if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil {
			return nil, err
		} else if ok {
			query.Set("count", providers.ProviderStringValue(count))
		}
	case "pinboard.get_bookmarks":
		path = "/posts/get"
		if value := providers.ProviderOptionalString(input, "url"); value != "" {
			query.Set("url", value)
		}
		if tags, ok, err := pinboardTagQuery(input, "tags", 3); err != nil {
			return nil, err
		} else if ok {
			query.Set("tag", tags)
		}
		if date := providers.ProviderOptionalString(input, "date"); date != "" {
			query.Set("dt", date)
		}
		if yesNo, ok, err := pinboardYesNo(input, "includeMeta"); err != nil {
			return nil, err
		} else if ok {
			query.Set("meta", yesNo)
		}
	case "pinboard.add_bookmark":
		path = "/posts/add"
		link, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		title, err := providers.ProviderInputString(input, "title")
		if err != nil {
			return nil, err
		}
		query.Set("url", link)
		query.Set("description", title)
		if value := providers.ProviderOptionalString(input, "description"); value != "" {
			query.Set("extended", value)
		}
		if tags, ok, err := pinboardTagQuery(input, "tags", 100); err != nil {
			return nil, err
		} else if ok {
			query.Set("tags", tags)
		}
		if date := providers.ProviderOptionalString(input, "createdAt"); date != "" {
			query.Set("dt", date)
		}
		for field, name := range map[string]string{"replace": "replace", "shared": "shared", "toRead": "toread"} {
			if yesNo, ok, err := pinboardYesNo(input, field); err != nil {
				return nil, err
			} else if ok {
				query.Set(name, yesNo)
			}
		}
	case "pinboard.delete_bookmark":
		path = "/posts/delete"
		link, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		query.Set("url", link)
	case "pinboard.list_tags":
		path = "/tags/get"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.TrimPrefix(path, "/"), query),
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, token)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Pinboard"), secret, token)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinboard returned invalid JSON.")
	}
	result, err := pinboardNormalizeOutput(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, token)
	}
	return result, nil
}

func pinboardNormalizeOutput(action string, payload any) (any, error) {
	switch action {
	case "pinboard.get_last_update":
		record, err := pinboardObject(payload, "Pinboard update response")
		if err != nil {
			return nil, err
		}
		updateTime, _ := record["update_time"].(string)
		if updateTime == "" {
			updateTime, _ = record["time"].(string)
		}
		if updateTime == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pinboard update response is missing update time.")
		}
		return map[string]any{"updateTime": updateTime}, nil
	case "pinboard.add_bookmark", "pinboard.delete_bookmark":
		record, err := pinboardObject(payload, "Pinboard result response")
		if err != nil {
			return nil, err
		}
		code, _ := record["result_code"].(string)
		if code == "" {
			code, _ = record["code"].(string)
		}
		if code == "" {
			code, _ = record["result"].(string)
		}
		if code == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Pinboard result response is missing result code.")
		}
		if code != "done" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", code)
		}
		return map[string]any{"resultCode": code}, nil
	case "pinboard.list_tags":
		record, err := pinboardObject(payload, "Pinboard tags response")
		if err != nil {
			return nil, err
		}
		value, exists := record["tags"]
		if !exists {
			value = payload
		}
		out := make([]any, 0)
		if items, ok := value.([]any); ok {
			for _, item := range items {
				entry, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Pinboard tag must be an object.")
				}
				tag, _ := entry["tag"].(string)
				if tag == "" {
					tag, _ = entry["name"].(string)
				}
				count, err := pinboardNumber(entry["count"], "Pinboard tag count")
				if err != nil {
					return nil, err
				}
				out = append(out, map[string]any{"tag": tag, "count": count})
			}
			return map[string]any{"tags": out}, nil
		}
		counts, err := pinboardObject(value, "Pinboard tags response")
		if err != nil {
			return nil, err
		}
		for tag, raw := range counts {
			count, err := pinboardNumber(raw, "Pinboard tag count")
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{"tag": tag, "count": count})
		}
		return map[string]any{"tags": out}, nil
	default:
		var rawPosts any
		var date, user any
		if items, ok := payload.([]any); ok {
			rawPosts = items
		} else {
			record, err := pinboardObject(payload, "Pinboard bookmark response")
			if err != nil {
				return nil, err
			}
			rawPosts = record["posts"]
			if rawPosts == nil {
				rawPosts = record["post"]
			}
			if text, ok := record["date"].(string); ok {
				date = text
			} else if text, ok := record["dt"].(string); ok {
				date = text
			}
			user = record["user"]
		}
		var list []any
		if rawPosts != nil {
			items, ok := rawPosts.([]any)
			if !ok {
				items = []any{rawPosts}
			}
			list = make([]any, 0, len(items))
			for _, item := range items {
				bookmark, err := pinboardNormalizeBookmark(item)
				if err != nil {
					return nil, err
				}
				list = append(list, bookmark)
			}
		}
		return providers.ProviderCompactMap(map[string]any{
			"bookmarks": list,
			"date":      date,
			"user":      user,
		}), nil
	}
}

func pinboardNormalizeBookmark(value any) (map[string]any, error) {
	record, err := pinboardObject(value, "Pinboard bookmark")
	if err != nil {
		return nil, err
	}
	link, _ := record["href"].(string)
	if link == "" {
		link, _ = record["url"].(string)
	}
	if link == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Pinboard bookmark is missing url.")
	}
	title, _ := record["description"].(string)
	if title == "" {
		title, _ = record["title"].(string)
	}
	if title == "" {
		title = link
	}
	tags := make([]any, 0)
	switch raw := record["tags"].(type) {
	case []any:
		for _, item := range raw {
			if text, ok := item.(string); ok && text != "" {
				tags = append(tags, text)
			}
		}
	case string:
		for _, text := range strings.Fields(raw) {
			tags = append(tags, text)
		}
	}
	return providers.ProviderCompactMap(map[string]any{
		"url":         link,
		"title":       title,
		"description": providers.ProviderNullableString(record["extended"]),
		"tags":        tags,
		"createdAt":   providers.ProviderNullableString(record["time"]),
		"hash":        providers.ProviderNullableString(record["hash"]),
		"meta":        providers.ProviderNullableString(record["meta"]),
		"shared":      pinboardYesNoValue(record["shared"]),
		"toRead":      pinboardYesNoValue(record["toread"]),
		"others":      providers.ProviderNullableNumber(record["others"]),
	}), nil
}

func pinboardObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be a JSON object.", label)
	}
	return record, nil
}

func pinboardNumber(value any, label string) (float64, error) {
	switch typed := value.(type) {
	case float64:
		return typed, nil
	case string:
		var out float64
		if _, err := fmt.Sscan(typed, &out); err == nil {
			return out, nil
		}
	}
	return 0, contract.Errorf(contract.ErrProviderRequest, "%s must be a number.", label)
}

func pinboardYesNoValue(value any) any {
	switch typed := value.(type) {
	case bool:
		return typed
	case string:
		switch strings.ToLower(typed) {
		case "yes", "1", "true":
			return true
		case "no", "0", "false":
			return false
		}
	}
	return nil
}

func pinboardYesNo(input map[string]any, field string) (string, bool, error) {
	value, exists := input[field]
	if !exists || value == nil {
		return "", false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", field)
	}
	if flag {
		return "yes", true, nil
	}
	return "no", true, nil
}

func pinboardOptionalTag(input map[string]any, field string) (string, bool, error) {
	value, exists := input[field]
	if !exists || value == nil {
		return "", false, nil
	}
	return pinboardTag(value, field)
}

func pinboardTagQuery(input map[string]any, field string, max int) (string, bool, error) {
	value, exists := input[field]
	if !exists || value == nil {
		return "", false, nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", field)
	}
	if len(items) > max {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s can include at most %d tags.", field, max)
	}
	tags := make([]string, 0, len(items))
	for index, item := range items {
		tag, _, err := pinboardTag(item, field+"["+strconv.Itoa(index)+"]")
		if err != nil {
			return "", false, err
		}
		tags = append(tags, tag)
	}
	return strings.Join(tags, " "), true, nil
}

func pinboardTag(value any, field string) (string, bool, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", field)
	}
	if strings.Contains(text, ",") || strings.ContainsFunc(text, func(r rune) bool { return r == ' ' || r == '\t' || r == '\n' }) {
		return "", false, contract.Errorf(contract.ErrInvalidInput, "%s may not contain commas or whitespace.", field)
	}
	return text, true, nil
}
