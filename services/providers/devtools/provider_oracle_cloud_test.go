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
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func oracleTestCredentials(t *testing.T) (string, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	pemText := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	encoded, _ := json.Marshal(map[string]string{
		"tenancyId":            "ocid1.tenancy.oc1..example",
		"userId":               "ocid1.user.oc1..example",
		"fingerprint":          "aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99",
		"privateKey":           pemText,
		"region":               "us-ashburn-1",
		"defaultCompartmentId": "ocid1.compartment.oc1..example",
	})
	return string(encoded), &key.PublicKey
}

func oracleVerifySignature(t *testing.T, r *http.Request, pub *rsa.PublicKey) {
	t.Helper()
	auth := r.Header.Get("authorization")
	if !strings.HasPrefix(auth, `Signature version="1"`) || !strings.Contains(auth, `algorithm="rsa-sha256"`) {
		t.Errorf("missing OCI signature: %q", auth)
		return
	}
	parts := map[string]string{}
	for _, segment := range strings.Split(strings.TrimPrefix(auth, `Signature version="1",`), ",") {
		kv := strings.SplitN(strings.TrimSpace(segment), "=", 2)
		if len(kv) == 2 {
			parts[kv[0]] = strings.Trim(kv[1], `"`)
		}
	}
	if parts["keyId"] != "ocid1.tenancy.oc1..example/ocid1.user.oc1..example/aa:bb:cc:dd:ee:ff:00:11:22:33:44:55:66:77:88:99" {
		t.Errorf("unexpected keyId: %q", parts["keyId"])
	}
	names := strings.Fields(parts["headers"])
	lines := make([]string, 0, len(names))
	for _, name := range names {
		if name == "(request-target)" {
			lines = append(lines, "(request-target): "+strings.ToLower(r.Method)+" "+r.RequestURI)
			continue
		}
		value := r.Header.Get(name)
		if name == "host" {
			value = r.Host
		}
		if name == "content-length" && value == "" {
			value = strconv.FormatInt(r.ContentLength, 10)
		}
		lines = append(lines, name+": "+value)
	}
	digest := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	sig, err := base64.StdEncoding.DecodeString(parts["signature"])
	if err != nil {
		t.Errorf("invalid signature encoding: %v", err)
		return
	}
	if err := rsa.VerifyPKCS1v15(pub, crypto.SHA256, digest[:], sig); err != nil {
		t.Errorf("OCI signature verification failed: %v (signed=%q)", err, strings.Join(lines, "\n"))
	}
}

func newOracleTestExecutor(t *testing.T, pub *rsa.PublicKey, handler http.HandlerFunc) *oracleExecutor {
	t.Helper()
	server := providertest.NewProviderTestServer(t, handler)
	executor := NewOracleCloudExecutor()
	executor.bases = map[string]string{
		"core": server.URL, "identity": server.URL, "monitoring": server.URL, "instanceAgent": server.URL,
	}
	_ = pub
	return executor
}

func oracleTestIsListPath(r *http.Request) bool {
	if r.Method == http.MethodPost {
		return r.URL.Path == "/metrics/actions/listMetrics" || r.URL.Path == "/metrics/actions/summarizeMetricsData"
	}
	if r.Method != http.MethodGet {
		return false
	}
	paths := map[string]bool{
		"/instances": true, "/images": true, "/vnicAttachments": true, "/vcns": true,
		"/subnets": true, "/securityLists": true, "/networkSecurityGroups": true,
		"/alarms": true, "/compartments": true,
		"/availabilityDomains": true, "/instanceAgentCommandExecutions": true,
	}
	if paths[r.URL.Path] {
		return true
	}
	return strings.HasSuffix(r.URL.Path, "/regionSubscriptions")
}

