package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"app/models"
	"app/services/contract"
)

// catalogAssetFS holds generated provider metadata only. Executors are Go
// code attached through DefaultCatalog after a migration and feature test.
//
//go:embed *.json
var catalogAssetFS embed.FS

type importedCatalogAction struct {
	ID             string         `json:"id"`
	Service        string         `json:"service"`
	Name           string         `json:"name"`
	Description    string         `json:"description"`
	OperationType  string         `json:"operationType"`
	RequiredScopes []string       `json:"requiredScopes"`
	InputSchema    map[string]any `json:"inputSchema"`
	OutputSchema   map[string]any `json:"outputSchema"`
}

type importedCatalogTrigger struct {
	ID                string           `json:"id"`
	Service           string           `json:"service"`
	Key               string           `json:"key"`
	Provider          string           `json:"provider"`
	Name              string           `json:"name"`
	DisplayName       string           `json:"displayName"`
	Description       string           `json:"description"`
	Type              string           `json:"type"`
	DefinitionVersion int              `json:"definitionVersion"`
	Operations        []string         `json:"operations"`
	ConfigInputs      []map[string]any `json:"configInputs"`
	Outputs           []map[string]any `json:"outputs"`
	Endpoint          map[string]any   `json:"endpoint"`
}

type importedCatalogProvider struct {
	Service            string                       `json:"service"`
	DisplayName        string                       `json:"displayName"`
	Description        string                       `json:"description"`
	Categories         []string                     `json:"categories"`
	AuthTypes          []string                     `json:"authTypes"`
	Auth               []json.RawMessage            `json:"auth"`
	Actions            []importedCatalogAction      `json:"actions"`
	Triggers           []importedCatalogTrigger     `json:"triggers"`
	TriggerPermissions []contract.TriggerPermission `json:"triggerPermissions"`
}

// ImportedProvider reads one embedded generated provider file and attaches a
// Go executor. DefaultCatalog uses it for providers listed as ready in
// docs/provider-readiness.md.
func ImportedProvider(service string, executor contract.Executor) (*contract.Provider, error) {
	raw, err := catalogAssetFS.ReadFile(service + ".json")
	if err != nil {
		return nil, fmt.Errorf("read %s.json: %w", service, err)
	}
	provider, err := ParseImportedCatalogProvider(raw)
	if err != nil {
		return nil, fmt.Errorf("parse %s.json: %w", service, err)
	}
	provider.Executor = executor

	return provider, nil
}

// ImportedCatalogProviders reads every embedded generated provider file.
// The result is metadata only: no executor is attached and no provider is
// published until it is migrated and listed in docs/provider-readiness.md.
func ImportedCatalogProviders() ([]*contract.Provider, error) {
	files, err := fs.Glob(catalogAssetFS, "*.json")
	if err != nil {
		return nil, err
	}

	providers := make([]*contract.Provider, 0, len(files))
	seen := make(map[string]bool, len(files))
	for _, file := range files {
		if file == providerManifestFile {
			continue
		}
		raw, err := catalogAssetFS.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", file, err)
		}
		provider, err := ParseImportedCatalogProvider(raw)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", file, err)
		}
		if seen[provider.Service] {
			return nil, fmt.Errorf("duplicate provider service %s", provider.Service)
		}
		seen[provider.Service] = true
		providers = append(providers, provider)
	}

	return providers, nil
}

