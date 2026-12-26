package ai

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const firefliesBaseURL = "https://api.fireflies.ai"

var firefliesFormatModes = map[string]bool{"markdown": true, "plaintext": true}
var firefliesRoles = map[string]bool{"admin": true, "user": true}
var firefliesPrivacies = map[string]bool{
	"link": true, "owner": true, "participants": true, "teammatesandparticipants": true, "teammates": true,
}

type firefliesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFirefliesExecutor() *firefliesExecutor {
	return &firefliesExecutor{client: http.DefaultClient, baseURL: firefliesBaseURL}
}

type firefliesSpec struct {
	query      string
	variables  map[string]any
	outputKey  string
	requireKey string
	nestedKey  string
}

func (e *firefliesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fireflies", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	spec, err := firefliesActionSpec(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "fireflies.execute_graphql_query" {
		query, _ := req.Input["query"].(string)
		if !firefliesReadOnlyQuery(query) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "execute_graphql_query only allows read-only query operations.")
		}
		opName, _ := req.Input["operationName"].(string)
		variables, _ := req.Input["variables"].(map[string]any)
		response, err := e.graphql(ctx, auth.HeaderValue, secret, query, variables, opName)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"data":       response["data"],
			"errors":     response["errors"],
			"extensions": response["extensions"],
		}, nil
	}

	response, err := e.graphql(ctx, auth.HeaderValue, secret, spec.query, spec.variables, "")
	if err != nil {
		return nil, err
	}
	data, ok := response["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "fireflies graphql response did not include data.")
	}
	if spec.requireKey != "" {
		var value any
		object, ok := data[spec.requireKey].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fireflies %s returned empty payload.", spec.requireKey)
		}
		value = object
		if spec.nestedKey != "" {
			nested, ok := object[spec.nestedKey].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "fireflies %s returned empty payload.", spec.requireKey)
			}
			value = nested
		}
		return map[string]any{spec.outputKey: value}, nil
	}
	value := data[spec.outputKey]
	if value == nil {
		value = []any{}
	}
	return map[string]any{spec.outputKey: value}, nil
}

func (e *firefliesExecutor) graphql(ctx context.Context, headerValue, secret, query string, variables map[string]any, operationName string) (map[string]any, error) {
	body := map[string]any{"query": query}
	if len(variables) > 0 {
		body["variables"] = variables
	}
	if operationName != "" {
		body["operationName"] = operationName
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/graphql",
		Headers: map[string]string{"Authorization": headerValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := firefliesErrorMessage(payload)
		if message == "" {
			message = "fireflies graphql request failed with status " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "fireflies graphql returned invalid JSON.")
	}
	if errors, ok := object["errors"].([]any); ok && len(errors) > 0 {
		message := firefliesErrorMessage(object)
		if message == "" {
			message = "fireflies graphql request returned errors"
		}
		return nil, providers.ProviderStatusError(502, providers.ProviderRedactKey(message, secret))
	}
	if object["data"] == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "fireflies graphql response did not include data.")
	}

	return object, nil
}

