package devtools

import (
	"context"
	"net/http"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const vultrAPIBaseURL = "https://api.vultr.com/v2"

type vultrExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVultrExecutor() *vultrExecutor {
	return &vultrExecutor{client: http.DefaultClient, baseURL: vultrAPIBaseURL}
}

var vultrRoutes = map[string]providers.RESTRoute{
	"vultr.get_account": {Path: "/account"},
	"vultr.list_instances": {
		Path: "/instances",
		Query: []string{
			"per_page", "cursor", "label", "main_ip", "region", "firewall_group_id", "hostname",
			"show_pending_charges",
		},
	},
	"vultr.get_instance": {
		Path:       "/instances/{instanceId}",
		PathParams: map[string]string{"instanceId": "instanceId"},
	},
	"vultr.create_instance": {
		Method:   http.MethodPost,
		Path:     "/instances",
		Required: []string{"region", "plan"},
		Body: []string{
			"region", "plan", "os_id", "iso_id", "snapshot_id", "app_id", "image_id", "label", "hostname",
			"enable_ipv6", "disable_public_ipv4", "backups", "ddos_protection", "activation_email",
			"firewall_group_id", "sshkey_id", "attach_vpc", "tags", "user_data", "user_scheme",
		},
	},
	"vultr.update_instance": {
		Method:     http.MethodPatch,
		Path:       "/instances/{instanceId}",
		PathParams: map[string]string{"instanceId": "instanceId"},
		Body: []string{
			"label", "plan", "backups", "firewall_group_id", "enable_ipv6", "ddos_protection", "tags",
		},
	},
	"vultr.delete_instance": {
		Method:     http.MethodDelete,
		Path:       "/instances/{instanceId}",
		PathParams: map[string]string{"instanceId": "instanceId"},
	},
	"vultr.manage_instance_power": {
		Method:     http.MethodPost,
		Path:       "/instances/{instanceId}/{operation}",
		PathParams: map[string]string{"instanceId": "instanceId"},
	},
	"vultr.list_regions": {
		Path:  "/regions",
		Query: []string{"per_page", "cursor"},
	},
	"vultr.list_plans": {
		Path:  "/plans",
		Query: []string{"per_page", "cursor", "type", "os"},
	},
	"vultr.list_operating_systems": {
		Path:  "/os",
		Query: []string{"per_page", "cursor"},
	},
	"vultr.list_snapshots": {
		Path:  "/snapshots",
		Query: []string{"per_page", "cursor", "description"},
	},
	"vultr.list_firewall_groups": {
		Path:  "/firewalls",
		Query: []string{"per_page", "cursor"},
	},
	"vultr.list_domains": {
		Path:  "/domains",
		Query: []string{"per_page", "cursor"},
	},
	"vultr.list_domain_records": {
		Path:       "/domains/{domain}/records",
		PathParams: map[string]string{"domain": "domain"},
		Query:      []string{"per_page", "cursor"},
	},
}

var vultrCollections = map[string]struct{ upstream, output string }{
	"vultr.list_instances":         {"instances", "instances"},
	"vultr.list_regions":           {"regions", "regions"},
	"vultr.list_plans":             {"plans", "plans"},
	"vultr.list_operating_systems": {"os", "operatingSystems"},
	"vultr.list_snapshots":         {"snapshots", "snapshots"},
	"vultr.list_firewall_groups":   {"firewall_groups", "firewallGroups"},
	"vultr.list_domains":           {"domains", "domains"},
	"vultr.list_domain_records":    {"records", "records"},
}

var vultrCamelToSnake = map[string]string{
	"mainIp": "main_ip", "firewallGroupId": "firewall_group_id", "showPendingCharges": "show_pending_charges",
	"osId": "os_id", "isoId": "iso_id", "snapshotId": "snapshot_id", "appId": "app_id",
	"imageId": "image_id", "enableIpv6": "enable_ipv6", "disablePublicIpv4": "disable_public_ipv4",
	"ddosProtection": "ddos_protection", "activationEmail": "activation_email",
	"sshKeyIds": "sshkey_id", "vpcIds": "attach_vpc", "userData": "user_data", "userScheme": "user_scheme",
	"operatingSystem": "os",
}

func (e *vultrExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Vultr",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("authorization", "Bearer "),
		Routes:  vultrRoutes,
		Prepare: vultrPrepare,
		ResolvePath: func(action, path string, input map[string]any) (string, error) {
			if action == "vultr.manage_instance_power" {
				return path + "/" + providers.JSEncode(providers.ProviderOptionalString(input, "operation")), nil
			}
			return path, nil
		},
		Validate: func(action string, input map[string]any) error {
			if perPage, ok, err := providers.ProviderOptionalInt(input, "perPage"); err != nil {
				return err
			} else if ok && (perPage < 1 || perPage > 500) {
				return contract.Errorf(contract.ErrInvalidInput, "perPage must be between 1 and 500.")
			}
			if action == "vultr.manage_instance_power" {
				operation := providers.ProviderOptionalString(input, "operation")
				if operation != "start" && operation != "reboot" && operation != "halt" {
					return contract.Errorf(contract.ErrInvalidInput, "operation must be start, reboot, or halt.")
				}
			}
			return nil
		},
		Message: func(payload any, _ int) string {
			return providers.ProviderRESTPayloadMessage(payload)
		},
		ExtraQuery: func(_ string, input map[string]any) map[string]string {
			if perPage, ok, _ := providers.ProviderOptionalInt(input, "perPage"); ok {
				return map[string]string{"per_page": strconv.Itoa(perPage)}
			}
			return nil
		},
		Transform: vultrTransform,
	}, req)
}

func vultrPrepare(_ string, input map[string]any) (map[string]any, error) {
	prepared := make(map[string]any, len(input))
	for key, value := range input {
		if target, ok := vultrCamelToSnake[key]; ok {
			prepared[target] = value
		} else {
			prepared[key] = value
		}
	}
	return prepared, nil
}

func vultrTransform(action string, payload any, _ http.Header, input map[string]any) (any, error) {
	object, ok := payload.(map[string]any)
	if !ok {
		if payload == nil {
			object = map[string]any{}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vultr response must be a JSON object.")
		}
	}
	switch action {
	case "vultr.get_account":
		account, ok := object["account"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vultr response is missing account.")
		}
		return map[string]any{"account": account}, nil
	case "vultr.get_instance", "vultr.create_instance", "vultr.update_instance":
		instance, ok := object["instance"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Vultr response is missing instance.")
		}
		return map[string]any{"instance": instance}, nil
	case "vultr.delete_instance":
		id, _ := input["instanceId"].(string)
		return map[string]any{"deleted": true, "instanceId": id}, nil
	case "vultr.manage_instance_power":
		id, _ := input["instanceId"].(string)
		operation, _ := input["operation"].(string)
		return map[string]any{"accepted": true, "instanceId": id, "operation": operation}, nil
	}
	collection, ok := vultrCollections[action]
	if !ok {
		return object, nil
	}
	items, ok := object[collection.upstream].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Vultr response is missing %s.", collection.upstream)
	}
	return map[string]any{collection.output: items, "meta": providers.ProviderNullableObject(object["meta"])}, nil
}
