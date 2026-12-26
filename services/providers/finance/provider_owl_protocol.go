package finance

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const owlProtocolAPIBaseURL = "https://api.owl.build"

type owlProtocolExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOwlProtocolExecutor() *owlProtocolExecutor {
	return &owlProtocolExecutor{client: http.DefaultClient, baseURL: owlProtocolAPIBaseURL}
}

func (e *owlProtocolExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Owl Protocol", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := "/api/project/info"
	var body any
	switch req.ActionID {
	case "owl_protocol.get_project_info":
	case "owl_protocol.get_project_token", "owl_protocol.patch_project_token":
		path, err = owlProtocolTokenPath(input)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "owl_protocol.patch_project_token" {
			method = http.MethodPatch
			metadata, ok := input["metadata"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "metadata must be an object.")
			}
			body = map[string]any{"metadata": metadata}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Headers: headers,
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	if req.ActionID == "owl_protocol.get_project_info" {
		return map[string]any{"project": payload}, nil
	}

	return map[string]any{"token": payload}, nil
}

func owlProtocolTokenPath(input map[string]any) (string, error) {
	chainID, err := providers.ProviderRequiredInt(input, "chainId")
	if err != nil {
		return "", err
	}
	address, err := providers.ProviderInputString(input, "address")
	if err != nil {
		return "", err
	}
	tokenID, err := providers.ProviderInputString(input, "tokenId")
	if err != nil {
		return "", err
	}

	return "/api/project/contract/" + providers.JSEncode(strconv.Itoa(chainID)) + "/" + providers.JSEncode(address) + "/token/" + providers.JSEncode(tokenID), nil
}
