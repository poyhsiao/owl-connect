package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const aliyunACKAPIVersion = "2015-12-15"

type aliyunACKExecutor struct {
	client   *http.Client
	endpoint string
	now      func() time.Time
}

func NewAliyunACKExecutor() *aliyunACKExecutor {
	return &aliyunACKExecutor{client: http.DefaultClient, now: time.Now}
}

func (e *aliyunACKExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "aliyun_ack.get_temporary_kubeconfig" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	cred, err := parseAliyunCustomCredential(req.Credentials, "Alibaba Cloud ACK", "accessKeyId", "accessKeySecret")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	clusterID, err := aliyunRequiredInput(input, "clusterId")
	if err != nil {
		return nil, err
	}
	regionID, err := aliyunRequiredInput(input, "regionId")
	if err != nil {
		return nil, err
	}
	duration, err := aliyunOptionalInt(input, "temporaryDurationMinutes", 0, 15, 4320)
	if err != nil {
		return nil, err
	}
	if duration == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "temporaryDurationMinutes is required.")
	}
	privateIP, _, err := providers.ProviderOptionalBool(input, "privateIpAddress")
	if err != nil {
		return nil, err
	}

	host := e.endpoint
	if host == "" {
		host = "cs." + regionID + ".aliyuncs.com"
	}
	path := "/k8s/" + aliyunPercentEncode(clusterID) + "/user_config"
	query := url.Values{
		"PrivateIpAddress":         {strings.ToLower(strconv.FormatBool(privateIP))},
		"TemporaryDurationMinutes": {strconv.Itoa(duration)},
	}
	now := time.Now().UTC()
	if e.now != nil {
		now = e.now().UTC()
	}
	parsedHost, err := url.Parse("https://" + strings.TrimPrefix(strings.TrimPrefix(host, "https://"), "http://"))
	if err != nil || parsedHost.Host == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "endpoint is invalid.")
	}
	query, headers := aliyunACS3Sign(http.MethodGet, parsedHost.Host, path, query,
		cred.values["accessKeyId"], cred.values["accessKeySecret"], cred.values["securityToken"],
		"DescribeClusterUserKubeconfig", aliyunACKAPIVersion, now, providers.RandomUUID())

	target := "https://" + strings.TrimPrefix(host, "https://")
	if strings.HasPrefix(host, "http://") {
		target = host
	} else {
		target = "https://" + host
	}
	target += path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: headers,
	})
	if err != nil {
		return nil, cred.redact(err)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, cred.redact(aliyunJSONError(raw, status, "aliyun_ack", cred.values["accessKeySecret"]))
	}
	if parseErr != nil {
		return nil, cred.redact(contract.Errorf(contract.ErrProviderRequest, "aliyun_ack returned invalid JSON."))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aliyun_ack returned an unexpected payload.")
	}
	config, ok := record["config"].(string)
	if !ok || strings.TrimSpace(config) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aliyun_ack response missing config.")
	}
	expiration, ok := record["expiration"].(string)
	if !ok || strings.TrimSpace(expiration) == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "aliyun_ack response missing expiration.")
	}
	return map[string]any{"config": config, "expiration": expiration}, nil
}
