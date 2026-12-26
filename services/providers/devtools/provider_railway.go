package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	railwayDefaultBaseURL = "https://backboard.railway.com"
	railwayGraphQLPath    = "/graphql/v2"

	railwayListProjectsQuery = `query projects {
            projects {
              edges { node { id name description createdAt updatedAt } }
            }
          }`
	railwayWorkspaceProjectsQuery = `query workspaceProjects($workspaceId: String!) {
            projects(workspaceId: $workspaceId) {
              edges { node { id name description createdAt updatedAt } }
            }
          }`
	railwayGetProjectQuery = `query project($id: String!) {
        project(id: $id) {
          id
          name
          description
          createdAt
          services { edges { node { id name icon } } }
          environments { edges { node { id name } } }
        }
      }`
	railwayGetServiceInstanceQuery = `query serviceInstance($serviceId: String!, $environmentId: String!) {
        serviceInstance(serviceId: $serviceId, environmentId: $environmentId) {
          id
          serviceName
          startCommand
          buildCommand
          rootDirectory
          healthcheckPath
          region
          numReplicas
          restartPolicyType
          restartPolicyMaxRetries
          latestDeployment { id status createdAt url staticUrl }
        }
      }`
	railwayListDeploymentsQuery = `query deployments($input: DeploymentListInput!, $first: Int) {
        deployments(input: $input, first: $first) {
          edges { node { id status createdAt url staticUrl } }
        }
      }`
	railwayGetDeploymentQuery = `query deployment($id: String!) {
        deployment(id: $id) {
          id status createdAt url staticUrl meta canRedeploy canRollback
        }
      }`
	railwayGetDeploymentLogsQuery = `query deploymentLogs(
        $deploymentId: String!
        $limit: Int
        $filter: String
        $startDate: DateTime
        $endDate: DateTime
      ) {
        deploymentLogs(
          deploymentId: $deploymentId
          limit: $limit
          filter: $filter
          startDate: $startDate
          endDate: $endDate
        ) {
          timestamp message severity
        }
      }`
	railwayDeployServiceMutation = `mutation serviceInstanceDeployV2($serviceId: String!, $environmentId: String!, $commitSha: String) {
        serviceInstanceDeployV2(serviceId: $serviceId, environmentId: $environmentId, commitSha: $commitSha)
      }`
	railwayUpsertVariableMutation = `mutation variableUpsert($input: VariableUpsertInput!) {
        variableUpsert(input: $input)
      }`
	railwayRollbackDeploymentMutation = `mutation deploymentRollback($id: String!) {
        deploymentRollback(id: $id) { id status createdAt url staticUrl }
      }`
)

type railwayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRailwayExecutor() *railwayExecutor {
	return &railwayExecutor{client: http.DefaultClient, baseURL: railwayDefaultBaseURL}
}

type railwayCredential struct {
	APIKey      string `json:"apiKey"`
	WorkspaceID string `json:"workspaceId"`
}

func (e *railwayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential railwayCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Railway Connection credential needs an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	workspaceID := strings.TrimSpace(credential.WorkspaceID)
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query, variables, err := railwayGraphQLRequest(req.ActionID, input, workspaceID)
	if err != nil {
		return nil, err
	}
	body := map[string]any{"query": query}
	if len(variables) > 0 {
		body["variables"] = variables
	}
	target := strings.TrimRight(e.baseURL, "/") + railwayGraphQLPath
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Headers: map[string]string{"Authorization": "Bearer " + secret},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Railway")
	}
	envelope, err := providers.ProviderJSONObject(raw, "Railway")
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Railway returned invalid JSON."), secret)
	}
	if errors, ok := envelope["errors"].([]any); ok && len(errors) > 0 {
		messages := make([]string, 0, len(errors))
		for _, item := range errors {
			entry, _ := item.(map[string]any)
			if message, ok := entry["message"].(string); ok && message != "" {
				messages = append(messages, message)
			}
		}
		message := "Railway GraphQL request failed."
		if len(messages) > 0 {
			message = strings.Join(messages, "; ")
		}
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok || data == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Railway GraphQL response did not include data."), secret)
	}
	return railwayNormalizeResponse(req.ActionID, data)
}

