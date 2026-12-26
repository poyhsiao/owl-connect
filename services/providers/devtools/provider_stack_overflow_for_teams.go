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

const stackOverflowForTeamsBaseURL = "https://api.stackoverflowteams.com/v3/"

type stackOverflowForTeamsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStackOverflowForTeamsExecutor() *stackOverflowForTeamsExecutor {
	return &stackOverflowForTeamsExecutor{client: http.DefaultClient, baseURL: stackOverflowForTeamsBaseURL}
}

func (e *stackOverflowForTeamsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "Stack Internal", true)
	if err != nil {
		return nil, err
	}
	var credential map[string]any
	_ = json.Unmarshal([]byte(req.Credentials), &credential)
	team, _ := credential["team"].(string)
	team = strings.TrimSpace(team)
	if team == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Stack Internal Connection credential needs a team slug.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path, query, excluded, single := "", url.Values{}, map[string]bool{}, ""
	switch req.ActionID {
	case "stack_overflow_for_teams.search":
		path = "search"
	case "stack_overflow_for_teams.list_questions":
		path = "questions"
	case "stack_overflow_for_teams.get_question":
		questionID, err := stackOverflowPositiveInt(input, "questionId")
		if err != nil {
			return nil, err
		}
		path, single, excluded = "questions/"+strconv.Itoa(questionID), "question", map[string]bool{"questionId": true}
	case "stack_overflow_for_teams.list_answers":
		questionID, err := stackOverflowPositiveInt(input, "questionId")
		if err != nil {
			return nil, err
		}
		path, excluded = "questions/"+strconv.Itoa(questionID)+"/answers", map[string]bool{"questionId": true}
	case "stack_overflow_for_teams.list_tags":
		path = "tags"
	case "stack_overflow_for_teams.get_current_user":
		path, single = "users/me", "user"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query = url.Values{}
	for key, value := range input {
		if excluded[key] || value == nil {
			continue
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	endpoint := strings.TrimRight(e.baseURL, "/") + "/teams/" + url.PathEscape(team) + "/" + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     endpoint,
		Headers: map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = "Stack Internal request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if single != "" {
		return map[string]any{single: payload}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Stack Internal response must be an object.")
	}
	return record, nil
}

func stackOverflowPositiveInt(input map[string]any, name string) (int, error) {
	value, err := providers.ProviderRequiredInt(input, name)
	if err != nil {
		return 0, err
	}
	return value, nil
}
