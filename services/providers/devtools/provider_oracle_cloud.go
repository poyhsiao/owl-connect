package devtools

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	oracleDefaultRealm = "oc1"
	oracleCoreVersion  = "20160918"
)

var oracleRealmDomains = map[string]string{
	"oc1": "oraclecloud.com", "oc2": "oraclegovcloud.com", "oc3": "oraclegovcloud.com",
	"oc4": "oraclegovcloud.uk", "oc8": "oraclecloud8.com", "oc9": "oraclecloud9.com",
	"oc10": "oraclecloud10.com", "oc14": "oraclecloud14.com", "oc15": "oraclecloud15.com",
	"oc19": "oraclecloud.eu", "oc20": "oraclecloud20.com", "oc21": "oraclecloud21.com",
	"oc23": "oraclecloud23.com", "oc24": "oraclecloud24.com", "oc26": "oraclecloud26.com",
	"oc29": "oraclecloud29.com", "oc35": "oraclecloud35.com", "oc42": "oraclecloud42.com",
	"oc51": "oraclecloud51.com", "oc52": "oraclecloud52.com",
}

var (
	oracleFingerprintRe = regexp.MustCompile(`^(?:[0-9a-f]{2}:){15}[0-9a-f]{2}$`)
	oracleRegionRe      = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)+$`)
	oracleInstanceActs  = map[string]bool{
		"START": true, "STOP": true, "SOFTSTOP": true, "SOFTRESET": true, "RESET": true,
		"TERMINATE": true, "REBOOTMIGRATE": true,
	}
)

type oracleCredential struct {
	TenancyID            string `json:"tenancyId"`
	UserID               string `json:"userId"`
	Fingerprint          string `json:"fingerprint"`
	PrivateKey           string `json:"privateKey"`
	PrivateKeyPassphrase string `json:"privateKeyPassphrase"`
	Region               string `json:"region"`
	Realm                string `json:"realm"`
	DefaultCompartmentID string `json:"defaultCompartmentId"`
}

type oracleRoute struct {
	service    string
	method     string
	path       string
	pathID     string
	pathTypes  []string
	resultName string
	mode       string // list, entity, status
	query      map[string]string
	bodyKind   string
}

var oracleRoutes = map[string]oracleRoute{
	"oracle_cloud.list_instances":                         {service: "core", path: "/instances", resultName: "instances", mode: "list", query: map[string]string{"lifecycleState": "lifecycleState", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_instance":                           {service: "core", path: "/instances", pathID: "instanceId", pathTypes: []string{"instance"}, resultName: "instance", mode: "entity"},
	"oracle_cloud.launch_instance":                        {service: "core", method: http.MethodPost, path: "/instances", resultName: "instance", mode: "entity", bodyKind: "launch"},
	"oracle_cloud.terminate_instance":                     {service: "core", method: http.MethodDelete, path: "/instances", pathID: "instanceId", pathTypes: []string{"instance"}, mode: "status"},
	"oracle_cloud.update_instance":                        {service: "core", method: http.MethodPut, path: "/instances", pathID: "instanceId", pathTypes: []string{"instance"}, resultName: "instance", mode: "entity", bodyKind: "update_instance"},
	"oracle_cloud.instance_action":                        {service: "core", method: http.MethodPost, path: "/instances", pathID: "instanceId", pathTypes: []string{"instance"}, resultName: "instance", mode: "entity", query: map[string]string{"action": "action"}, bodyKind: "empty"},
	"oracle_cloud.list_images":                            {service: "core", path: "/images", resultName: "images", mode: "list", query: map[string]string{"operatingSystem": "operatingSystem", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_image":                              {service: "core", path: "/images", pathID: "imageId", pathTypes: []string{"image"}, resultName: "image", mode: "entity"},
	"oracle_cloud.list_vnic_attachments":                  {service: "core", path: "/vnicAttachments", resultName: "vnicAttachments", mode: "list", query: map[string]string{"instanceId": "instanceId", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_vnic_attachment":                    {service: "core", path: "/vnicAttachments", pathID: "vnicAttachmentId", pathTypes: []string{"vnicattachment"}, resultName: "vnicAttachment", mode: "entity"},
	"oracle_cloud.get_vnic":                               {service: "core", path: "/vnics", pathID: "vnicId", pathTypes: []string{"vnic"}, resultName: "vnic", mode: "entity"},
	"oracle_cloud.list_vcns":                              {service: "core", path: "/vcns", resultName: "vcns", mode: "list", query: map[string]string{"limit": "limit", "page": "page"}},
	"oracle_cloud.get_vcn":                                {service: "core", path: "/vcns", pathID: "vcnId", pathTypes: []string{"vcn"}, resultName: "vcn", mode: "entity"},
	"oracle_cloud.delete_vcn":                             {service: "core", method: http.MethodDelete, path: "/vcns", pathID: "vcnId", pathTypes: []string{"vcn"}, mode: "status"},
	"oracle_cloud.create_vcn":                             {service: "core", method: http.MethodPost, path: "/vcns", resultName: "vcn", mode: "entity", bodyKind: "create_vcn"},
	"oracle_cloud.list_subnets":                           {service: "core", path: "/subnets", resultName: "subnets", mode: "list", query: map[string]string{"vcnId": "vcnId", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_subnet":                             {service: "core", path: "/subnets", pathID: "subnetId", pathTypes: []string{"subnet"}, resultName: "subnet", mode: "entity"},
	"oracle_cloud.create_subnet":                          {service: "core", method: http.MethodPost, path: "/subnets", resultName: "subnet", mode: "entity", bodyKind: "create_subnet"},
	"oracle_cloud.list_security_lists":                    {service: "core", path: "/securityLists", resultName: "securityLists", mode: "list", query: map[string]string{"vcnId": "vcnId", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_security_list":                      {service: "core", path: "/securityLists", pathID: "securityListId", pathTypes: []string{"securitylist"}, resultName: "securityList", mode: "entity"},
	"oracle_cloud.list_network_security_groups":           {service: "core", path: "/networkSecurityGroups", resultName: "networkSecurityGroups", mode: "list", query: map[string]string{"vcnId": "vcnId", "vlanId": "vlanId", "limit": "limit", "page": "page"}},
	"oracle_cloud.get_network_security_group":             {service: "core", path: "/networkSecurityGroups", pathID: "networkSecurityGroupId", pathTypes: []string{"networksecuritygroup"}, resultName: "networkSecurityGroup", mode: "entity"},
	"oracle_cloud.list_alarms":                            {service: "monitoring", path: "/alarms", resultName: "alarms", mode: "list", query: map[string]string{"limit": "limit", "page": "page"}},
	"oracle_cloud.list_metric_definitions":                {service: "monitoring", method: http.MethodPost, path: "/metrics/actions/listMetrics", resultName: "metrics", mode: "list", bodyKind: "list_metric_definitions"},
	"oracle_cloud.get_metrics_data":                       {service: "monitoring", method: http.MethodPost, path: "/metrics/actions/summarizeMetricsData", resultName: "metricData", mode: "list", bodyKind: "get_metrics_data"},
	"oracle_cloud.list_compartments":                      {service: "identity", path: "/compartments", resultName: "compartments", mode: "list_compartments"},
	"oracle_cloud.get_tenancy":                            {service: "identity", path: "/tenancies", pathID: "tenancyId", pathTypes: []string{"tenancy"}, resultName: "tenancy", mode: "entity"},
	"oracle_cloud.get_current_tenancy":                    {service: "identity", path: "/tenancies", pathID: "@tenancyId", pathTypes: []string{"tenancy"}, resultName: "tenancy", mode: "entity"},
	"oracle_cloud.get_current_user":                       {service: "identity", path: "/users", pathID: "@userId", pathTypes: []string{"user"}, resultName: "user", mode: "entity"},
	"oracle_cloud.get_compartment_by_name":                {service: "identity", path: "/compartments", resultName: "compartment", mode: "compartment_by_name"},
	"oracle_cloud.list_availability_domains":              {service: "identity", path: "/availabilityDomains", resultName: "availabilityDomains", mode: "list"},
	"oracle_cloud.list_subscribed_regions":                {service: "identity", path: "@region_subscriptions", resultName: "regions", mode: "list"},
	"oracle_cloud.run_instance_agent_command":             {service: "instanceAgent", method: http.MethodPost, path: "/instanceAgentCommands", resultName: "commandExecution", mode: "command"},
	"oracle_cloud.list_instance_agent_command_executions": {service: "instanceAgent", path: "/instanceAgentCommandExecutions", resultName: "commandExecutions", mode: "list", query: map[string]string{"instanceId": "instanceId", "limit": "limit", "page": "page"}},
}

type oracleExecutor struct {
	client *http.Client
	bases  map[string]string
	key    *rsa.PrivateKey
	cred   oracleCredential
}

func NewOracleCloudExecutor() *oracleExecutor {
	return &oracleExecutor{client: http.DefaultClient}
}

func (e *oracleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := oracleRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var cred oracleCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The oracle_cloud Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &cred); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The oracle_cloud Connection credential must be a JSON object.")
	}
	cred.TenancyID = strings.TrimSpace(cred.TenancyID)
	cred.UserID = strings.TrimSpace(cred.UserID)
	cred.Fingerprint = strings.ToLower(strings.TrimSpace(cred.Fingerprint))
	cred.PrivateKey = strings.TrimSpace(cred.PrivateKey)
	cred.PrivateKeyPassphrase = strings.TrimSpace(cred.PrivateKeyPassphrase)
	cred.Region = strings.ToLower(strings.TrimSpace(cred.Region))
	cred.Realm = strings.ToLower(strings.TrimSpace(cred.Realm))
	cred.DefaultCompartmentID = strings.TrimSpace(cred.DefaultCompartmentID)
	if cred.Realm == "" {
		cred.Realm = oracleDefaultRealm
	}
	if cred.TenancyID == "" || cred.UserID == "" || cred.Fingerprint == "" || cred.PrivateKey == "" ||
		cred.Region == "" || cred.DefaultCompartmentID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "oracle_cloud needs tenancyId, userId, fingerprint, privateKey, region and defaultCompartmentId.")
	}
	if err := oracleRequireOCID(cred.TenancyID, "tenancyId", []string{"tenancy"}); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	if err := oracleRequireOCID(cred.UserID, "userId", []string{"user"}); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	if err := oracleRequireOCID(cred.DefaultCompartmentID, "defaultCompartmentId", []string{"compartment", "tenancy"}); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	if !oracleFingerprintRe.MatchString(cred.Fingerprint) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "fingerprint must be a colon-separated hexadecimal OCI API key fingerprint.")
	}
	if !oracleRegionRe.MatchString(cred.Region) {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "region must be a valid OCI region identifier.")
	}
	if _, ok := oracleRealmDomains[cred.Realm]; !ok {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "realm is not supported.")
	}
	key, err := oracleParsePrivateKey(cred.PrivateKey, cred.PrivateKeyPassphrase)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "privateKey must be a valid RSA private key in PEM format and privateKeyPassphrase must decrypt it.")
	}
	e.key = key
	e.cred = cred

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	result, err := e.execute(ctx, route, input)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, cred.PrivateKey, cred.PrivateKeyPassphrase)
	}
	return result, nil
}

func oracleParsePrivateKey(pemText, passphrase string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemText))
	if block == nil {
		return nil, fmt.Errorf("invalid PEM")
	}
	der := block.Bytes
	if x509.IsEncryptedPEMBlock(block) {
		if passphrase == "" {
			return nil, fmt.Errorf("passphrase required")
		}
		decrypted, err := x509.DecryptPEMBlock(block, []byte(passphrase))
		if err != nil {
			return nil, err
		}
		der = decrypted
	}
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	rsaKey, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("key is not RSA")
	}
	return rsaKey, nil
}

func oracleRequireOCID(value any, field string, types []string) error {
	text := providers.ProviderStringOrEmpty(value)
	if strings.TrimSpace(text) == "" {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	for _, kind := range types {
		if strings.HasPrefix(text, "ocid1."+kind+".") {
			return nil
		}
	}
	return contract.Errorf(contract.ErrInvalidInput, "%s must be an OCI %s OCID.", field, strings.Join(types, " or "))
}

func (e *oracleExecutor) baseURL(service string) string {
	if e.bases != nil {
		if value, ok := e.bases[service]; ok {
			return strings.TrimRight(value, "/")
		}
	}
	domain := oracleRealmDomains[e.cred.Realm]
	switch service {
	case "monitoring":
		return "https://telemetry." + e.cred.Region + "." + domain + "/20180401"
	case "identity":
		return "https://identity." + e.cred.Region + ".oci." + domain + "/20160918"
	case "instanceAgent":
		return "https://iaas." + e.cred.Region + "." + domain + "/20180530"
	default:
		return "https://iaas." + e.cred.Region + "." + domain + "/" + oracleCoreVersion
	}
}

func oracleListLimit(input map[string]any) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, "limit")
	if err != nil || !ok {
		return "", err
	}
	if value < 1 || value > 1000 {
		return "", contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 1000.")
	}
	return strconv.Itoa(value), nil
}

func (e *oracleExecutor) oracleQuery(route oracleRoute, input map[string]any) (url.Values, error) {
	query := url.Values{}
	if (route.mode == "list" || route.mode == "list_compartments" ||
		route.bodyKind == "list_metric_definitions" || route.bodyKind == "get_metrics_data") &&
		route.mode != "compartment_by_name" {
		if value := providers.ProviderOptionalString(input, "compartmentId"); value != "" {
			if err := oracleRequireOCID(value, "compartmentId", []string{"compartment", "tenancy"}); err != nil {
				return nil, err
			}
		}
		query.Set("compartmentId", e.compartment(input))
	}
	if route.query != nil {
		if _, needsLimit := route.query["limit"]; needsLimit {
			limit, err := oracleListLimit(input)
			if err != nil {
				return nil, err
			}
			if limit != "" {
				query.Set("limit", limit)
			}
		}
		for param, field := range route.query {
			if param == "limit" {
				continue
			}
			if param == "instanceId" || param == "vcnId" || param == "vlanId" {
				types := []string{"instance"}
				if param == "vcnId" {
					types = []string{"vcn"}
				}
				if param == "vlanId" {
					types = []string{"vlan"}
				}
				if value := providers.ProviderOptionalString(input, field); value != "" {
					if err := oracleRequireOCID(value, field, types); err != nil {
						return nil, err
					}
					query.Set(param, value)
				}
				continue
			}
			if value := providers.ProviderOptionalString(input, field); value != "" {
				query.Set(param, value)
			}
		}
	}
	switch route.mode {
	case "list_compartments":
		query.Set("compartmentIdInSubtree", "false")
		if value, ok := input["compartmentIdInSubtree"].(bool); ok {
			query.Set("compartmentIdInSubtree", strconv.FormatBool(value))
		}
		query.Set("accessLevel", "ANY")
		if value := providers.ProviderOptionalString(input, "accessLevel"); value != "" {
			query.Set("accessLevel", value)
		}
		if limit, err := oracleListLimit(input); err != nil {
			return nil, err
		} else if limit != "" {
			query.Set("limit", limit)
		}
		if page := providers.ProviderOptionalString(input, "page"); page != "" {
			query.Set("page", page)
		}
	case "compartment_by_name":
		parent, err := providers.ProviderInputString(input, "parentCompartmentId")
		if err != nil {
			return nil, err
		}
		if err := oracleRequireOCID(parent, "parentCompartmentId", []string{"compartment", "tenancy"}); err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		query.Set("compartmentId", parent)
		query.Set("name", name)
		query.Set("accessLevel", "ACCESSIBLE")
		query.Set("lifecycleState", "ACTIVE")
	case "list_metric_definitions":
		if value, ok := input["compartmentIdInSubtree"].(bool); ok {
			query.Set("compartmentIdInSubtree", strconv.FormatBool(value))
		}
		if limit, err := oracleListLimit(input); err != nil {
			return nil, err
		} else if limit != "" {
			query.Set("limit", limit)
		}
		if page := providers.ProviderOptionalString(input, "page"); page != "" {
			query.Set("page", page)
		}
	case "get_metrics_data":
		if value, ok := input["compartmentIdInSubtree"].(bool); ok {
			query.Set("compartmentIdInSubtree", strconv.FormatBool(value))
		}
	}
	return query, nil
}

func (e *oracleExecutor) compartment(input map[string]any) string {
	if value := providers.ProviderOptionalString(input, "compartmentId"); value != "" {
		return value
	}
	return e.cred.DefaultCompartmentID
}

func (e *oracleExecutor) requestPath(route oracleRoute, input map[string]any) (string, error) {
	path := route.path
	if path == "@region_subscriptions" {
		id := e.cred.TenancyID
		if value := providers.ProviderOptionalString(input, "tenancyId"); value != "" {
			if err := oracleRequireOCID(value, "tenancyId", []string{"tenancy"}); err != nil {
				return "", err
			}
			id = value
		}
		return "/tenancies/" + url.PathEscape(id) + "/regionSubscriptions", nil
	}
	if route.pathID != "" {
		id := ""
		switch {
		case route.pathID == "@tenancyId":
			id = e.cred.TenancyID
		case route.pathID == "@userId":
			id = e.cred.UserID
		default:
			var err error
			id, err = providers.ProviderInputString(input, route.pathID)
			if err != nil {
				return "", err
			}
			if err := oracleRequireOCID(id, route.pathID, route.pathTypes); err != nil {
				return "", err
			}
		}
		path += "/" + url.PathEscape(id)
	}
	return path, nil
}

func (e *oracleExecutor) oracleBody(route oracleRoute, input map[string]any) (any, error) {
	switch route.bodyKind {
	case "empty":
		return map[string]any{}, nil
	case "create_vcn":
		cidr, err := providers.ProviderInputString(input, "cidrBlock")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "displayName")
		if err != nil {
			return nil, err
		}
		return map[string]any{"compartmentId": e.compartment(input), "cidrBlock": cidr, "displayName": name}, nil
	case "create_subnet":
		vcnID, err := providers.ProviderInputString(input, "vcnId")
		if err != nil {
			return nil, err
		}
		if err := oracleRequireOCID(vcnID, "vcnId", []string{"vcn"}); err != nil {
			return nil, err
		}
		cidr, err := providers.ProviderInputString(input, "cidrBlock")
		if err != nil {
			return nil, err
		}
		name, err := providers.ProviderInputString(input, "displayName")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"compartmentId": e.compartment(input), "vcnId": vcnID,
			"cidrBlock": cidr, "displayName": name,
		}, nil
	case "launch":
		name, err := providers.ProviderInputString(input, "displayName")
		if err != nil {
			return nil, err
		}
		ad, err := providers.ProviderInputString(input, "availabilityDomain")
		if err != nil {
			return nil, err
		}
		imageID, err := providers.ProviderInputString(input, "imageId")
		if err != nil {
			return nil, err
		}
		if err := oracleRequireOCID(imageID, "imageId", []string{"image"}); err != nil {
			return nil, err
		}
		subnetID, err := providers.ProviderInputString(input, "subnetId")
		if err != nil {
			return nil, err
		}
		if err := oracleRequireOCID(subnetID, "subnetId", []string{"subnet"}); err != nil {
			return nil, err
		}
		shape := providers.ProviderOptionalString(input, "shape")
		if shape == "" {
			shape = "VM.Standard.E5.Flex"
		}
		config := map[string]any{}
		if ocpus, ok, err := providers.ProviderOptionalInt(input, "ocpus"); err != nil {
			return nil, err
		} else if ok {
			config["ocpus"] = ocpus
		}
		if memory, ok, err := providers.ProviderOptionalNumber(input, "memoryInGBs"); err != nil {
			return nil, err
		} else if ok {
			config["memoryInGBs"] = memory
		}
		body := map[string]any{
			"compartmentId": e.compartment(input), "displayName": name,
			"availabilityDomain": ad, "shape": shape,
			"sourceDetails":     map[string]any{"sourceType": "image", "imageId": imageID},
			"createVnicDetails": map[string]any{"subnetId": subnetID},
		}
		if len(config) > 0 {
			body["shapeConfig"] = config
		}
		return body, nil
	case "update_instance":
		config := map[string]any{}
		if ocpus, ok, err := providers.ProviderOptionalInt(input, "ocpus"); err != nil {
			return nil, err
		} else if ok {
			config["ocpus"] = ocpus
		}
		if memory, ok, err := providers.ProviderOptionalNumber(input, "memoryInGBs"); err != nil {
			return nil, err
		} else if ok {
			config["memoryInGBs"] = memory
		}
		if len(config) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "ocpus or memoryInGBs is required.")
		}
		return map[string]any{"shapeConfig": config}, nil
	case "list_metric_definitions":
		body := map[string]any{}
		if groupBy, _, err := providers.ProviderStringList(input, "groupBy"); err != nil {
			return nil, err
		} else if len(groupBy) > 0 {
			body["groupBy"] = groupBy
		}
		for _, key := range []string{"metricName", "namespace", "resourceGroup"} {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				target := key
				if key == "metricName" {
					target = "name"
				}
				body[target] = value
			}
		}
		return body, nil
	case "get_metrics_data":
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		namespace, err := providers.ProviderInputString(input, "namespace")
		if err != nil {
			return nil, err
		}
		endTime := providers.ProviderOptionalString(input, "endTime")
		if endTime == "" {
			endTime = time.Now().UTC().Format(time.RFC3339)
		}
		startTime := providers.ProviderOptionalString(input, "startTime")
		if startTime == "" {
			startTime = time.Now().UTC().Add(-3 * time.Hour).Format(time.RFC3339)
		}
		resolution := providers.ProviderOptionalString(input, "resolution")
		if resolution == "" {
			resolution = "1m"
		}
		body := map[string]any{
			"query": query, "namespace": namespace, "startTime": startTime,
			"endTime": endTime, "resolution": resolution,
		}
		if value := providers.ProviderOptionalString(input, "resourceGroup"); value != "" {
			body["resourceGroup"] = value
		}
		return body, nil
	case "run_instance_agent_command":
		instanceID, err := providers.ProviderInputString(input, "instanceId")
		if err != nil {
			return nil, err
		}
		if err := oracleRequireOCID(instanceID, "instanceId", []string{"instance"}); err != nil {
			return nil, err
		}
		displayName, err := providers.ProviderInputString(input, "displayName")
		if err != nil {
			return nil, err
		}
		script, err := providers.ProviderInputString(input, "script")
		if err != nil {
			return nil, err
		}
		timeout := 30
		if value, ok, err := providers.ProviderOptionalInt(input, "executionTimeoutInSeconds"); err != nil {
			return nil, err
		} else if ok {
			if value < 1 || value > 600 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "executionTimeoutInSeconds must be between 1 and 600.")
			}
			timeout = value
		}
		return map[string]any{
			"compartmentId": e.compartment(input), "displayName": displayName,
			"target": map[string]any{"instanceId": instanceID},
			"content": map[string]any{
				"source": map[string]any{"sourceType": "TEXT", "text": script},
				"output": map[string]any{"outputType": "TEXT"},
			},
			"executionTimeOutInSeconds": timeout,
		}, nil
	}
	return nil, nil
}

type oracleResponse struct {
	payload      any
	status       int
	nextPage     string
	opcRequestID string
}

func (e *oracleExecutor) call(ctx context.Context, method, base, path string, query url.Values, body any) (oracleResponse, error) {
	rawBody := ""
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return oracleResponse{}, contract.Errorf(contract.ErrInvalidInput, "The request body is not JSON serializable.")
		}
		rawBody = string(encoded)
	}
	target := strings.TrimRight(base, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return oracleResponse{}, contract.Errorf(contract.ErrInvalidInput, "The provider request URL is invalid.")
	}
	headers, err := e.sign(method, parsed, rawBody)
	if err != nil {
		return oracleResponse{}, err
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: headers}
	if rawBody != "" {
		call.RawBody = rawBody
	} else if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		call.Body = body
	}
	var responseHeader http.Header
	call.ResponseHeader = &responseHeader
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return oracleResponse{}, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 || (parseErr != nil && len(strings.TrimSpace(string(raw))) > 0) {
		message := providers.ProviderJSONErrorMessage(raw, "message")
		if message == "" {
			message = "Oracle Cloud Infrastructure request failed with HTTP " + http.StatusText(status)
		}
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return oracleResponse{}, contract.Errorf(contract.ErrCredentialInvalid, "OCI authorization failed: %s", message)
		}
		return oracleResponse{}, providers.ProviderStatusError(status, message)
	}
	return oracleResponse{
		payload: payload, status: status,
		nextPage:     responseHeader.Get("opc-next-page"),
		opcRequestID: responseHeader.Get("opc-request-id"),
	}, nil
}

func (e *oracleExecutor) sign(method string, parsed *url.URL, rawBody string) (map[string]string, error) {
	host := parsed.Host
	xDate := time.Now().UTC().Format(http.TimeFormat)
	headers := map[string]string{
		"host":   host,
		"x-date": xDate,
		"accept": "application/json",
	}
	signedNames := []string{"(request-target)", "host", "x-date"}
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		sum := sha256.Sum256([]byte(rawBody))
		headers["content-type"] = "application/json"
		headers["content-length"] = strconv.Itoa(len(rawBody))
		headers["x-content-sha256"] = base64.StdEncoding.EncodeToString(sum[:])
		signedNames = append(signedNames, "content-type", "content-length", "x-content-sha256")
	}
	requestTarget := strings.ToLower(method) + " " + parsed.RequestURI()
	lines := make([]string, 0, len(signedNames))
	for _, name := range signedNames {
		if name == "(request-target)" {
			lines = append(lines, "(request-target): "+requestTarget)
			continue
		}
		lines = append(lines, name+": "+headers[name])
	}
	digest := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	signature, err := rsa.SignPKCS1v15(rand.Reader, e.key, crypto.SHA256, digest[:])
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure request signing failed.")
	}
	keyID := e.cred.TenancyID + "/" + e.cred.UserID + "/" + e.cred.Fingerprint
	headers["authorization"] = fmt.Sprintf(
		`Signature version="1",keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		keyID, strings.Join(signedNames, " "), base64.StdEncoding.EncodeToString(signature),
	)
	return headers, nil
}