func firefliesActionSpec(action string, input map[string]any) (firefliesSpec, error) {
	variables := map[string]any{}
	switch action {
	case "fireflies.get_current_user":
		return firefliesSpec{
			query:     `query GetCurrentUser($userId: String) { user(id: $userId) { user_id email name is_admin } }`,
			outputKey: "user", requireKey: "user",
		}, nil
	case "fireflies.get_user":
		id, err := providers.ProviderInputString(input, "user_id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `query GetUser($userId: String) { user(id: $userId) { user_id email name is_admin } }`,
			variables: map[string]any{"userId": id}, outputKey: "user", requireKey: "user",
		}, nil
	case "fireflies.list_users":
		return firefliesSpec{
			query:     `query ListUsers { users { user_id email name is_admin } }`,
			outputKey: "users",
		}, nil
	case "fireflies.list_channels":
		return firefliesSpec{
			query:     `query ListChannels { channels { id title is_private } }`,
			outputKey: "channels",
		}, nil
	case "fireflies.list_user_groups":
		firefliesOptional(variables, input, "mine")
		return firefliesSpec{
			query:     `query ListUserGroups($mine: Boolean) { user_groups(mine: $mine) { id name handle } }`,
			variables: variables, outputKey: "user_groups",
		}, nil
	case "fireflies.list_transcripts":
		if input["organizer_email"] != nil || input["participant_email"] != nil {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "Use organizers or participants instead of organizer_email or participant_email.")
		}
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil || (ok && (value < 1 || value > 50)) {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 50.")
		}
		firefliesOptional(variables, input, "skip", "limit", "title", "user_id", "from_date", "to_date", "host_email", "organizers", "participants", "channel_id")
		return firefliesSpec{
			query:     `query ListTranscripts($skip: Int, $limit: Int, $title: String, $user_id: String, $from_date: DateTime, $to_date: DateTime, $host_email: String, $organizers: [String!], $participants: [String!], $channel_id: String) { transcripts(skip: $skip, limit: $limit, title: $title, user_id: $user_id, fromDate: $from_date, toDate: $to_date, host_email: $host_email, organizers: $organizers, participants: $participants, channel_id: $channel_id) { id title date } }`,
			variables: variables, outputKey: "transcripts",
		}, nil
	case "fireflies.get_transcript":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `query GetTranscript($transcriptId: String!) { transcript(id: $transcriptId) { id title date } }`,
			variables: map[string]any{"transcriptId": id}, outputKey: "transcript", requireKey: "transcript",
		}, nil
	case "fireflies.list_bites":
		if input["mine"] == nil && input["my_team"] == nil && input["transcript_id"] == nil {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "Provide at least one of mine, my_team, or transcript_id.")
		}
		firefliesOptional(variables, input, "mine", "my_team", "transcript_id", "skip", "limit")
		return firefliesSpec{
			query:     `query ListBites($mine: Boolean, $my_team: Boolean, $transcript_id: ID, $skip: Int, $limit: Int) { bites(mine: $mine, my_team: $my_team, transcript_id: $transcript_id, skip: $skip, limit: $limit) { id name start_time end_time } }`,
			variables: variables, outputKey: "bites",
		}, nil
	case "fireflies.get_bite":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `query GetBite($id: ID!) { bite(id: $id) { id name start_time end_time } }`,
			variables: map[string]any{"id": id}, outputKey: "bite", requireKey: "bite",
		}, nil
	case "fireflies.create_bite":
		if _, err := providers.ProviderInputString(input, "transcript_id"); err != nil {
			return firefliesSpec{}, err
		}
		start, okStart, err := providers.ProviderOptionalNumber(input, "start_time")
		if err != nil || !okStart || start < 0 {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "start_time must be a non-negative number.")
		}
		end, okEnd, err := providers.ProviderOptionalNumber(input, "end_time")
		if err != nil || !okEnd || end < 0 || end <= start {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "end_time must be greater than start_time.")
		}
		if media, ok := input["media_type"].(string); ok && media != "" && media != "video" && media != "audio" {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "media_type must be video or audio.")
		}
		firefliesOptional(variables, input, "transcript_id", "start_time", "end_time", "name", "summary", "media_type", "privacies")
		return firefliesSpec{
			query:     `mutation CreateBite($transcript_id: ID!, $start_time: Float!, $end_time: Float!, $name: String, $summary: String, $media_type: String, $privacies: [String!]) { createBite(transcript_id: $transcript_id, start_time: $start_time, end_time: $end_time, name: $name, summary: $summary, media_type: $media_type, privacies: $privacies) { id name status } }`,
			variables: variables, outputKey: "bite", requireKey: "createBite",
		}, nil
	case "fireflies.list_ai_app_outputs":
		firefliesOptional(variables, input, "app_id", "transcript_id", "skip", "limit")
		return firefliesSpec{
			query:     `query ListAiAppOutputs($app_id: String, $transcript_id: String, $skip: Int, $limit: Int) { apps(app_id: $app_id, transcript_id: $transcript_id, skip: $skip, limit: $limit) { outputs { id title } } }`,
			variables: variables, outputKey: "outputs",
		}, nil
	case "fireflies.list_askfred_threads":
		firefliesOptional(variables, input, "transcript_id")
		return firefliesSpec{
			query:     `query ListAskFredThreads($transcript_id: String) { askfred_threads(transcript_id: $transcript_id) { id title } }`,
			variables: variables, outputKey: "askfred_threads",
		}, nil
	case "fireflies.get_askfred_thread":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `query GetAskFredThread($id: String!) { askfred_thread(id: $id) { id title messages { id } } }`,
			variables: map[string]any{"id": id}, outputKey: "askfred_thread", requireKey: "askfred_thread",
		}, nil
	case "fireflies.create_askfred_thread":
		if err := firefliesAskFredQuery(input); err != nil {
			return firefliesSpec{}, err
		}
		firefliesOptional(variables, input, "query", "transcript_id", "filters", "response_language", "format_mode")
		return firefliesSpec{
			query:     `mutation CreateAskFredThread($input: CreateAskFredThreadInput!) { createAskFredThread(input: $input) { message { id text } } }`,
			variables: map[string]any{"input": variables}, outputKey: "message", requireKey: "createAskFredThread", nestedKey: "message",
		}, nil
	case "fireflies.continue_askfred_thread":
		if err := firefliesAskFredQuery(input); err != nil {
			return firefliesSpec{}, err
		}
		if _, err := providers.ProviderInputString(input, "thread_id"); err != nil {
			return firefliesSpec{}, err
		}
		firefliesOptional(variables, input, "thread_id", "query", "response_language", "format_mode")
		return firefliesSpec{
			query:     `mutation ContinueAskFredThread($input: ContinueAskFredThreadInput!) { continueAskFredThread(input: $input) { message { id text } } }`,
			variables: map[string]any{"input": variables}, outputKey: "message", requireKey: "continueAskFredThread", nestedKey: "message",
		}, nil
	case "fireflies.delete_askfred_thread":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `mutation DeleteAskFredThread($id: String!) { deleteAskFredThread(id: $id) { id title } }`,
			variables: map[string]any{"id": id}, outputKey: "askfred_thread", requireKey: "deleteAskFredThread",
		}, nil
	case "fireflies.set_user_role":
		userID, err := providers.ProviderInputString(input, "user_id")
		if err != nil {
			return firefliesSpec{}, err
		}
		role, err := providers.ProviderInputString(input, "role")
		if err != nil {
			return firefliesSpec{}, err
		}
		if !firefliesRoles[role] {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "role must be admin or user.")
		}
		return firefliesSpec{
			query:     `mutation SetUserRole($user_id: String!, $role: Role!) { setUserRole(user_id: $user_id, role: $role) { user_id email name } }`,
			variables: map[string]any{"user_id": userID, "role": role}, outputKey: "user", requireKey: "setUserRole",
		}, nil
	case "fireflies.update_meeting_channel":
		if _, err := providers.ProviderInputString(input, "channel_id"); err != nil {
			return firefliesSpec{}, err
		}
		if _, ok := input["transcript_ids"].([]any); !ok {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "transcript_ids must be an array.")
		}
		firefliesOptional(variables, input, "transcript_ids", "channel_id")
		return firefliesSpec{
			query:     `mutation UpdateMeetingChannel($input: UpdateMeetingChannelInput!) { updateMeetingChannel(input: $input) { id title channels { id } } }`,
			variables: map[string]any{"input": variables}, outputKey: "updated_meetings",
		}, nil
	case "fireflies.update_meeting_privacy":
		if _, err := providers.ProviderInputString(input, "id"); err != nil {
			return firefliesSpec{}, err
		}
		privacy, err := providers.ProviderInputString(input, "privacy")
		if err != nil {
			return firefliesSpec{}, err
		}
		if !firefliesPrivacies[privacy] {
			return firefliesSpec{}, contract.Errorf(contract.ErrInvalidInput, "privacy is not a supported value.")
		}
		firefliesOptional(variables, input, "id", "privacy")
		return firefliesSpec{
			query:     `mutation UpdateMeetingPrivacy($input: UpdateMeetingPrivacyInput!) { updateMeetingPrivacy(input: $input) { id title privacy } }`,
			variables: map[string]any{"input": variables}, outputKey: "meeting", requireKey: "updateMeetingPrivacy",
		}, nil
	case "fireflies.update_meeting_title":
		if _, err := providers.ProviderInputString(input, "id"); err != nil {
			return firefliesSpec{}, err
		}
		if _, err := providers.ProviderInputString(input, "title"); err != nil {
			return firefliesSpec{}, err
		}
		firefliesOptional(variables, input, "id", "title")
		return firefliesSpec{
			query:     `mutation UpdateMeetingTitle($input: UpdateMeetingTitleInput!) { updateMeetingTitle(input: $input) { id title } }`,
			variables: map[string]any{"input": variables}, outputKey: "meeting", requireKey: "updateMeetingTitle",
		}, nil
	case "fireflies.delete_transcript":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{
			query:     `mutation DeleteTranscript($id: String!) { deleteTranscript(id: $id) { id title } }`,
			variables: map[string]any{"id": id}, outputKey: "deleted_transcript", requireKey: "deleteTranscript",
		}, nil
	case "fireflies.execute_graphql_query":
		if _, err := providers.ProviderInputString(input, "query"); err != nil {
			return firefliesSpec{}, err
		}
		return firefliesSpec{}, nil
	default:
		return firefliesSpec{}, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func firefliesReadOnlyQuery(query string) bool {
	cleaned := strings.TrimSpace(query)
	for strings.HasPrefix(cleaned, "#") {
		if index := strings.IndexByte(cleaned, '\n'); index >= 0 {
			cleaned = strings.TrimSpace(cleaned[index+1:])
		} else {
			return false
		}
	}
	if strings.HasPrefix(cleaned, "mutation") || strings.HasPrefix(cleaned, "subscription") {
		return false
	}
	lower := strings.ToLower(cleaned)
	if strings.Contains(lower, "mutation") || strings.Contains(lower, "subscription") {
		return false
	}

	return strings.HasPrefix(cleaned, "query") || strings.HasPrefix(cleaned, "{")
}

func firefliesOptional(variables, input map[string]any, keys ...string) {
	for _, key := range keys {
		if value := input[key]; value != nil {
			variables[key] = value
		}
	}
}

func firefliesAskFredQuery(input map[string]any) error {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return err
	}
	if len(query) > 2000 {
		return contract.Errorf(contract.ErrInvalidInput, "query must be at most 2000 characters.")
	}
	if mode := providers.ProviderOptionalString(input, "format_mode"); mode != "" && !firefliesFormatModes[mode] {
		return contract.Errorf(contract.ErrInvalidInput, "format_mode must be markdown or plaintext.")
	}

	return nil
}

func firefliesErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if list, ok := object["errors"].([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if message, ok := first["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	for _, key := range []string{"message", "error"} {
		if value, ok := object[key].(string); ok && value != "" {
			return value
		}
	}

	return ""
}