func railwayGraphQLRequest(action string, input map[string]any, workspaceID string) (string, map[string]any, error) {
	switch action {
	case "railway.list_projects":
		if workspaceID != "" {
			return railwayWorkspaceProjectsQuery, map[string]any{"workspaceId": workspaceID}, nil
		}
		return railwayListProjectsQuery, nil, nil
	case "railway.get_project":
		id, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return "", nil, err
		}
		return railwayGetProjectQuery, map[string]any{"id": id}, nil
	case "railway.get_service_instance":
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return "", nil, err
		}
		environmentID, err := providers.ProviderInputString(input, "environmentId")
		if err != nil {
			return "", nil, err
		}
		return railwayGetServiceInstanceQuery, map[string]any{"serviceId": serviceID, "environmentId": environmentID}, nil
	case "railway.list_deployments":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return "", nil, err
		}
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return "", nil, err
		}
		environmentID, err := providers.ProviderInputString(input, "environmentId")
		if err != nil {
			return "", nil, err
		}
		limit := 20
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return "", nil, err
		} else if ok {
			if value < 1 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			limit = value
		}
		return railwayListDeploymentsQuery, map[string]any{
			"input": map[string]any{"projectId": projectID, "serviceId": serviceID, "environmentId": environmentID},
			"first": limit,
		}, nil
	case "railway.get_deployment":
		id, err := providers.ProviderInputString(input, "deploymentId")
		if err != nil {
			return "", nil, err
		}
		return railwayGetDeploymentQuery, map[string]any{"id": id}, nil
	case "railway.get_deployment_logs":
		deploymentID, err := providers.ProviderInputString(input, "deploymentId")
		if err != nil {
			return "", nil, err
		}
		variables := providers.ProviderCompactMap(map[string]any{
			"deploymentId": deploymentID,
			"filter":       providers.ProviderNullableString(input["filter"]),
			"startDate":    providers.ProviderNullableString(input["startDate"]),
			"endDate":      providers.ProviderNullableString(input["endDate"]),
		})
		limit := 500
		if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return "", nil, err
		} else if ok {
			if value < 1 {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			limit = value
		}
		variables["limit"] = limit
		return railwayGetDeploymentLogsQuery, variables, nil
	case "railway.deploy_service":
		serviceID, err := providers.ProviderInputString(input, "serviceId")
		if err != nil {
			return "", nil, err
		}
		environmentID, err := providers.ProviderInputString(input, "environmentId")
		if err != nil {
			return "", nil, err
		}
		return railwayDeployServiceMutation, providers.ProviderCompactMap(map[string]any{
			"serviceId":     serviceID,
			"environmentId": environmentID,
			"commitSha":     providers.ProviderNullableString(input["commitSha"]),
		}), nil
	case "railway.upsert_variable":
		projectID, err := providers.ProviderInputString(input, "projectId")
		if err != nil {
			return "", nil, err
		}
		environmentID, err := providers.ProviderInputString(input, "environmentId")
		if err != nil {
			return "", nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return "", nil, err
		}
		value, present := input["value"]
		if !present || value == nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "value is required.")
		}
		switch value.(type) {
		case string, float64, int, bool:
		default:
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "value must be a scalar value.")
		}
		fields := providers.ProviderCompactMap(map[string]any{
			"projectId":     projectID,
			"environmentId": environmentID,
			"serviceId":     providers.ProviderNullableString(input["serviceId"]),
			"name":          name,
			"value":         value,
		})
		if skipDeploys, ok, err := providers.ProviderOptionalBool(input, "skipDeploys"); err != nil {
			return "", nil, err
		} else if ok {
			fields["skipDeploys"] = skipDeploys
		}
		return railwayUpsertVariableMutation, map[string]any{"input": fields}, nil
	case "railway.rollback_deployment":
		id, err := providers.ProviderInputString(input, "deploymentId")
		if err != nil {
			return "", nil, err
		}
		return railwayRollbackDeploymentMutation, map[string]any{"id": id}, nil
	default:
		return "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func railwayNormalizeResponse(action string, data map[string]any) (any, error) {
	switch action {
	case "railway.list_projects":
		return map[string]any{"projects": railwayConnectionNodes(data["projects"])}, nil
	case "railway.get_project":
		value, err := railwayRequiredValue(data["project"], "Railway project was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"project": value}, nil
	case "railway.get_service_instance":
		value, err := railwayRequiredValue(data["serviceInstance"], "Railway service instance was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"serviceInstance": value}, nil
	case "railway.list_deployments":
		return map[string]any{"deployments": railwayConnectionNodes(data["deployments"])}, nil
	case "railway.get_deployment":
		value, err := railwayRequiredValue(data["deployment"], "Railway deployment was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"deployment": value}, nil
	case "railway.get_deployment_logs":
		logs, _ := data["deploymentLogs"].([]any)
		if logs == nil {
			logs = []any{}
		}
		return map[string]any{"logs": logs}, nil
	case "railway.deploy_service":
		value, err := railwayRequiredValue(data["serviceInstanceDeployV2"], "Railway deployment ID was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"deploymentId": value}, nil
	case "railway.upsert_variable":
		value, err := railwayRequiredValue(data["variableUpsert"], "Railway variable update result was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"updated": value}, nil
	case "railway.rollback_deployment":
		value, err := railwayRequiredValue(data["deploymentRollback"], "Railway rollback deployment was not returned")
		if err != nil {
			return nil, err
		}
		return map[string]any{"deployment": value}, nil
	default:
		return data, nil
	}
}

func railwayConnectionNodes(connection any) []any {
	object, ok := connection.(map[string]any)
	if !ok {
		return []any{}
	}
	edges, ok := object["edges"].([]any)
	if !ok {
		return []any{}
	}
	nodes := make([]any, 0, len(edges))
	for _, raw := range edges {
		edge, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		if node := edge["node"]; node != nil {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

func railwayRequiredValue(value any, message string) (any, error) {
	if value == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}
	return value, nil
}
