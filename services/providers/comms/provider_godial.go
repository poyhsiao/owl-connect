package comms

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
)

const godialAPIBaseURL = "https://enterprise.godial.cc"

type godialExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoDialExecutor() *godialExecutor {
	return &godialExecutor{client: http.DefaultClient, baseURL: godialAPIBaseURL}
}

var godialActionSpecs = map[string]providers.ActionSpec{
	"godial.create_contact":        {Method: http.MethodPost, Path: "/meta/api/externals/contact/add", Body: []providers.ActionField{{Name: "phone", Input: "phone", Required: true}, {Name: "listId", Input: "listId", Required: true}, {Name: "name", Input: "name"}, {Name: "email", Input: "email"}, {Name: "secondPhone", Input: "secondPhone"}, {Name: "companyName", Input: "companyName"}, {Name: "note", Input: "note"}, {Name: "remarks", Input: "remarks"}, {Name: "extra", Input: "extra"}, {Name: "assignmentMode", Input: "assignmentMode", Enum: []string{"default", "roundrobin"}}, {Name: "accountsId", Input: "assignedAccountId", Kind: providers.ActionRawString}, {Name: "source", Input: "source"}, {Name: "address", Input: "address"}}, FormBody: true},
	"godial.get_contact":           {Method: http.MethodGet, Path: "/meta/api/externals/contact/{contactId}/view"},
	"godial.list_accounts":         {Method: http.MethodGet, Path: "/meta/api/externals/accounts/list"},
	"godial.list_contacts_in_list": {Method: http.MethodGet, Path: "/meta/api/externals/contact/list/{listId}"},
	"godial.list_lists":            {Method: http.MethodGet, Path: "/meta/api/externals/lists/list"},
}

func (e *godialExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := godialActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "GoDial", providers.APIKeyQuery("access_token"))
	if err != nil {
		return nil, err
	}
	specCopy := spec
	specCopy.Query = append([]providers.ActionField{{Name: auth.QueryName, Kind: providers.ActionConst, Const: auth.QueryValue}}, spec.Query...)
	if req.ActionID == "godial.create_contact" {
		if fields, ok := req.Input["customFields"]; ok {
			raw, err := json.Marshal(fields)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "customFields must be JSON serializable.")
			}
			specCopy.Body = append(specCopy.Body, providers.ActionField{Name: "customFields", Kind: providers.ActionConst, Const: string(raw)})
		}
		if fields, ok := req.Input["sourceMarketing"]; ok {
			raw, err := json.Marshal(fields)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sourceMarketing must be JSON serializable.")
			}
			specCopy.Body = append(specCopy.Body, providers.ActionField{Name: "source_marketing", Kind: providers.ActionConst, Const: string(raw)})
		}
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, specCopy, req.Input, nil, secret)

}