// ParseImportedCatalogProvider validates and normalizes one generated
// apps/<service>.json document into the runtime catalog metadata shape.
func ParseImportedCatalogProvider(data []byte) (*contract.Provider, error) {
	var raw importedCatalogProvider
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("decode provider: %w", err)
	}
	if strings.TrimSpace(raw.Service) == "" {
		return nil, fmt.Errorf("service is required")
	}
	if strings.TrimSpace(raw.DisplayName) == "" {
		return nil, fmt.Errorf("displayName is required")
	}
	if len(raw.AuthTypes) == 0 {
		return nil, fmt.Errorf("authTypes is required")
	}

	authTypes := make([]models.ConnectionAuthType, 0, len(raw.AuthTypes))
	for _, authType := range raw.AuthTypes {
		converted, err := importedAuthType(authType)
		if err != nil {
			return nil, err
		}
		authTypes = append(authTypes, converted)
	}

	oauth2, err := importedOAuth2Definition(raw.Auth)
	if err != nil {
		return nil, err
	}

	actions := make([]contract.ActionDefinition, 0, len(raw.Actions))
	actionIDs := make(map[string]bool, len(raw.Actions))
	for _, action := range raw.Actions {
		expected := raw.Service + "." + action.Name
		if action.ID != expected {
			return nil, fmt.Errorf("action id %s does not match %s", action.ID, expected)
		}
		if actionIDs[action.ID] {
			return nil, fmt.Errorf("duplicate action %s", action.ID)
		}
		actionIDs[action.ID] = true
		actions = append(actions, contract.ActionDefinition{
			ID:             action.ID,
			Service:        raw.Service,
			Name:           action.Name,
			Description:    action.Description,
			OperationType:  action.OperationType,
			RequiredScopes: action.RequiredScopes,
			InputSchema:    action.InputSchema,
			OutputSchema:   action.OutputSchema,
		})
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i].ID < actions[j].ID })

	triggers := make([]contract.TriggerDefinition, 0, len(raw.Triggers))
	triggerIDs := make(map[string]bool, len(raw.Triggers))
	for _, trigger := range raw.Triggers {
		expected := raw.Service + "." + trigger.Name
		id := trigger.ID
		if id == "" {
			id = trigger.Key
		}
		if id == "" {
			id = expected
		}
		if id != expected {
			return nil, fmt.Errorf("trigger id %s does not match %s", id, expected)
		}
		if triggerIDs[id] {
			return nil, fmt.Errorf("duplicate trigger %s", id)
		}
		triggerIDs[id] = true
		var operations []models.TriggerOperation
		if len(trigger.Operations) > 0 {
			operations = make([]models.TriggerOperation, 0, len(trigger.Operations))
			for _, name := range trigger.Operations {
				operation, err := importedTriggerOperation(name)
				if err != nil {
					return nil, err
				}
				operations = append(operations, operation)
			}
		} else {
			operations = importedTriggerOperations(trigger.Type)
		}
		if trigger.Type == "integration" {
			operations = appendIntegrationSourceOperations(operations)
		}
		key := trigger.Key
		if key == "" {
			key = id
		}
		provider := trigger.Provider
		if provider == "" {
			provider = raw.Service
		}
		triggers = append(triggers, contract.TriggerDefinition{
			ID:                id,
			Service:           raw.Service,
			Key:               key,
			Provider:          provider,
			Name:              trigger.Name,
			DisplayName:       trigger.DisplayName,
			Description:       trigger.Description,
			Type:              trigger.Type,
			DefinitionVersion: trigger.DefinitionVersion,
			Operations:        operations,
			ConfigInputs:      trigger.ConfigInputs,
			Outputs:           trigger.Outputs,
			Endpoint:          trigger.Endpoint,
		})
	}
	sort.Slice(triggers, func(i, j int) bool { return triggers[i].ID < triggers[j].ID })

	permissions := make([]contract.TriggerPermission, 0, len(raw.TriggerPermissions))
	for _, permission := range raw.TriggerPermissions {
		permission.RequiredScopes = append([]string{}, permission.ProviderPermissions...)
		permissions = append(permissions, permission)
	}

	return &contract.Provider{
		Service:            raw.Service,
		DisplayName:        raw.DisplayName,
		Description:        raw.Description,
		AuthTypes:          authTypes,
		OAuth2:             oauth2,
		Actions:            actions,
		Triggers:           triggers,
		TriggerPermissions: permissions,
	}, nil
}

// importedOAuth2Definition parses the oauth2 entry of a provider's auth list.
// Other auth definitions are outside the catalog contract for now and ignored.
func importedOAuth2Definition(raw []json.RawMessage) (*contract.OAuth2AuthDefinition, error) {
	var definition *contract.OAuth2AuthDefinition
	for _, entry := range raw {
		var header struct {
			Type string `json:"type"`
		}
		if err := json.Unmarshal(entry, &header); err != nil {
			return nil, fmt.Errorf("decode auth definition: %w", err)
		}
		if header.Type != string(models.AuthOAuth2) {
			continue
		}
		if definition != nil {
			return nil, fmt.Errorf("duplicate oauth2 auth definition")
		}
		var parsed contract.OAuth2AuthDefinition
		if err := json.Unmarshal(entry, &parsed); err != nil {
			return nil, fmt.Errorf("decode oauth2 auth definition: %w", err)
		}
		if strings.TrimSpace(parsed.AuthorizationURL) == "" ||
			strings.TrimSpace(parsed.TokenURL) == "" ||
			strings.TrimSpace(parsed.TokenEndpointAuthMethod) == "" {
			return nil, fmt.Errorf("oauth2 auth definition requires authorizationUrl, tokenUrl and tokenEndpointAuthMethod")
		}
		definition = &parsed
	}

	return definition, nil
}

func importedAuthType(value string) (models.ConnectionAuthType, error) {
	switch models.ConnectionAuthType(value) {
	case models.AuthNoAuth, models.AuthAPIKey, models.AuthCustomCredential, models.AuthOAuth2:
		return models.ConnectionAuthType(value), nil
	default:
		return "", fmt.Errorf("unsupported auth type %s", value)
	}
}

func appendIntegrationSourceOperations(operations []models.TriggerOperation) []models.TriggerOperation {
	for _, op := range []models.TriggerOperation{models.TriggerSource, models.TriggerResource} {
		found := false
		for _, existing := range operations {
			if existing == op {
				found = true
				break
			}
		}
		if !found {
			operations = append(operations, op)
		}
	}
	return operations
}

// importedTriggerOperations derives the operation list for triggers whose
// upstream definition omits it (poll vs event-source integrations).
func importedTriggerOperations(kind string) []models.TriggerOperation {
	switch kind {
	case "poll":
		return []models.TriggerOperation{models.TriggerOptions, models.TriggerRead}
	case "integration":
		return []models.TriggerOperation{
			models.TriggerOptions,
			models.TriggerReconcile,
			models.TriggerReceive,
			models.TriggerSource,
			models.TriggerResource,
		}
	default:
		return []models.TriggerOperation{
			models.TriggerOptions,
			models.TriggerRead,
			models.TriggerReconcile,
			models.TriggerReceive,
			models.TriggerResource,
			models.TriggerSource,
		}
	}
}

func importedTriggerOperation(value string) (models.TriggerOperation, error) {
	switch models.TriggerOperation(value) {
	case models.TriggerOptions, models.TriggerRead, models.TriggerReconcile, models.TriggerReceive, models.TriggerResource, models.TriggerSource:
		return models.TriggerOperation(value), nil
	default:
		return "", fmt.Errorf("unsupported trigger operation %s", value)
	}
}
