package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dockerHubBaseURL = "https://hub.docker.com"

type dockerHubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDockerHubExecutor() *dockerHubExecutor {
	return &dockerHubExecutor{}
}

func (e *dockerHubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Docker Hub")
	if err != nil {
		return nil, err
	}
	identifier, secret, ok := strings.Cut(apiKey, ":")
	if !ok || strings.TrimSpace(identifier) == "" || strings.TrimSpace(secret) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Docker Hub Connection credential must use identifier:secret format.")
	}
	identifier = strings.TrimSpace(identifier)
	secret = strings.TrimSpace(secret)

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = dockerHubBaseURL
	}
	redact := func(err error) error {
		return providers.ProviderRedactError(providers.ProviderRedactError(err, secret), identifier)
	}
	scrub := redact

	tokenPayload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     providers.ProviderURL(base, "/v2/auth/token", nil),
		Body:    map[string]any{"identifier": identifier, "secret": secret},
		Headers: map[string]string{"content-type": "application/json"},
	}, "Docker Hub", secret)
	if err != nil {
		return nil, redact(err)
	}
	tokenRecord, ok := tokenPayload.(map[string]any)
	if !ok {
		return nil, redact(contract.Errorf(contract.ErrProviderRequest, "Docker Hub token response is invalid."))
	}
	token, _ := tokenRecord["access_token"].(string)
	if token == "" {
		return nil, redact(contract.Errorf(contract.ErrProviderRequest, "Docker Hub token response did not include access_token."))
	}
	redact = func(err error) error {
		return providers.ProviderRedactError(scrub(err), token)
	}

	headers := map[string]string{"Authorization": "Bearer " + token}
	input := req.Input
	query := url.Values{}
	method := http.MethodGet
	path := ""
	var body any

	switch req.ActionID {
	case "docker_hub.list_repositories":
		namespace, err := providers.ProviderInputString(input, "namespace")
		if err != nil {
			return nil, err
		}
		path = "/v2/namespaces/" + providers.JSEncode(namespace) + "/repositories"
		dockerHubQuery(query, input, "page", "page_size", "name", "ordering")
	case "docker_hub.get_repository":
		ns, repo, err := dockerHubNamespaceRepo(input)
		if err != nil {
			return nil, err
		}
		path = "/v2/namespaces/" + providers.JSEncode(ns) + "/repositories/" + providers.JSEncode(repo)
	case "docker_hub.create_repository":
		namespace, err := providers.ProviderInputString(input, "namespace")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		path = "/v2/namespaces/" + providers.JSEncode(namespace) + "/repositories"
		method = http.MethodPost
		body = dockerHubCompact(map[string]any{
			"namespace": namespace, "name": name, "description": input["description"],
			"full_description": input["fullDescription"], "registry": input["registry"],
			"is_private": dockerHubOptionalBool(input, "isPrivate"),
		})
	case "docker_hub.get_tag":
		ns, repo, err := dockerHubNamespaceRepo(input)
		if err != nil {
			return nil, err
		}
		tag, err := providers.ProviderInputString(input, "tag")
		if err != nil {
			return nil, err
		}
		path = "/v2/namespaces/" + providers.JSEncode(ns) + "/repositories/" + providers.JSEncode(repo) + "/tags/" + providers.JSEncode(tag)
	case "docker_hub.get_image":
		ns, repo, err := dockerHubNamespaceRepo(input)
		if err != nil {
			return nil, err
		}
		digest, err := providers.ProviderInputString(input, "digest")
		if err != nil {
			return nil, err
		}
		pageSize, _, err := providers.ProviderOptionalInt(input, "pageSize")
		if err != nil || pageSize < 1 {
			pageSize = 25
		}
		maxPages, _, err := providers.ProviderOptionalInt(input, "maxPages")
		if err != nil || maxPages < 1 {
			maxPages = 20
		}
		return e.getImage(ctx, client, base, headers, ns, repo, digest, pageSize, maxPages, secret, token)
	case "docker_hub.list_org_members":
		org, err := providers.ProviderInputString(input, "orgName")
		if err != nil {
			return nil, err
		}
		path = "/v2/orgs/" + providers.JSEncode(org) + "/members"
		dockerHubQuery(query, input, "search", "page", "page_size", "type", "role")
		if invites, ok, err := providers.ProviderOptionalBool(input, "invites"); err == nil && ok {
			query.Set("invites", strconv.FormatBool(invites))
		}
	case "docker_hub.add_org_member":
		org, err := providers.ProviderInputString(input, "orgName")
		if err != nil {
			return nil, err
		}
		invitee, err := providers.ProviderInputString(input, "invitee")
		if err != nil {
			return nil, err
		}
		path = "/v2/invites/bulk"
		method = http.MethodPost
		body = dockerHubCompact(map[string]any{
			"org": org, "team": input["teamName"], "role": input["role"],
			"invitees": []string{invitee}, "dry_run": dockerHubOptionalBool(input, "dryRun"),
		})
	case "docker_hub.remove_org_member":
		org, err := providers.ProviderInputString(input, "orgName")
		if err != nil {
			return nil, err
		}
		username, err := providers.ProviderInputString(input, "username")
		if err != nil {
			return nil, err
		}
		path, method = "/v2/orgs/"+providers.JSEncode(org)+"/members/"+providers.JSEncode(username), http.MethodDelete
	case "docker_hub.list_org_access_tokens":
		org, err := providers.ProviderInputString(input, "orgName")
		if err != nil {
			return nil, err
		}
		path = "/v2/orgs/" + providers.JSEncode(org) + "/access-tokens"
		dockerHubQuery(query, input, "page", "page_size")
	case "docker_hub.list_teams":
		org, err := providers.ProviderInputString(input, "orgName")
		if err != nil {
			return nil, err
		}
		path = "/v2/orgs/" + providers.JSEncode(org) + "/groups"
		dockerHubQuery(query, input, "page", "page_size", "username", "search")
	case "docker_hub.get_team", "docker_hub.delete_team":
		org, team, err := dockerHubOrgTeam(input)
		if err != nil {
			return nil, err
		}
		path = "/v2/orgs/" + providers.JSEncode(org) + "/groups/" + providers.JSEncode(team)
		if req.ActionID == "docker_hub.delete_team" {
			method = http.MethodDelete
		}
	case "docker_hub.list_team_members":
		org, team, err := dockerHubOrgTeam(input)
		if err != nil {
			return nil, err
		}
		path = "/v2/orgs/" + providers.JSEncode(org) + "/groups/" + providers.JSEncode(team) + "/members"
		dockerHubQuery(query, input, "page", "page_size", "search")
	case "docker_hub.remove_team_member":
		org, team, err := dockerHubOrgTeam(input)
		if err != nil {
			return nil, err
		}
		username, err := providers.ProviderInputString(input, "username")
		if err != nil {
			return nil, err
		}
		path, method = "/v2/orgs/"+providers.JSEncode(org)+"/groups/"+providers.JSEncode(team)+"/members/"+providers.JSEncode(username), http.MethodDelete
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method: method, URL: providers.ProviderURL(base, path, query), Body: body, Headers: headers,
	}, "Docker Hub", token)
	if err != nil {
		return nil, redact(err)
	}
	switch req.ActionID {
	case "docker_hub.get_repository", "docker_hub.create_repository":
		return map[string]any{"repository": dockerHubRecord(payload)}, nil
	case "docker_hub.get_tag":
		return map[string]any{"tag": dockerHubRecord(payload)}, nil
	case "docker_hub.get_team":
		return map[string]any{"team": dockerHubRecord(payload)}, nil
	case "docker_hub.remove_org_member", "docker_hub.remove_team_member":
		return map[string]any{"removed": true}, nil
	case "docker_hub.delete_team":
		return map[string]any{"deleted": true}, nil
	case "docker_hub.add_org_member":
		record, _ := payload.(map[string]any)
		results := []any{}
		if record != nil {
			if items, ok := record["results"].([]any); ok {
				results = items
			}
		}
		return map[string]any{"invitees": results}, nil
	default:
		return payload, nil
	}
}

