package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const digitalOceanBaseURL = "https://api.digitalocean.com/v2"

type digitalOceanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDigitalOceanExecutor() *digitalOceanExecutor {
	return &digitalOceanExecutor{}
}

func (e *digitalOceanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DigitalOcean", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	query := url.Values{}
	method := http.MethodGet
	var body any

	switch req.ActionID {
	case "digital_ocean.get_account":
		return e.collection(ctx, headers, secret, "/account", "account", "account", query, nil)
	case "digital_ocean.list_droplets":
		if err := digitalOceanQuery(query, input, "page", "per_page", "tag_name", "name", "type"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/droplets", "droplets", "droplets", query, nil)
	case "digital_ocean.get_droplet":
		id, err := digitalOceanPositiveID(input, "dropletId")
		if err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/droplets/"+id, "droplet", "droplet", query, nil)
	case "digital_ocean.manage_droplet_lifecycle":
		id, err := digitalOceanPositiveID(input, "dropletId")
		if err != nil {
			return nil, err
		}
		actionType, err := providers.ProviderInputString(input, "type")
		if err != nil {
			return nil, err
		}
		method = http.MethodPost
		body = map[string]any{"type": actionType}
		return e.collection(ctx, headers, secret, "/droplets/"+id+"/actions", "action", "action", query, &requestOptions{method: method, body: body})
	case "digital_ocean.list_apps":
		if err := digitalOceanQuery(query, input, "page", "per_page"); err != nil {
			return nil, err
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "withProjects"); err != nil {
			return nil, err
		} else if ok {
			query.Set("with_projects", strconv.FormatBool(value))
		}
		return e.collection(ctx, headers, secret, "/apps", "apps", "apps", query, nil)
	case "digital_ocean.list_databases":
		if err := digitalOceanQuery(query, input, "page", "per_page", "tag_name"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/databases", "databases", "databases", query, nil)
	case "digital_ocean.list_firewalls":
		if err := digitalOceanQuery(query, input, "page", "per_page"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/firewalls", "firewalls", "firewalls", query, nil)
	case "digital_ocean.list_load_balancers":
		if err := digitalOceanQuery(query, input, "page", "per_page"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/load_balancers", "load_balancers", "loadBalancers", query, nil)
	case "digital_ocean.list_domains":
		if err := digitalOceanQuery(query, input, "page", "per_page"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/domains", "domains", "domains", query, nil)
	case "digital_ocean.list_domain_records":
		domain, err := providers.ProviderInputString(input, "domainName")
		if err != nil {
			return nil, err
		}
		if err := digitalOceanQuery(query, input, "page", "per_page", "name", "type"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/domains/"+providers.JSEncode(domain)+"/records", "domain_records", "domainRecords", query, nil)
	case "digital_ocean.list_vpcs":
		if err := digitalOceanQuery(query, input, "page", "per_page"); err != nil {
			return nil, err
		}
		return e.collection(ctx, headers, secret, "/vpcs", "vpcs", "vpcs", query, nil)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

type requestOptions struct {
	method string
	body   any
}

func (e *digitalOceanExecutor) collection(ctx context.Context, headers map[string]string, secret, path, upstreamKey, outputKey string, query url.Values, options *requestOptions) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = digitalOceanBaseURL
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, path, query),
		Headers: headers,
	}
	if options != nil {
		if options.method != "" {
			call.Method = options.method
		}
		call.Body = options.body
	}
	payload, err := providers.ProviderCallJSON(ctx, client, call, "DigitalOcean", secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DigitalOcean returned an invalid response.")
	}
	if upstreamKey == "account" || upstreamKey == "droplet" || upstreamKey == "action" {
		nested, ok := record[upstreamKey].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DigitalOcean returned invalid %s data.", upstreamKey)
		}
		return map[string]any{outputKey: nested}, nil
	}
	items, ok := record[upstreamKey].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DigitalOcean response missing %s.", upstreamKey)
	}

	return map[string]any{outputKey: items, "links": record["links"], "meta": record["meta"]}, nil
}

func digitalOceanQuery(query url.Values, input map[string]any, names ...string) error {
	for _, spec := range names {
		inputName := spec
		switch spec {
		case "per_page":
			inputName = "perPage"
		case "tag_name":
			inputName = "tagName"
		}
		switch value := input[inputName].(type) {
		case string:
			if value != "" {
				query.Set(spec, value)
			}
		case float64:
			if spec == "per_page" && (value < 1 || value > 200) {
				return contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 200.")
			}
			query.Set(spec, providers.ProviderStringValue(value))
		case int:
			if spec == "per_page" && (value < 1 || value > 200) {
				return contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 200.")
			}
			query.Set(spec, strconv.Itoa(value))
		}
	}

	return nil
}

func digitalOceanPositiveID(input map[string]any, name string) (string, error) {
	id, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok || id < 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}

	return strconv.Itoa(id), nil
}

func NewDigitalOceanProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DigitalOcean", digitalOceanBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
