package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const manatalBaseURL = "https://api.manatal.com/open/v3"

type manatalResource struct {
	path       string
	collection string
	singular   string
	idField    string
	queryKeys  []string
	bodyKeys   map[string]string
}

var manatalResources = map[string]manatalResource{
	"candidate": {
		path: "candidates", collection: "candidates", singular: "candidate", idField: "candidateId",
		queryKeys: []string{
			"id", "fullName", "creatorId", "ownerId", "sourceType", "email", "phoneNumber", "gender",
			"birthDateGte", "birthDateLte", "address", "latestDegree", "latestUniversity", "currentCompany",
			"currentPosition", "description", "externalId", "candidateTags", "candidateIndustries",
			"candidateLocation", "createdAtGte", "createdAtLte", "updatedAtGte", "updatedAtLte",
		},
		bodyKeys: map[string]string{
			"externalId": "external_id", "fullName": "full_name", "owner": "owner", "sourceType": "source_type",
			"sourceOther": "source_other", "consent": "consent", "email": "email", "phoneNumber": "phone_number",
			"gender": "gender", "birthDate": "birth_date", "address": "address", "zipcode": "zipcode",
			"latestDegree": "latest_degree", "latestUniversity": "latest_university",
			"currentCompany": "current_company", "currentDepartment": "current_department",
			"currentPosition": "current_position", "description": "description", "customFields": "custom_fields",
		},
	},
	"job": {
		path: "jobs", collection: "jobs", singular: "job", idField: "jobId",
		queryKeys: []string{
			"id", "organizationId", "positionName", "headcount", "creatorId", "ownerId", "address",
			"status", "frequency", "city", "state", "contractDetails", "isPublished", "isRemote",
			"externalId", "openAtGte", "openAtLte", "closeAtGte", "closeAtLte",
			"createdAtGte", "createdAtLte", "updatedAtGte", "updatedAtLte",
		},
		bodyKeys: map[string]string{
			"externalId": "external_id", "organization": "organization", "positionName": "position_name",
			"description": "description", "expectedCloseAt": "expected_close_at", "headcount": "headcount",
			"salaryMin": "salary_min", "isSalaryVisible": "is_salary_visible", "salaryMax": "salary_max",
			"frequency": "frequency", "currency": "currency", "industry": "industry", "owner": "owner",
			"address": "address", "city": "city", "state": "state", "country": "country", "zipcode": "zipcode",
			"contractDetails": "contract_details", "isPublished": "is_published", "isRemote": "is_remote",
			"status": "status", "customFields": "custom_fields",
			"isPinnedInCareerPage": "is_pinned_in_career_page",
		},
	},
	"organization": {
		path: "organizations", collection: "organizations", singular: "organization", idField: "organizationId",
		queryKeys: []string{
			"id", "name", "creatorId", "ownerId", "address", "website", "isPublic", "isVisible",
			"externalId", "createdAtGte", "createdAtLte", "updatedAtGte", "updatedAtLte",
		},
		bodyKeys: map[string]string{
			"externalId": "external_id", "name": "name", "owner": "owner", "address": "address",
			"website": "website", "description": "description", "isPublic": "is_public",
			"isVisible": "is_visible", "customFields": "custom_fields",
		},
	},
	"match": {
		path: "matches", collection: "matches", singular: "match", idField: "matchId",
		queryKeys: []string{
			"ordering", "externalId", "stageIn", "hiredAtGte", "hiredAtLte", "submittedAtGte",
			"submittedAtLte", "interviewAtGte", "interviewAtLte", "offerAtGte", "offerAtLte",
			"droppedAtGte", "droppedAtLte", "createdAtGte", "createdAtLte", "updatedAtGte", "updatedAtLte",
		},
		bodyKeys: map[string]string{
			"externalId": "external_id", "owner": "owner", "job": "job", "candidate": "candidate",
			"customFields": "custom_fields", "isActive": "is_active", "hiredAt": "hired_at",
			"submittedAt": "submitted_at", "interviewAt": "interview_at", "offerAt": "offer_at",
			"droppedAt": "dropped_at",
		},
	},
}

