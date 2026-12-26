package comms

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const gleapAPIBaseURL = "https://api.gleap.io/v3"

type gleapExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGleapExecutor() *gleapExecutor {
	return &gleapExecutor{client: http.DefaultClient, baseURL: gleapAPIBaseURL}
}

var gleapActionSpecs = map[string]providers.ActionSpec{
	"gleap.create_contact":             {Method: http.MethodPost, Path: "/sessions", Body: []providers.ActionField{{Name: "userId", Input: "userId", Kind: providers.ActionRaw}, {Name: "email", Input: "email", Kind: providers.ActionRaw}, {Name: "name", Input: "name", Kind: providers.ActionRaw}, {Name: "phone", Input: "phone", Kind: providers.ActionRaw}, {Name: "avatar", Input: "avatar", Kind: providers.ActionRaw}, {Name: "companyId", Input: "companyId", Kind: providers.ActionRaw}, {Name: "companyName", Input: "companyName", Kind: providers.ActionRaw}, {Name: "plan", Input: "plan", Kind: providers.ActionRaw}, {Name: "value", Input: "value", Kind: providers.ActionRaw}, {Name: "tags", Input: "tags", Kind: providers.ActionRaw}, {Name: "blocked", Input: "blocked", Kind: providers.ActionRaw}, {Name: "unsubscribed", Input: "unsubscribed", Kind: providers.ActionRaw}, {Name: "customData", Input: "customData", Kind: providers.ActionRaw}, {Name: "eventData", Input: "eventData", Kind: providers.ActionRaw}}},
	"gleap.create_ticket":              {Method: http.MethodPost, Path: "/tickets", Body: []providers.ActionField{{Name: "title", Input: "title", Required: true}, {Name: "priority", Input: "priority", Enum: []string{"LOW", "MEDIUM", "HIGH"}}, {Name: "type", Input: "type", Kind: providers.ActionRaw}, {Name: "status", Input: "status", Kind: providers.ActionRaw}, {Name: "description", Input: "description", Kind: providers.ActionRaw}, {Name: "plainContent", Input: "plainContent", Kind: providers.ActionRaw}, {Name: "session", Input: "session", Kind: providers.ActionRaw}, {Name: "processingUser", Input: "processingUser", Kind: providers.ActionRaw}, {Name: "processingTeam", Input: "processingTeam", Kind: providers.ActionRaw}, {Name: "tags", Input: "tags", Kind: providers.ActionRaw}, {Name: "formData", Input: "formData", Kind: providers.ActionRaw}, {Name: "customData", Input: "customData", Kind: providers.ActionRaw}, {Name: "attributes", Input: "attributes", Kind: providers.ActionRaw}, {Name: "attachments", Input: "attachments", Kind: providers.ActionRaw}, {Name: "archived", Input: "archived", Kind: providers.ActionRaw}, {Name: "isSpam", Input: "isSpam", Kind: providers.ActionRaw}, {Name: "preventAutoReply", Input: "preventAutoReply", Kind: providers.ActionRaw}}},
	"gleap.create_ticket_with_message": {Method: http.MethodPost, Path: "/tickets/compose", Body: []providers.ActionField{{Name: "type", Input: "type", Required: true}, {Name: "title", Input: "title", Required: true}, {Name: "message", Input: "message", Kind: providers.ActionRaw}, {Name: "priority", Input: "priority", Kind: providers.ActionRaw}, {Name: "status", Input: "status", Kind: providers.ActionRaw}, {Name: "processingUser", Input: "processingUser", Kind: providers.ActionRaw}, {Name: "processingTeam", Input: "processingTeam", Kind: providers.ActionRaw}, {Name: "tags", Input: "tags", Kind: providers.ActionRaw}, {Name: "session", Input: "session", Kind: providers.ActionRaw}, {Name: "email", Input: "email", Kind: providers.ActionRaw}, {Name: "formData", Input: "formData", Kind: providers.ActionRaw}, {Name: "preventAutoReply", Input: "preventAutoReply", Kind: providers.ActionRaw}}},
	"gleap.delete_ticket":              {Method: http.MethodDelete, Path: "/tickets/{ticketId}"},
	"gleap.get_contact_by_user_id":     {Method: http.MethodGet, Path: "/sessions/by-user-id/{userId}"},
	"gleap.get_current_user":           {Method: http.MethodGet, Path: "/users/me"},
	"gleap.get_ticket":                 {Method: http.MethodGet, Path: "/tickets/{ticketId}"},
	"gleap.list_contacts":              {Method: http.MethodGet, Path: "/sessions"},
	"gleap.list_tickets":               {Method: http.MethodGet, Path: "/tickets", Query: []providers.ActionField{{Name: "type", Input: "type"}, {Name: "status", Input: "status"}, {Name: "priority", Input: "priority"}, {Name: "archived", Input: "archived", Kind: providers.ActionBool}, {Name: "ignoreArchived", Input: "ignoreArchived", Kind: providers.ActionBool}, {Name: "isSpam", Input: "isSpam", Kind: providers.ActionBool}, {Name: "sort", Input: "sort", Enum: []string{"createdAt", "-createdAt", "priority", "-priority", "-updatedAt"}}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}, {Name: "skip", Input: "skip", Kind: providers.ActionInt}, {Name: "filters", Input: "filters"}}},
	"gleap.update_contact":             {Method: http.MethodPut, Path: "/sessions/{sessionId}", Body: []providers.ActionField{{Name: "userId", Input: "userId", Kind: providers.ActionRaw}, {Name: "email", Input: "email", Kind: providers.ActionRaw}, {Name: "name", Input: "name", Kind: providers.ActionRaw}, {Name: "phone", Input: "phone", Kind: providers.ActionRaw}, {Name: "avatar", Input: "avatar", Kind: providers.ActionRaw}, {Name: "companyId", Input: "companyId", Kind: providers.ActionRaw}, {Name: "companyName", Input: "companyName", Kind: providers.ActionRaw}, {Name: "plan", Input: "plan", Kind: providers.ActionRaw}, {Name: "value", Input: "value", Kind: providers.ActionRaw}, {Name: "tags", Input: "tags", Kind: providers.ActionRaw}, {Name: "blocked", Input: "blocked", Kind: providers.ActionRaw}, {Name: "unsubscribed", Input: "unsubscribed", Kind: providers.ActionRaw}, {Name: "customData", Input: "customData", Kind: providers.ActionRaw}, {Name: "eventData", Input: "eventData", Kind: providers.ActionRaw}}},
	"gleap.update_ticket":              {Method: http.MethodPut, Path: "/tickets/{ticketId}", Body: []providers.ActionField{{Name: "priority", Input: "priority", Enum: []string{"LOW", "MEDIUM", "HIGH"}}, {Name: "title", Input: "title", Kind: providers.ActionRaw}, {Name: "type", Input: "type", Kind: providers.ActionRaw}, {Name: "status", Input: "status", Kind: providers.ActionRaw}, {Name: "description", Input: "description", Kind: providers.ActionRaw}, {Name: "plainContent", Input: "plainContent", Kind: providers.ActionRaw}, {Name: "session", Input: "session", Kind: providers.ActionRaw}, {Name: "processingUser", Input: "processingUser", Kind: providers.ActionRaw}, {Name: "processingTeam", Input: "processingTeam", Kind: providers.ActionRaw}, {Name: "tags", Input: "tags", Kind: providers.ActionRaw}, {Name: "formData", Input: "formData", Kind: providers.ActionRaw}, {Name: "customData", Input: "customData", Kind: providers.ActionRaw}, {Name: "attributes", Input: "attributes", Kind: providers.ActionRaw}, {Name: "attachments", Input: "attachments", Kind: providers.ActionRaw}, {Name: "archived", Input: "archived", Kind: providers.ActionRaw}, {Name: "isSpam", Input: "isSpam", Kind: providers.ActionRaw}, {Name: "preventAutoReply", Input: "preventAutoReply", Kind: providers.ActionRaw}}},
}

func (e *gleapExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := gleapActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		providers.APIKeyCredential
		ProjectID string `json:"projectId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gleap Connection credential must be JSON with an apiKey and projectId.")
	}
	if strings.TrimSpace(credential.ProjectID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gleap Connection credential needs a projectId.")
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gleap", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "gleap.create_contact" && providers.ProviderOptionalString(req.Input, "userId") == "" && providers.ProviderOptionalString(req.Input, "email") == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "userId or email is required.")
	}
	if req.ActionID == "gleap.update_contact" && len(spec.Body) > 0 {
		found := false
		for _, field := range spec.Body {
			if _, ok := req.Input[field.Input]; ok {
				found = true
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one contact field is required.")
		}
	}
	if req.ActionID == "gleap.update_ticket" {
		found := false
		for _, field := range spec.Body {
			if _, ok := req.Input[field.Input]; ok {
				found = true
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "at least one ticket field is required.")
		}
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input,
		map[string]string{auth.HeaderName: auth.HeaderValue, "Project": credential.ProjectID}, secret)

}