func (e *oracleExecutor) execute(ctx context.Context, route oracleRoute, input map[string]any) (any, error) {
	path, err := e.requestPath(route, input)
	if err != nil {
		return nil, err
	}
	query, err := e.oracleQuery(route, input)
	if err != nil {
		return nil, err
	}
	if route.mode == "instance_action" || route.query["action"] != "" {
		action := providers.ProviderOptionalString(input, "action")
		if !oracleInstanceActs[action] {
			return nil, contract.Errorf(contract.ErrInvalidInput, "action is invalid.")
		}
	}
	body, err := e.oracleBody(route, input)
	if err != nil {
		return nil, err
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	base := e.baseURL(route.service)
	response, err := e.call(ctx, method, base, path, query, body)
	if err != nil {
		return nil, err
	}
	switch route.mode {
	case "status":
		return map[string]any{"status": response.status, "opcRequestId": response.opcRequestID}, nil
	case "entity":
		record, ok := response.payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure returned an invalid %s.", route.resultName)
		}
		return map[string]any{route.resultName: record, "opcRequestId": response.opcRequestID}, nil
	case "list":
		items, ok := response.payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure list response must be an array.")
		}
		return map[string]any{route.resultName: items, "nextPage": oracleNullableString(response.nextPage), "opcRequestId": oracleNullableString(response.opcRequestID)}, nil
	case "list_compartments":
		items, ok := response.payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure list response must be an array.")
		}
		if providers.ProviderOptionalString(input, "page") == "" && providers.ProviderOptionalString(input, "compartmentId") == "" {
			if root, err := e.call(ctx, http.MethodGet, e.baseURL("identity"), "/compartments/"+url.PathEscape(e.cred.TenancyID), nil, nil); err == nil {
				if record, ok := root.payload.(map[string]any); ok {
					items = append(items, record)
				}
			}
		}
		return map[string]any{"compartments": items, "nextPage": oracleNullableString(response.nextPage), "opcRequestId": oracleNullableString(response.opcRequestID)}, nil
	case "compartment_by_name":
		items, _ := response.payload.([]any)
		name := providers.ProviderOptionalString(input, "name")
		var found any
		for _, item := range items {
			if record, ok := item.(map[string]any); ok && providers.ProviderStringOrEmpty(record["name"]) == name {
				found = record
				break
			}
		}
		return map[string]any{"compartment": found, "opcRequestId": oracleNullableString(response.opcRequestID)}, nil
	case "command":
		record, ok := response.payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure returned an invalid command.")
		}
		commandID := providers.ProviderStringOrEmpty(record["id"])
		if commandID == "" || !strings.HasPrefix(commandID, "ocid1.instanceagentcommand.") {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Oracle Cloud Infrastructure returned an invalid command id.")
		}
		statusQuery := url.Values{}
		statusQuery.Set("instanceId", providers.ProviderOptionalString(input, "instanceId"))
		status, err := e.call(ctx, http.MethodGet, e.baseURL("instanceAgent"),
			"/instanceAgentCommands/"+url.PathEscape(commandID)+"/status", statusQuery, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"commandExecution": status.payload, "opcRequestId": oracleNullableString(status.opcRequestID)}, nil
	}
	return response.payload, nil
}

func oracleNullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}