func (e *dockerHubExecutor) getImage(ctx context.Context, client *http.Client, base string, headers map[string]string, ns, repo, digest string, pageSize, maxPages int, secrets ...string) (any, error) {
	redact := func(err error) error {
		for _, secret := range secrets {
			err = providers.ProviderRedactError(err, secret)
		}
		return err
	}
	for page := 1; page <= maxPages; page++ {
		query := url.Values{"page": {strconv.Itoa(page)}, "page_size": {strconv.Itoa(pageSize)}}
		payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     providers.ProviderURL(base, "/v2/namespaces/"+providers.JSEncode(ns)+"/repositories/"+providers.JSEncode(repo)+"/tags", query),
			Headers: headers,
		}, "Docker Hub", "")
		if err != nil {
			return nil, redact(err)
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, redact(contract.Errorf(contract.ErrProviderRequest, "Docker Hub tags response is invalid."))
		}
		results, _ := record["results"].([]any)
		for _, item := range results {
			tag, ok := item.(map[string]any)
			if !ok {
				continue
			}
			images, _ := tag["images"].([]any)
			for _, candidate := range images {
				image, ok := candidate.(map[string]any)
				if ok && image["digest"] == digest {
					return map[string]any{"tag": tag, "image": image}, nil
				}
			}
		}
		if record["next"] == nil || record["next"] == "" {
			break
		}
	}

	return nil, redact(contract.Errorf(contract.ErrInvalidInput, "docker hub image not found for digest: %s", digest))
}

func dockerHubNamespaceRepo(input map[string]any) (string, string, error) {
	ns, err := providers.ProviderInputString(input, "namespace")
	if err != nil {
		return "", "", err
	}
	repo, err := providers.ProviderInputString(input, "repository")
	if err != nil {
		return "", "", err
	}

	return ns, repo, nil
}

func dockerHubOrgTeam(input map[string]any) (string, string, error) {
	org, err := providers.ProviderInputString(input, "orgName")
	if err != nil {
		return "", "", err
	}
	team, err := providers.ProviderInputString(input, "teamName")
	if err != nil {
		return "", "", err
	}

	return org, team, nil
}

func dockerHubQuery(query url.Values, input map[string]any, names ...string) {
	for _, spec := range names {
		name := spec
		if spec == "page_size" {
			name = "pageSize"
		}
		switch value := input[name].(type) {
		case string:
			if value != "" {
				query.Set(spec, value)
			}
		case float64:
			query.Set(spec, providers.ProviderStringValue(value))
		case int:
			query.Set(spec, strconv.Itoa(value))
		}
	}
}

func dockerHubOptionalBool(input map[string]any, name string) any {
	value, ok, _ := providers.ProviderOptionalBool(input, name)
	if !ok {
		return nil
	}

	return value
}

func dockerHubCompact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value == nil || value == "" {
			continue
		}
		result[key] = value
	}

	return result
}

func dockerHubRecord(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	if record == nil {
		return map[string]any{}
	}

	return record
}