var manatalQueryKeys = map[string]string{
	"pageSize": "page_size", "fullName": "full_name", "creatorId": "creator_id", "ownerId": "owner_id",
	"sourceType": "source_type", "phoneNumber": "phone_number", "birthDateGte": "birth_date__gte",
	"birthDateLte": "birth_date__lte", "latestDegree": "latest_degree", "latestUniversity": "latest_university",
	"currentCompany": "current_company", "currentPosition": "current_position", "externalId": "external_id",
	"candidateTags": "candidate_tags", "candidateIndustries": "candidate_industries",
	"candidateLocation": "candidate_location", "organizationId": "organization_id",
	"positionName": "position_name", "contractDetails": "contract_details", "isPublished": "is_published",
	"isRemote": "is_remote", "openAtGte": "open_at__gte", "openAtLte": "open_at__lte",
	"closeAtGte": "close_at__gte", "closeAtLte": "close_at__lte", "isPublic": "is_public",
	"isVisible": "is_visible", "stageIn": "stage__in", "hiredAtGte": "hired_at__gte",
	"hiredAtLte": "hired_at__lte", "submittedAtGte": "submitted_at__gte",
	"submittedAtLte": "submitted_at__lte", "interviewAtGte": "interview_at__gte",
	"interviewAtLte": "interview_at__lte", "offerAtGte": "offer_at__gte", "offerAtLte": "offer_at__lte",
	"droppedAtGte": "dropped_at__gte", "droppedAtLte": "dropped_at__lte",
	"createdAtGte": "created_at__gte", "createdAtLte": "created_at__lte",
	"updatedAtGte": "updated_at__gte", "updatedAtLte": "updated_at__lte",
}

var manatalActionResources = map[string]struct {
	resource manatalResource
	op       string
}{
	"manatal.list_candidates":     {manatalResources["candidate"], "list"},
	"manatal.get_candidate":       {manatalResources["candidate"], "get"},
	"manatal.create_candidate":    {manatalResources["candidate"], "create"},
	"manatal.update_candidate":    {manatalResources["candidate"], "update"},
	"manatal.list_jobs":           {manatalResources["job"], "list"},
	"manatal.get_job":             {manatalResources["job"], "get"},
	"manatal.create_job":          {manatalResources["job"], "create"},
	"manatal.update_job":          {manatalResources["job"], "update"},
	"manatal.list_organizations":  {manatalResources["organization"], "list"},
	"manatal.get_organization":    {manatalResources["organization"], "get"},
	"manatal.create_organization": {manatalResources["organization"], "create"},
	"manatal.update_organization": {manatalResources["organization"], "update"},
	"manatal.list_matches":        {manatalResources["match"], "list"},
	"manatal.get_match":           {manatalResources["match"], "get"},
	"manatal.create_match":        {manatalResources["match"], "create"},
	"manatal.update_match":        {manatalResources["match"], "update"},
}

type manatalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewManatalExecutor() *manatalExecutor {
	return &manatalExecutor{client: http.DefaultClient, baseURL: manatalBaseURL}
}

func (e *manatalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := manatalActionResources[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Manatal", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Method:  http.MethodGet,
		URL:     e.baseURL + "/" + spec.resource.path + "/",
	}
	switch spec.op {
	case "list":
		query := url.Values{}
		for _, field := range append([]string{"page", "pageSize"}, spec.resource.queryKeys...) {
			if value := req.Input[field]; value != nil {
				queryKey := field
				if mapped, ok := manatalQueryKeys[field]; ok {
					queryKey = mapped
				}
				query.Set(queryKey, providers.ProviderQueryString(value))
			}
		}
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	case "get", "update":
		id, ok, err := providers.ProviderOptionalInt(req.Input, spec.resource.idField)
		if err != nil || !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", spec.resource.idField)
		}
		call.URL += strconv.Itoa(id) + "/"
		if spec.op == "update" {
			call.Method = http.MethodPatch
			call.Body = manatalRenameBody(req.Input, spec.resource.bodyKeys)
		}
	case "create":
		call.Method = http.MethodPost
		call.Body = manatalRenameBody(req.Input, spec.resource.bodyKeys)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Manatal", secret, false)
	if err != nil {
		return nil, err
	}
	body, err := providers.ProviderJSONObject(raw, "Manatal response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if spec.op == "list" {
		results, ok := body["results"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Manatal returned an invalid result list.")
		}
		return map[string]any{
			spec.resource.collection: results,
			"count":                  body["count"],
			"next":                   body["next"],
			"previous":               body["previous"],
			"raw":                    body,
		}, nil
	}

	return map[string]any{spec.resource.singular: body, "raw": body}, nil
}

func manatalRenameBody(input map[string]any, keys map[string]string) map[string]any {
	body := make(map[string]any, len(keys))
	for inputKey, outputKey := range keys {
		if value := input[inputKey]; value != nil {
			body[outputKey] = value
		}
	}

	return body
}