func TestOracleCloudActions(t *testing.T) {
	t.Parallel()
	creds, pub := oracleTestCredentials(t)
	var methods []string
	executor := newOracleTestExecutor(t, pub, func(w http.ResponseWriter, r *http.Request) {
		oracleVerifySignature(t, r, pub)
		methods = append(methods, r.Method)
		raw, _ := io.ReadAll(r.Body)
		if r.Method == http.MethodPost || r.Method == http.MethodPut {
			if r.Header.Get("content-type") != "application/json" || r.Header.Get("x-content-sha256") == "" {
				t.Errorf("missing body signing headers")
			}
			sum := sha256.Sum256(raw)
			if r.Header.Get("x-content-sha256") != base64.StdEncoding.EncodeToString(sum[:]) {
				t.Errorf("x-content-sha256 mismatch")
			}
		}
		w.Header().Set("opc-request-id", "req-1")
		w.Header().Set("opc-next-page", "page-2")
		w.Header().Set("content-type", "application/json")
		switch {
		case strings.Contains(r.URL.Path, "/instanceAgentCommands/") && strings.HasSuffix(r.URL.Path, "/status"):
			_, _ = w.Write([]byte(`{"lifecycleState":"SUCCEEDED","output":"done"}`))
		case r.URL.Path == "/instanceAgentCommands" && r.Method == http.MethodPost:
			_, _ = w.Write([]byte(`{"id":"ocid1.instanceagentcommand.oc1..created"}`))
		case r.Method == http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
		case oracleTestIsListPath(r):
			_, _ = w.Write([]byte(`[{"id":"item-1","name":"Child"}]`))
		default:
			_, _ = w.Write([]byte(`{"id":"ocid1.instance.oc1..created","name":"Resource"}`))
		}
	})

	cases := []struct {
		action string
		input  map[string]any
		key    string
	}{
		{"oracle_cloud.list_instances", map[string]any{"limit": 10}, "instances"},
		{"oracle_cloud.get_instance", map[string]any{"instanceId": "ocid1.instance.oc1..a"}, "instance"},
		{"oracle_cloud.launch_instance", map[string]any{
			"displayName": "vm", "availabilityDomain": "AD-1",
			"imageId": "ocid1.image.oc1..a", "subnetId": "ocid1.subnet.oc1..a",
		}, "instance"},
		{"oracle_cloud.terminate_instance", map[string]any{"instanceId": "ocid1.instance.oc1..a"}, "status"},
		{"oracle_cloud.update_instance", map[string]any{"instanceId": "ocid1.instance.oc1..a", "ocpus": 2}, "instance"},
		{"oracle_cloud.instance_action", map[string]any{"instanceId": "ocid1.instance.oc1..a", "action": "START"}, "instance"},
		{"oracle_cloud.list_images", map[string]any{}, "images"},
		{"oracle_cloud.get_image", map[string]any{"imageId": "ocid1.image.oc1..a"}, "image"},
		{"oracle_cloud.list_vnic_attachments", map[string]any{}, "vnicAttachments"},
		{"oracle_cloud.get_vnic_attachment", map[string]any{"vnicAttachmentId": "ocid1.vnicattachment.oc1..a"}, "vnicAttachment"},
		{"oracle_cloud.list_vcns", map[string]any{}, "vcns"},
		{"oracle_cloud.get_vcn", map[string]any{"vcnId": "ocid1.vcn.oc1..a"}, "vcn"},
		{"oracle_cloud.delete_vcn", map[string]any{"vcnId": "ocid1.vcn.oc1..a"}, "status"},
		{"oracle_cloud.create_vcn", map[string]any{"cidrBlock": "10.0.0.0/16", "displayName": "vcn"}, "vcn"},
		{"oracle_cloud.list_subnets", map[string]any{}, "subnets"},
		{"oracle_cloud.get_subnet", map[string]any{"subnetId": "ocid1.subnet.oc1..a"}, "subnet"},
		{"oracle_cloud.create_subnet", map[string]any{"vcnId": "ocid1.vcn.oc1..a", "cidrBlock": "10.0.1.0/24", "displayName": "sub"}, "subnet"},
		{"oracle_cloud.list_security_lists", map[string]any{}, "securityLists"},
		{"oracle_cloud.get_security_list", map[string]any{"securityListId": "ocid1.securitylist.oc1..a"}, "securityList"},
		{"oracle_cloud.list_network_security_groups", map[string]any{}, "networkSecurityGroups"},
		{"oracle_cloud.get_network_security_group", map[string]any{"networkSecurityGroupId": "ocid1.networksecuritygroup.oc1..a"}, "networkSecurityGroup"},
		{"oracle_cloud.get_vnic", map[string]any{"vnicId": "ocid1.vnic.oc1..a"}, "vnic"},
		{"oracle_cloud.list_alarms", map[string]any{}, "alarms"},
		{"oracle_cloud.list_metric_definitions", map[string]any{"namespace": "oci_computeagent"}, "metrics"},
		{"oracle_cloud.get_metrics_data", map[string]any{"query": "CpuUtilization[1m].mean()", "namespace": "oci_computeagent"}, "metricData"},
		{"oracle_cloud.list_compartments", map[string]any{}, "compartments"},
		{"oracle_cloud.get_tenancy", map[string]any{"tenancyId": "ocid1.tenancy.oc1..a"}, "tenancy"},
		{"oracle_cloud.get_current_tenancy", map[string]any{}, "tenancy"},
		{"oracle_cloud.get_current_user", map[string]any{}, "user"},
		{"oracle_cloud.get_compartment_by_name", map[string]any{"name": "Child", "parentCompartmentId": "ocid1.tenancy.oc1..example"}, "compartment"},
		{"oracle_cloud.list_availability_domains", map[string]any{}, "availabilityDomains"},
		{"oracle_cloud.list_subscribed_regions", map[string]any{}, "regions"},
		{"oracle_cloud.run_instance_agent_command", map[string]any{"instanceId": "ocid1.instance.oc1..a", "displayName": "check", "script": "echo hi"}, "commandExecution"},
		{"oracle_cloud.list_instance_agent_command_executions", map[string]any{"instanceId": "ocid1.instance.oc1..a"}, "commandExecutions"},
	}
	for _, tc := range cases {
		t.Run(tc.action, func(t *testing.T) {
			result, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID: tc.action, Credentials: creds, Input: tc.input,
			})
			if err != nil {
				t.Fatalf("Execute(%s) failed: %v", tc.action, err)
			}
			record, ok := result.(map[string]any)
			if !ok || record[tc.key] == nil {
				t.Fatalf("Execute(%s) = %#v", tc.action, result)
			}
		})
	}
	if len(methods) != len(cases)+2 {
		t.Fatalf("request count = %d, want %d", len(methods), len(cases)+2)
	}
}

