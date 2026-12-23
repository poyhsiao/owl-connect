package finance

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const beaconchainTestCredentials = `{"apiKey":"secret"}`

const beaconchainTestRange = `"range":{"slot":{"start":1,"end":2},"epoch":{"start":3,"end":4},"timestamp":{"start":5,"end":6}}`

func beaconchainValidatorFixture() string {
	return `{"validator":{"index":1,"public_key":"0xpk"},"slashed":false,"status":"active","online":true,` +
		`"finality":"finalized","balances":{"current":"32","effective":32},` +
		`"withdrawal_credentials":{"type":"0x01","prefix":"0x01","credential":"abc","address":"0xaddr"},` +
		`"life_cycle_epochs":{"activation_eligibility":1,"activation":2,"exit":3,"withdrawable":4}}`
}

func TestBeaconchainExecutorActions(t *testing.T) {
	t.Parallel()

	var lastRequest *http.Request
	var lastBody []byte
	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		lastRequest = r
		lastBody, _ = io.ReadAll(r.Body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})

	executor := NewBeaconchainExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	execute := func(action string, input map[string]any) map[string]any {
		t.Helper()
		out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    action,
			Input:       input,
			Credentials: beaconchainTestCredentials,
		})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		result, ok := out.(map[string]any)
		if !ok {
			t.Fatalf("%s output = %#v", action, out)
		}
		if lastRequest.Method != http.MethodPost {
			t.Fatalf("%s method = %s", action, lastRequest.Method)
		}
		if got := lastRequest.Header.Get("Authorization"); got != "Bearer secret" {
			t.Fatalf("%s Authorization = %q", action, got)
		}

		return result
	}
	requestBody := func() map[string]any {
		t.Helper()
		var payload map[string]any
		if err := json.Unmarshal(lastBody, &payload); err != nil {
			t.Fatalf("request body = %q: %v", lastBody, err)
		}

		return payload
	}

	status, body = http.StatusOK, `{"data":{"finality":"finalized",
		"deposit_queue":{"churn":"100","deposit_count":2,"balance":"200","estimated_processed_at":1700},
		"exit_queue":{"churn":50,"count":1,"balance":"100","estimated_processed_at":1800},
		"withdrawal_sweep":{"last_swept_validator_index":10,"estimated_sweep_delay":20}}}`
	result := execute("beaconchain.get_staking_queues", map[string]any{})
	if lastRequest.URL.Path != "/api/v2/ethereum/queues" {
		t.Fatalf("get_staking_queues path = %s", lastRequest.URL.Path)
	}
	if payload := requestBody(); payload["chain"] != "mainnet" {
		t.Fatalf("get_staking_queues body = %#v", payload)
	}
	queues, _ := result["queues"].(map[string]any)
	if queues["finality"] != "finalized" {
		t.Fatalf("queues = %#v", queues)
	}
	deposit, _ := queues["depositQueue"].(map[string]any)
	if deposit["churnWei"] != "100" || deposit["depositCount"] != 2 || deposit["balanceWei"] != "200" || deposit["estimatedProcessedAt"] != 1700 {
		t.Fatalf("depositQueue = %#v", deposit)
	}
	exit, _ := queues["exitQueue"].(map[string]any)
	if exit["churnWei"] != "50" || exit["count"] != 1 {
		t.Fatalf("exitQueue = %#v", exit)
	}
	sweep, _ := queues["withdrawalSweep"].(map[string]any)
	if sweep["lastSweptValidatorIndex"] != 10 || sweep["estimatedSweepDelay"] != 20 {
		t.Fatalf("withdrawalSweep = %#v", sweep)
	}

	status, body = http.StatusOK, `{"data":{
		"finality":"finalized",
		"beaconscore":{"total":90.5,"attestation":80,"proposal":70,"sync_committee":60},
		"duties":{
			"attestation":{"included":1,"assigned":2,"correct_head":3,"correct_source":4,"correct_target":5,
				"valuable_correct_head":6,"valuable_correct_source":7,"valuable_correct_target":8,
				"avg_inclusion_delay":1.5,"avg_inclusion_delay_excluding_missed_slots":2.5,"missed":9},
			"sync_committee":{"successful":1,"assigned":2,"missed":3,"scheduled":4},
			"proposal":{"successful":1,"assigned":2,"missed":3,"included_slashings":4}
		}},`+beaconchainTestRange+`}`
	result = execute("beaconchain.get_network_performance", map[string]any{"chain": "hoodi", "evaluationWindow": "7d"})
	if lastRequest.URL.Path != "/api/v2/ethereum/performance-aggregate" {
		t.Fatalf("get_network_performance path = %s", lastRequest.URL.Path)
	}
	payload := requestBody()
	if payload["chain"] != "hoodi" {
		t.Fatalf("get_network_performance chain = %#v", payload["chain"])
	}
	if rangeBody, _ := payload["range"].(map[string]any); rangeBody["evaluation_window"] != "7d" {
		t.Fatalf("get_network_performance range = %#v", payload["range"])
	}
	performance, _ := result["performance"].(map[string]any)
	score, _ := performance["beaconScore"].(map[string]any)
	if performance["finality"] != "finalized" || score["total"] != 90.5 || score["syncCommittee"] != float64(60) {
		t.Fatalf("performance = %#v", performance)
	}
	duties, _ := performance["duties"].(map[string]any)
	attestation, _ := duties["attestation"].(map[string]any)
	if attestation["correctHead"] != 3 || attestation["avgInclusionDelay"] != 1.5 || attestation["missed"] != 9 {
		t.Fatalf("attestation = %#v", attestation)
	}
	sync, _ := duties["syncCommittee"].(map[string]any)
	if sync["scheduled"] != 4 {
		t.Fatalf("syncCommittee = %#v", sync)
	}
	proposal, _ := duties["proposal"].(map[string]any)
	if proposal["includedSlashings"] != 4 {
		t.Fatalf("proposal = %#v", proposal)
	}

	status, body = http.StatusOK, `{"data":[`+beaconchainValidatorFixture()+`],`+beaconchainTestRange+`}`
	result = execute("beaconchain.get_validator", map[string]any{"validatorIdentifier": "0xpk"})
	if lastRequest.URL.Path != "/api/v2/ethereum/validators" {
		t.Fatalf("get_validator path = %s", lastRequest.URL.Path)
	}
	validator, _ := result["validator"].(map[string]any)
	if validator["validatorIndex"] != 1 || validator["publicKey"] != "0xpk" || validator["slashed"] != false || validator["online"] != true {
		t.Fatalf("get_validator = %#v", validator)
	}
	balances, _ := validator["balances"].(map[string]any)
	if balances["currentGwei"] != "32" || balances["effectiveGwei"] != "32" {
		t.Fatalf("get_validator balances = %#v", balances)
	}
	credentials, _ := validator["withdrawalCredentials"].(map[string]any)
	if credentials["address"] != "0xaddr" {
		t.Fatalf("get_validator credentials = %#v", credentials)
	}
	lifeCycle, _ := validator["lifeCycleEpochs"].(map[string]any)
	if lifeCycle["withdrawable"] != 4 {
		t.Fatalf("get_validator lifeCycle = %#v", lifeCycle)
	}
	normalizedRange, _ := result["range"].(map[string]any)
	if slot, _ := normalizedRange["slot"].(map[string]any); slot["end"] != 2 {
		t.Fatalf("get_validator range = %#v", normalizedRange)
	}

	status, body = http.StatusOK, `{"data":[`+beaconchainValidatorFixture()+`],`+beaconchainTestRange+
		`,"paging":{"next_cursor":"n","prev_cursor":null,"page_size":5}}`
	result = execute("beaconchain.list_validators", map[string]any{
		"validatorIdentifiers": []any{"0xpk", 12},
		"chain":                "hoodi",
		"cursor":               "c",
		"pageSize":             5,
	})
	payload = requestBody()
	validatorBody, _ := payload["validator"].(map[string]any)
	identifiers, _ := validatorBody["validator_identifiers"].([]any)
	if len(identifiers) != 2 || identifiers[1] != float64(12) {
		t.Fatalf("list_validators identifiers = %#v", identifiers)
	}
	if payload["chain"] != "hoodi" || payload["cursor"] != "c" || payload["page_size"] != float64(5) {
		t.Fatalf("list_validators body = %#v", payload)
	}
	if validators, _ := result["validators"].([]any); len(validators) != 1 {
		t.Fatalf("list_validators = %#v", result["validators"])
	}
	paging, _ := result["paging"].(map[string]any)
	if paging["nextCursor"] != "n" || paging["previousCursor"] != nil || paging["pageSize"] != 5 {
		t.Fatalf("list_validators paging = %#v", paging)
	}

	status, body = http.StatusOK, `{"data":[{"validator":{"index":1,"public_key":"0xpk"},"total":"10","total_reward":"12","total_penalty":"2"}],`+
		beaconchainTestRange+`,"paging":{"next_cursor":null,"prev_cursor":"p","page_size":3}}`
	result = execute("beaconchain.get_validator_consensus_rewards", map[string]any{
		"validatorIdentifiers": []any{"0xpk"},
		"epoch":                3,
		"cursor":               "c",
		"pageSize":             3,
	})
	if lastRequest.URL.Path != "/api/v2/ethereum/validators/rewards-list" {
		t.Fatalf("rewards path = %s", lastRequest.URL.Path)
	}
	payload = requestBody()
	if payload["epoch"] != float64(3) || payload["cursor"] != "c" || payload["page_size"] != float64(3) {
		t.Fatalf("rewards body = %#v", payload)
	}
	rewards, _ := result["rewards"].([]any)
	if len(rewards) != 1 {
		t.Fatalf("rewards = %#v", result["rewards"])
	}
	reward, _ := rewards[0].(map[string]any)
	if reward["validatorIndex"] != 1 || reward["publicKey"] != "0xpk" || reward["totalGwei"] != "10" ||
		reward["totalRewardGwei"] != "12" || reward["totalPenaltyGwei"] != "2" {
		t.Fatalf("reward = %#v", reward)
	}
}

func TestBeaconchainExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[]}`)
	})
	executor := NewBeaconchainExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name   string
		action string
		input  map[string]any
	}{
		{"bad chain", "beaconchain.get_staking_queues", map[string]any{"chain": "goerli"}},
		{"missing window", "beaconchain.get_network_performance", map[string]any{}},
		{"missing identifier", "beaconchain.get_validator", map[string]any{}},
		{"bad identifier", "beaconchain.get_validator", map[string]any{"validatorIdentifier": true}},
		{"empty identifiers", "beaconchain.list_validators", map[string]any{"validatorIdentifiers": []any{}}},
		{"bad page size", "beaconchain.list_validators", map[string]any{"validatorIdentifiers": []any{"0xpk"}, "pageSize": 11}},
		{"negative epoch", "beaconchain.get_validator_consensus_rewards", map[string]any{"validatorIdentifiers": []any{"0xpk"}, "epoch": -1}},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    test.action,
				Input:       test.input,
				Credentials: beaconchainTestCredentials,
			})
			providertest.AssertRuntimeCode(t, err, "invalid_input")
		})
	}
}

func TestBeaconchainExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	status := http.StatusOK
	body := "{}"
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	})
	executor := NewBeaconchainExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	for _, test := range []struct {
		name       string
		status     int
		body       string
		code       string
		statusCode int
	}{
		{"server error", http.StatusInternalServerError, `{"error":"boom"}`, "provider_error", http.StatusBadGateway},
		{"rate limit", http.StatusTooManyRequests, `{"error":"slow"}`, "rate_limited", http.StatusTooManyRequests},
		{"unauthorized", http.StatusUnauthorized, `{"error":"bad key"}`, "provider_error", http.StatusBadGateway},
		{"bad request", http.StatusBadRequest, `{"error":"bad"}`, "provider_error", http.StatusBadRequest},
		{"empty success", http.StatusOK, "", "provider_error", http.StatusBadGateway},
		{"invalid json", http.StatusOK, "not-json", "provider_error", http.StatusBadGateway},
		{"missing data", http.StatusOK, `{}`, "provider_error", http.StatusBadGateway},
	} {
		t.Run(test.name, func(t *testing.T) {
			status, body = test.status, test.body
			_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
				ActionID:    "beaconchain.get_staking_queues",
				Credentials: beaconchainTestCredentials,
			})
			providertest.RequireRuntimeStatus(t, err, test.code, test.statusCode)
		})
	}
}

func TestBeaconchainExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := NewBeaconchainExecutor()
	for _, credentials := range []string{"", "not-json", `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "beaconchain.get_staking_queues",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
