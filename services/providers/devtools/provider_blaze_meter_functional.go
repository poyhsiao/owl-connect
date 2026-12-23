package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
)

// blazeMeterFunctionalExecutor implements the BlazeMeter Functional
// multi-test actions.
type blazeMeterFunctionalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBlazeMeterFunctionalExecutor() *blazeMeterFunctionalExecutor {
	return &blazeMeterFunctionalExecutor{client: http.DefaultClient, baseURL: blazeMeterAPIBaseURL}
}

func (e *blazeMeterFunctionalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	request := blazeMeterRequest{strict: true}
	query := url.Values{}
	switch req.ActionID {
	case "blaze_meter_functional.list_multi_tests":
		request.path = "/multi-tests"
		workspaceID, _, err := blazeMeterPositiveInt(req.Input, "workspaceId", true)
		if err != nil {
			return nil, err
		}
		query.Set("workspaceId", strconv.Itoa(workspaceID))
		if projectID, ok, err := blazeMeterPositiveInt(req.Input, "projectId", false); err != nil {
			return nil, err
		} else if ok {
			query.Set("projectId", strconv.Itoa(projectID))
		}
		if err := blazeMeterSetPagination(query, req.Input); err != nil {
			return nil, err
		}
	case "blaze_meter_functional.get_multi_test":
		collectionID, _, err := blazeMeterNonNegativeInt(req.Input, "collectionId", true)
		if err != nil {
			return nil, err
		}
		request.path = "/multi-tests/" + strconv.Itoa(collectionID)
		if populateTests, ok, err := blazeMeterOptionalBool(req.Input, "populateTests"); err != nil {
			return nil, err
		} else if ok {
			query.Set("populateTests", strconv.FormatBool(populateTests))
		}
	case "blaze_meter_functional.get_active_sessions":
		request.path = "/user/active-sessions"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readBlazeMeterCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	request.query = query

	return blazeMeterCall(ctx, e.client, e.baseURL, credential, request)
}

func NewBlazeMeterFunctionalProxy() *blazeMeterProxy {
	return &blazeMeterProxy{}
}