func TestOracleCloudValidationAndErrors(t *testing.T) {
	t.Parallel()
	creds, pub := oracleTestCredentials(t)
	executor := newOracleTestExecutor(t, pub, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})

	_, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: "bad"})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: `{"tenancyId":"ocid1.tenancy.oc1..a"}`})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	badKey := strings.Replace(creds, `"privateKey":`, `"privateKey":"not-a-pem","ignored":`, 1)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: badKey})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.unknown", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrActionNotFound.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.get_instance", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.get_instance", Credentials: creds, Input: map[string]any{"instanceId": "not-an-ocid"}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: creds, Input: map[string]any{"limit": 2000}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)
	_, err = executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.instance_action", Credentials: creds, Input: map[string]any{
		"instanceId": "ocid1.instance.oc1..a", "action": "BOGUS",
	}})
	providertest.AssertRuntimeCode(t, err, contract.ErrInvalidInput.Code)

	denied := newOracleTestExecutor(t, pub, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"code":"NotAuthorizedOrNotFound","message":"unauthorized"}`))
	})
	_, err = denied.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrCredentialInvalid.Code)

	limited := newOracleTestExecutor(t, pub, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("content-type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"message":"rate limited"}`))
	})
	_, err = limited.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: creds})
	providertest.RequireRuntimeStatus(t, err, "rate_limited", http.StatusTooManyRequests)

	invalid := newOracleTestExecutor(t, pub, func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, "not json")
	})
	_, err = invalid.Execute(context.Background(), contract.ExecuteRequest{ActionID: "oracle_cloud.list_instances", Credentials: creds})
	providertest.AssertRuntimeCode(t, err, contract.ErrProviderRequest.Code)
}
