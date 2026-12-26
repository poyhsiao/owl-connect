package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	moreTreesAccountOrigin     = "https://user-management-service.platform.moretrees.eco"
	moreTreesProjectOrigin     = "https://project-management-service.platform.moretrees.eco"
	moreTreesTransactionOrigin = "https://transaction-management-service.platform.moretrees.eco"
)

var moreTreesActionNames = map[string]bool{
	"more_trees.get_account":   true,
	"more_trees.get_forest":    true,
	"more_trees.list_projects": true,
	"more_trees.plant_trees":   true,
}

type moreTreesCredential struct {
	apiKey              string
	accountCode         string
	publicValidationKey string
	secrets             []string
}

type moreTreesExecutor struct {
	client            *http.Client
	accountOrigin     string
	projectOrigin     string
	transactionOrigin string
}

func NewMoreTreesExecutor() *moreTreesExecutor {
	return &moreTreesExecutor{
		client:            http.DefaultClient,
		accountOrigin:     moreTreesAccountOrigin,
		projectOrigin:     moreTreesProjectOrigin,
		transactionOrigin: moreTreesTransactionOrigin,
	}
}

func (e *moreTreesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !moreTreesActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var rawCredential struct {
		APIKey              string `json:"apiKey"`
		AccountCode         string `json:"accountCode"`
		PublicValidationKey string `json:"publicValidationKey"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The More Trees Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &rawCredential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The More Trees Connection credential must be JSON with apiKey, accountCode and publicValidationKey.")
	}
	cred := moreTreesCredential{
		apiKey:              strings.TrimSpace(rawCredential.APIKey),
		accountCode:         strings.TrimSpace(rawCredential.AccountCode),
		publicValidationKey: strings.TrimSpace(rawCredential.PublicValidationKey),
	}
	if cred.apiKey == "" || cred.accountCode == "" || cred.publicValidationKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The More Trees Connection credential needs apiKey, accountCode and publicValidationKey.")
	}
	cred.secrets = []string{cred.apiKey, cred.publicValidationKey}

	method, target, key, body := http.MethodGet, "", "", map[string]any(nil)
	switch req.ActionID {
	case "more_trees.get_account":
		target = e.accountOrigin + "/user-management-api/external/accounts/" + providers.JSEncode(cred.accountCode)
		key = cred.apiKey
	case "more_trees.get_forest":
		slug := providers.ProviderOptionalString(req.Input, "forestSlugOrAccountCode")
		if strings.TrimSpace(slug) == "" {
			slug = cred.accountCode
		}
		target = e.accountOrigin + "/user-management-api/external/forest/" + providers.JSEncode(slug)
	case "more_trees.list_projects":
		target = e.projectOrigin + "/project-management-api/external/projects"
		key = cred.publicValidationKey
	case "more_trees.plant_trees":
		plantForOthers, ok := req.Input["plantForOthers"].(bool)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "plantForOthers must be a boolean.")
		}
		body = map[string]any{
			"payment_account_code": cred.accountCode,
			"plant_for_others":     plantForOthers,
		}
		if value, exists := req.Input["test"]; exists && value != nil {
			body["test"] = value
		}
		if value, exists := req.Input["projectId"]; exists && value != nil {
			body["project_id"] = value
		}
		if value, exists := req.Input["treeId"]; exists && value != nil {
			body["tree_id"] = value
		}
		if plantForOthers {
			if _, exists := req.Input["quantity"]; exists {
				return nil, contract.Errorf(contract.ErrInvalidInput, "quantity must be omitted when plantForOthers is true.")
			}
			recipients, ok := req.Input["recipients"].([]any)
			if !ok || len(recipients) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients is required when plantForOthers is true.")
			}
			built := make([]any, 0, len(recipients))
			for _, item := range recipients {
				recipient, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "recipient must be an object.")
				}
				accountCode := strings.TrimSpace(providers.ProviderOptionalString(recipient, "accountCode"))
				email := strings.TrimSpace(providers.ProviderOptionalString(recipient, "email"))
				if (accountCode == "") == (email == "") {
					return nil, contract.Errorf(contract.ErrInvalidInput, "each recipient must provide exactly one of accountCode or email.")
				}
				entry := map[string]any{}
				if accountCode != "" {
					entry["account_code"] = accountCode
				}
				if email != "" {
					entry["email"] = email
				}
				if name := strings.TrimSpace(providers.ProviderOptionalString(recipient, "name")); name != "" {
					entry["name"] = name
				}
				if quantity, exists := recipient["quantity"]; exists && quantity != nil {
					entry["quantity"] = quantity
				}
				built = append(built, entry)
			}
			body["recipients"] = built
		} else {
			if _, exists := req.Input["recipients"]; exists {
				return nil, contract.Errorf(contract.ErrInvalidInput, "recipients must be omitted when plantForOthers is false.")
			}
			if _, exists := req.Input["quantity"]; !exists {
				return nil, contract.Errorf(contract.ErrInvalidInput, "quantity is required when plantForOthers is false.")
			}
			body["quantity"] = req.Input["quantity"]
		}
		method, target, key = http.MethodPost, e.transactionOrigin+"/transaction-management-api/external/plant", cred.apiKey
	}

	headers := map[string]string{"accept": "application/json"}
	if key != "" {
		headers["x-api-key"] = key
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, moreTreesRedact(err, cred.secrets)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, moreTreesRedact(err, cred.secrets)
	}
	if status < 200 || status >= 300 {
		message := moreTreesErrorMessage(payload, status)
		return nil, moreTreesRedact(providers.ProviderStatusError(status, message), cred.secrets)
	}

	return payload, nil
}

func moreTreesErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if object, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if message := providers.ProviderOptionalString(object, key); message != "" {
				return message
			}
		}
	}

	return fmt.Sprintf("More Trees request failed with HTTP %d", status)
}

func moreTreesRedact(err error, secrets []string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}
