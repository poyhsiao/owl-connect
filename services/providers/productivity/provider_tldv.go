package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tldvBaseURL = "https://pasta.tldv.io/v1alpha1"

type tldvExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTldvExecutor() *tldvExecutor {
	return &tldvExecutor{client: http.DefaultClient, baseURL: tldvBaseURL}
}

func (e *tldvExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "tl;dv", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var query map[string]string
	var body any
	switch req.ActionID {
	case "tldv.list_meetings":
		path = "/meetings"
		query = map[string]string{}
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, "query")); value != "" {
			query["query"] = value
		}
		for key, from := range map[string]string{"page": "page", "limit": "limit"} {
			if value, ok, err := providers.ProviderOptionalInt(input, from); err != nil {
				return nil, err
			} else if ok {
				query[key] = strconv.Itoa(value)
			}
		}
		for key, from := range map[string]string{"from": "from", "to": "to", "meetingType": "meetingType"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(input, from)); value != "" {
				query[key] = value
			}
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "onlyParticipated"); err != nil {
			return nil, err
		} else if ok {
			query["onlyParticipated"] = strconv.FormatBool(value)
		}
	case "tldv.get_meeting", "tldv.get_transcript", "tldv.get_notes":
		meetingID, err := providers.ProviderInputString(input, "meetingId")
		if err != nil {
			return nil, err
		}
		path = "/meetings/" + providers.JSEncode(meetingID)
		if req.ActionID == "tldv.get_transcript" {
			path += "/transcript"
		} else if req.ActionID == "tldv.get_notes" {
			path += "/notes"
		}
	case "tldv.import_meeting":
		method, path = http.MethodPost, "/meetings/import"
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		urlValue, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		body = providers.ProviderCompactMap(map[string]any{
			"name": name, "url": urlValue,
			"happenedAt": input["happenedAt"], "dryRun": input["dryRun"], "participants": input["participants"],
		})
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	if method == "" {
		method = http.MethodGet
	}
	queryValues := url.Values{}
	for key, value := range query {
		queryValues.Set(key, value)
	}
	call := providers.ProviderCall{Method: method, URL: providers.ProviderURL(e.baseURL, path, queryValues), Body: body}
	if body != nil {
		call.Headers = map[string]string{"content-type": "application/json"}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "tl;dv", auth, secret, call)
	if err != nil {
		return nil, err
	}

	return payload, nil
}
