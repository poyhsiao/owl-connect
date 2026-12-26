package productivity

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
)

const greenhouseAPIBaseURL = "https://harvest.greenhouse.io/v1"

type greenhouseExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGreenhouseExecutor() *greenhouseExecutor {
	return &greenhouseExecutor{client: http.DefaultClient, baseURL: greenhouseAPIBaseURL}
}

var greenhouseActionSpecs = map[string]providers.ActionSpec{
	"greenhouse.add_candidate_note": {Method: http.MethodPost, Path: "/candidates/{candidateId}/activity_feed/notes", Body: []providers.ActionField{{Name: "body", Input: "body", Required: true}, {Name: "visibility", Input: "visibility", Enum: []string{"admin_only", "private", "public"}}}},
	"greenhouse.get_application":    {Method: http.MethodGet, Path: "/applications/{id}"},
	"greenhouse.get_candidate":      {Method: http.MethodGet, Path: "/candidates/{id}"},
	"greenhouse.get_job":            {Method: http.MethodGet, Path: "/jobs/{id}"},
	"greenhouse.list_applications":  {Method: http.MethodGet, Path: "/applications", Query: []providers.ActionField{{Name: "per_page", Input: "perPage", Kind: providers.ActionInt}, {Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "skip_count", Input: "skipCount", Kind: providers.ActionBool}, {Name: "created_before", Input: "createdBefore"}, {Name: "created_after", Input: "createdAfter"}, {Name: "updated_before", Input: "updatedBefore"}, {Name: "updated_after", Input: "updatedAfter"}, {Name: "status", Input: "status", Enum: []string{"open", "closed", "draft"}}, {Name: "requisition_id", Input: "requisitionId"}, {Name: "opening_id", Input: "openingId"}, {Name: "department_id", Input: "departmentId", Kind: providers.ActionInt}, {Name: "external_department_id", Input: "externalDepartmentId"}, {Name: "job_id", Input: "jobId", Kind: providers.ActionInt}, {Name: "email", Input: "email"}, {Name: "candidate_id", Input: "candidateId", Kind: providers.ActionInt}}},
	"greenhouse.list_candidates":    {Method: http.MethodGet, Path: "/candidates", Query: []providers.ActionField{{Name: "per_page", Input: "perPage", Kind: providers.ActionInt}, {Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "skip_count", Input: "skipCount", Kind: providers.ActionBool}, {Name: "created_before", Input: "createdBefore"}, {Name: "created_after", Input: "createdAfter"}, {Name: "updated_before", Input: "updatedBefore"}, {Name: "updated_after", Input: "updatedAfter"}, {Name: "status", Input: "status", Enum: []string{"open", "closed", "draft"}}, {Name: "requisition_id", Input: "requisitionId"}, {Name: "opening_id", Input: "openingId"}, {Name: "department_id", Input: "departmentId", Kind: providers.ActionInt}, {Name: "external_department_id", Input: "externalDepartmentId"}, {Name: "job_id", Input: "jobId", Kind: providers.ActionInt}, {Name: "email", Input: "email"}, {Name: "candidate_id", Input: "candidateId", Kind: providers.ActionInt}, {Name: "candidate_ids", Input: "candidateIds", Kind: providers.ActionCSV}}},
	"greenhouse.list_jobs":          {Method: http.MethodGet, Path: "/jobs", Query: []providers.ActionField{{Name: "per_page", Input: "perPage", Kind: providers.ActionInt}, {Name: "page", Input: "page", Kind: providers.ActionInt}, {Name: "skip_count", Input: "skipCount", Kind: providers.ActionBool}, {Name: "created_before", Input: "createdBefore"}, {Name: "created_after", Input: "createdAfter"}, {Name: "updated_before", Input: "updatedBefore"}, {Name: "updated_after", Input: "updatedAfter"}, {Name: "status", Input: "status", Enum: []string{"open", "closed", "draft"}}, {Name: "requisition_id", Input: "requisitionId"}, {Name: "opening_id", Input: "openingId"}, {Name: "department_id", Input: "departmentId", Kind: providers.ActionInt}, {Name: "external_department_id", Input: "externalDepartmentId"}, {Name: "job_id", Input: "jobId", Kind: providers.ActionInt}, {Name: "email", Input: "email"}, {Name: "candidate_id", Input: "candidateId", Kind: providers.ActionInt}}},
}

func (e *greenhouseExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := greenhouseActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Greenhouse", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if req.ActionID == "greenhouse.add_candidate_note" {
		if onBehalf := providers.ProviderOptionalString(req.Input, "onBehalfOfUserId"); onBehalf != "" {
			headers["on-behalf-of"] = onBehalf
		}
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, spec, req.Input, headers, secret)

}
