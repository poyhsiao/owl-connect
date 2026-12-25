package finance

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const beaconchainAPIBaseURL = "https://beaconcha.in"

// beaconchainExecutor implements the Beaconcha.in staking reads.
type beaconchainExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBeaconchainExecutor() *beaconchainExecutor {
	return &beaconchainExecutor{client: http.DefaultClient, baseURL: beaconchainAPIBaseURL}
}

func (e *beaconchainExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "beaconchain.get_staking_queues", "beaconchain.get_network_performance", "beaconchain.get_validator",
		"beaconchain.list_validators", "beaconchain.get_validator_consensus_rewards":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Beaconcha.in", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	chain, err := beaconchainChain(req.Input)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "beaconchain.get_staking_queues":
		return e.getStakingQueues(ctx, auth, secret, chain)
	case "beaconchain.get_network_performance":
		window, err := providers.ProviderInputString(req.Input, "evaluationWindow")
		if err != nil {
			return nil, err
		}

		return e.getNetworkPerformance(ctx, auth, secret, chain, strings.TrimSpace(window))
	case "beaconchain.get_validator":
		identifier, err := beaconchainIdentifier(req.Input["validatorIdentifier"], "validatorIdentifier")
		if err != nil {
			return nil, err
		}

		return e.getValidator(ctx, auth, secret, chain, identifier)
	case "beaconchain.list_validators":
		identifiers, err := beaconchainIdentifiers(req.Input["validatorIdentifiers"])
		if err != nil {
			return nil, err
		}
		cursor, pageSize, err := beaconchainPaging(req.Input)
		if err != nil {
			return nil, err
		}

		return e.listValidators(ctx, auth, secret, chain, identifiers, cursor, pageSize)
	default:
		identifiers, err := beaconchainIdentifiers(req.Input["validatorIdentifiers"])
		if err != nil {
			return nil, err
		}
		cursor, pageSize, err := beaconchainPaging(req.Input)
		if err != nil {
			return nil, err
		}
		epoch, hasEpoch, err := providers.ProviderOptionalInt(req.Input, "epoch")
		if err != nil {
			return nil, err
		}
		if hasEpoch && epoch < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "epoch must be a non-negative integer")
		}

		return e.getValidatorConsensusRewards(ctx, auth, secret, chain, identifiers, cursor, pageSize, epoch, hasEpoch)
	}
}

func (e *beaconchainExecutor) getStakingQueues(ctx context.Context, auth providers.APIKeyAuth, secret, chain string) (any, error) {
	payload, err := e.request(ctx, auth, secret, "/api/v2/ethereum/queues", map[string]any{"chain": chain})
	if err != nil {
		return nil, err
	}
	data, err := beaconchainObject(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	depositQueue, err := beaconchainObject(data["deposit_queue"], "data.deposit_queue")
	if err != nil {
		return nil, err
	}
	exitQueue, err := beaconchainObject(data["exit_queue"], "data.exit_queue")
	if err != nil {
		return nil, err
	}
	withdrawalSweep, err := beaconchainObject(data["withdrawal_sweep"], "data.withdrawal_sweep")
	if err != nil {
		return nil, err
	}

	finality, err := beaconchainString(data["finality"], "data.finality")
	if err != nil {
		return nil, err
	}
	depositChurn, err := beaconchainScalarString(depositQueue["churn"], "data.deposit_queue.churn")
	if err != nil {
		return nil, err
	}
	depositCount, err := beaconchainInteger(depositQueue["deposit_count"], "data.deposit_queue.deposit_count")
	if err != nil {
		return nil, err
	}
	depositBalance, err := beaconchainScalarString(depositQueue["balance"], "data.deposit_queue.balance")
	if err != nil {
		return nil, err
	}
	depositProcessed, err := beaconchainInteger(depositQueue["estimated_processed_at"], "data.deposit_queue.estimated_processed_at")
	if err != nil {
		return nil, err
	}
	exitChurn, err := beaconchainScalarString(exitQueue["churn"], "data.exit_queue.churn")
	if err != nil {
		return nil, err
	}
	exitCount, err := beaconchainInteger(exitQueue["count"], "data.exit_queue.count")
	if err != nil {
		return nil, err
	}
	exitBalance, err := beaconchainScalarString(exitQueue["balance"], "data.exit_queue.balance")
	if err != nil {
		return nil, err
	}
	exitProcessed, err := beaconchainInteger(exitQueue["estimated_processed_at"], "data.exit_queue.estimated_processed_at")
	if err != nil {
		return nil, err
	}
	lastSwept, err := beaconchainInteger(withdrawalSweep["last_swept_validator_index"], "data.withdrawal_sweep.last_swept_validator_index")
	if err != nil {
		return nil, err
	}
	sweepDelay, err := beaconchainInteger(withdrawalSweep["estimated_sweep_delay"], "data.withdrawal_sweep.estimated_sweep_delay")
	if err != nil {
		return nil, err
	}

	return map[string]any{"queues": map[string]any{
		"finality": finality,
		"depositQueue": map[string]any{
			"churnWei":             depositChurn,
			"depositCount":         depositCount,
			"balanceWei":           depositBalance,
			"estimatedProcessedAt": depositProcessed,
		},
		"exitQueue": map[string]any{
			"churnWei":             exitChurn,
			"count":                exitCount,
			"balanceWei":           exitBalance,
			"estimatedProcessedAt": exitProcessed,
		},
		"withdrawalSweep": map[string]any{
			"lastSweptValidatorIndex": lastSwept,
			"estimatedSweepDelay":     sweepDelay,
		},
	}}, nil
}

func (e *beaconchainExecutor) getNetworkPerformance(ctx context.Context, auth providers.APIKeyAuth, secret, chain, window string) (any, error) {
	payload, err := e.request(ctx, auth, secret, "/api/v2/ethereum/performance-aggregate", map[string]any{
		"chain": chain,
		"range": map[string]any{"evaluation_window": window},
	})
	if err != nil {
		return nil, err
	}
	data, err := beaconchainObject(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	beaconScore, err := beaconchainObject(data["beaconscore"], "data.beaconscore")
	if err != nil {
		return nil, err
	}
	duties, err := beaconchainObject(data["duties"], "data.duties")
	if err != nil {
		return nil, err
	}
	attestation, err := beaconchainObject(duties["attestation"], "data.duties.attestation")
	if err != nil {
		return nil, err
	}
	syncCommittee, err := beaconchainObject(duties["sync_committee"], "data.duties.sync_committee")
	if err != nil {
		return nil, err
	}
	proposal, err := beaconchainObject(duties["proposal"], "data.duties.proposal")
	if err != nil {
		return nil, err
	}

	finality, err := beaconchainString(data["finality"], "data.finality")
	if err != nil {
		return nil, err
	}
	score, err := beaconchainScoreFields(beaconScore)
	if err != nil {
		return nil, err
	}
	attestationFields, err := beaconchainAttestationDuties(attestation)
	if err != nil {
		return nil, err
	}
	syncFields, err := beaconchainSyncDuties(syncCommittee)
	if err != nil {
		return nil, err
	}
	proposalFields, err := beaconchainProposalDuties(proposal)
	if err != nil {
		return nil, err
	}
	normalizedRange, err := beaconchainRange(payload["range"])
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"performance": map[string]any{
			"finality":    finality,
			"beaconScore": score,
			"duties": map[string]any{
				"attestation":   attestationFields,
				"syncCommittee": syncFields,
				"proposal":      proposalFields,
			},
		},
		"range": normalizedRange,
	}, nil
}

func (e *beaconchainExecutor) getValidator(ctx context.Context, auth providers.APIKeyAuth, secret, chain string, identifier any) (any, error) {
	payload, err := e.request(ctx, auth, secret, "/api/v2/ethereum/validators", beaconchainValidatorsBody(chain, []any{identifier}, "", false, 0))
	if err != nil {
		return nil, err
	}
	items, err := beaconchainArray(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	validators, err := beaconchainValidators(items)
	if err != nil {
		return nil, err
	}
	if len(validators) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "beaconchain returned no validators")
	}
	normalizedRange, err := beaconchainRange(payload["range"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"validator": validators[0], "range": normalizedRange}, nil
}

func (e *beaconchainExecutor) listValidators(ctx context.Context, auth providers.APIKeyAuth, secret, chain string, identifiers []any, cursor string, pageSize int) (any, error) {
	payload, err := e.request(ctx, auth, secret, "/api/v2/ethereum/validators", beaconchainValidatorsBody(chain, identifiers, cursor, true, pageSize))
	if err != nil {
		return nil, err
	}
	items, err := beaconchainArray(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	validators, err := beaconchainValidators(items)
	if err != nil {
		return nil, err
	}
	normalizedRange, err := beaconchainRange(payload["range"])
	if err != nil {
		return nil, err
	}
	paging, err := beaconchainPagingOutput(payload["paging"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"validators": validators, "range": normalizedRange, "paging": paging}, nil
}

func (e *beaconchainExecutor) getValidatorConsensusRewards(ctx context.Context, auth providers.APIKeyAuth, secret, chain string, identifiers []any, cursor string, pageSize, epoch int, hasEpoch bool) (any, error) {
	body := map[string]any{
		"validator": map[string]any{"validator_identifiers": identifiers},
		"chain":     chain,
	}
	if hasEpoch {
		body["epoch"] = epoch
	}
	if cursor != "" {
		body["cursor"] = cursor
	}
	if pageSize > 0 {
		body["page_size"] = pageSize
	}

	payload, err := e.request(ctx, auth, secret, "/api/v2/ethereum/validators/rewards-list", body)
	if err != nil {
		return nil, err
	}
	items, err := beaconchainArray(payload["data"], "data")
	if err != nil {
		return nil, err
	}
	rewards, err := beaconchainRewards(items)
	if err != nil {
		return nil, err
	}
	normalizedRange, err := beaconchainRange(payload["range"])
	if err != nil {
		return nil, err
	}
	paging, err := beaconchainPagingOutput(payload["paging"])
	if err != nil {
		return nil, err
	}

	return map[string]any{"rewards": rewards, "range": normalizedRange, "paging": paging}, nil
}

func (e *beaconchainExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path string, body map[string]any) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	text := strings.TrimSpace(string(raw))
	var payload any
	if text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = text
		}
	}

	if status < 200 || status >= 300 {
		message := beaconchainErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Beaconcha.in request failed with %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if text == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in returned an empty response")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in returned invalid JSON")
	}

	return record, nil
}

func beaconchainChain(input map[string]any) (string, error) {
	value := providers.ProviderOptionalString(input, "chain")
	switch value {
	case "", "mainnet":
		return "mainnet", nil
	case "hoodi":
		return "hoodi", nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "chain must be either mainnet or hoodi")
	}
}

func beaconchainIdentifier(value any, field string) (any, error) {
	switch typed := value.(type) {
	case string:
		if trimmed := strings.TrimSpace(typed); trimmed != "" {
			return trimmed, nil
		}
	case int:
		if typed >= 0 {
			return typed, nil
		}
	case float64:
		if typed >= 0 && typed == math.Trunc(typed) {
			return int(typed), nil
		}
	}

	return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a validator identifier", field)
}

func beaconchainIdentifiers(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "validatorIdentifiers must be a non-empty array")
	}
	identifiers := make([]any, 0, len(items))
	for index, item := range items {
		identifier, err := beaconchainIdentifier(item, fmt.Sprintf("validatorIdentifiers[%d]", index))
		if err != nil {
			return nil, err
		}
		identifiers = append(identifiers, identifier)
	}

	return identifiers, nil
}

func beaconchainPaging(input map[string]any) (string, int, error) {
	cursor := providers.ProviderOptionalString(input, "cursor")
	pageSize, hasPageSize, err := providers.ProviderOptionalInt(input, "pageSize")
	if err != nil {
		return "", 0, err
	}
	if hasPageSize && (pageSize < 1 || pageSize > 10) {
		return "", 0, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 10")
	}

	return cursor, pageSize, nil
}

func beaconchainValidatorsBody(chain string, identifiers []any, cursor string, includePaging bool, pageSize int) map[string]any {
	body := map[string]any{
		"validator": map[string]any{"validator_identifiers": identifiers},
		"chain":     chain,
	}
	if includePaging && cursor != "" {
		body["cursor"] = cursor
	}
	if includePaging && pageSize > 0 {
		body["page_size"] = pageSize
	}

	return body
}

func beaconchainValidators(items []any) ([]any, error) {
	validators := make([]any, 0, len(items))
	for index, item := range items {
		record, err := beaconchainObject(item, fmt.Sprintf("data[%d]", index))
		if err != nil {
			return nil, err
		}
		validator, err := beaconchainValidator(record)
		if err != nil {
			return nil, err
		}
		validators = append(validators, validator)
	}

	return validators, nil
}

func beaconchainValidator(value map[string]any) (map[string]any, error) {
	validator, err := beaconchainObject(value["validator"], "validator")
	if err != nil {
		return nil, err
	}
	withdrawalCredentials, err := beaconchainObject(value["withdrawal_credentials"], "withdrawal_credentials")
	if err != nil {
		return nil, err
	}
	lifeCycle, err := beaconchainObject(value["life_cycle_epochs"], "life_cycle_epochs")
	if err != nil {
		return nil, err
	}
	balances, err := beaconchainObject(value["balances"], "balances")
	if err != nil {
		return nil, err
	}

	index, err := beaconchainInteger(validator["index"], "validator.index")
	if err != nil {
		return nil, err
	}
	publicKey, err := beaconchainString(validator["public_key"], "validator.public_key")
	if err != nil {
		return nil, err
	}
	slashed, err := beaconchainBoolean(value["slashed"], "slashed")
	if err != nil {
		return nil, err
	}
	status, err := beaconchainString(value["status"], "status")
	if err != nil {
		return nil, err
	}
	online, err := beaconchainBoolean(value["online"], "online")
	if err != nil {
		return nil, err
	}
	finality, err := beaconchainString(value["finality"], "finality")
	if err != nil {
		return nil, err
	}
	current, err := beaconchainScalarString(balances["current"], "balances.current")
	if err != nil {
		return nil, err
	}
	effective, err := beaconchainScalarString(balances["effective"], "balances.effective")
	if err != nil {
		return nil, err
	}
	credentialType, err := beaconchainString(withdrawalCredentials["type"], "withdrawal_credentials.type")
	if err != nil {
		return nil, err
	}
	prefix, err := beaconchainString(withdrawalCredentials["prefix"], "withdrawal_credentials.prefix")
	if err != nil {
		return nil, err
	}
	credential, err := beaconchainString(withdrawalCredentials["credential"], "withdrawal_credentials.credential")
	if err != nil {
		return nil, err
	}
	address := beaconchainNullableString(withdrawalCredentials["address"])
	activationEligibility, err := beaconchainInteger(lifeCycle["activation_eligibility"], "life_cycle_epochs.activation_eligibility")
	if err != nil {
		return nil, err
	}
	activation, err := beaconchainInteger(lifeCycle["activation"], "life_cycle_epochs.activation")
	if err != nil {
		return nil, err
	}
	exit, err := beaconchainInteger(lifeCycle["exit"], "life_cycle_epochs.exit")
	if err != nil {
		return nil, err
	}
	withdrawable, err := beaconchainInteger(lifeCycle["withdrawable"], "life_cycle_epochs.withdrawable")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"validatorIndex": index,
		"publicKey":      publicKey,
		"slashed":        slashed,
		"status":         status,
		"online":         online,
		"finality":       finality,
		"balances": map[string]any{
			"currentGwei":   current,
			"effectiveGwei": effective,
		},
		"withdrawalCredentials": map[string]any{
			"type":       credentialType,
			"prefix":     prefix,
			"credential": credential,
			"address":    address,
		},
		"lifeCycleEpochs": map[string]any{
			"activationEligibility": activationEligibility,
			"activation":            activation,
			"exit":                  exit,
			"withdrawable":          withdrawable,
		},
	}, nil
}

func beaconchainRewards(items []any) ([]any, error) {
	rewards := make([]any, 0, len(items))
	for index, item := range items {
		reward, err := beaconchainObject(item, fmt.Sprintf("data[%d]", index))
		if err != nil {
			return nil, err
		}
		validator, err := beaconchainObject(reward["validator"], fmt.Sprintf("data[%d].validator", index))
		if err != nil {
			return nil, err
		}
		validatorIndex, err := beaconchainInteger(validator["index"], fmt.Sprintf("data[%d].validator.index", index))
		if err != nil {
			return nil, err
		}
		publicKey, err := beaconchainString(validator["public_key"], fmt.Sprintf("data[%d].validator.public_key", index))
		if err != nil {
			return nil, err
		}
		total, err := beaconchainScalarString(reward["total"], fmt.Sprintf("data[%d].total", index))
		if err != nil {
			return nil, err
		}
		totalReward, err := beaconchainScalarString(reward["total_reward"], fmt.Sprintf("data[%d].total_reward", index))
		if err != nil {
			return nil, err
		}
		totalPenalty, err := beaconchainScalarString(reward["total_penalty"], fmt.Sprintf("data[%d].total_penalty", index))
		if err != nil {
			return nil, err
		}

		rewards = append(rewards, map[string]any{
			"validatorIndex":   validatorIndex,
			"publicKey":        publicKey,
			"totalGwei":        total,
			"totalRewardGwei":  totalReward,
			"totalPenaltyGwei": totalPenalty,
		})
	}

	return rewards, nil
}

func beaconchainScoreFields(record map[string]any) (map[string]any, error) {
	total, err := beaconchainNumber(record["total"], "data.beaconscore.total")
	if err != nil {
		return nil, err
	}
	attestation, err := beaconchainNumber(record["attestation"], "data.beaconscore.attestation")
	if err != nil {
		return nil, err
	}
	proposal, err := beaconchainNumber(record["proposal"], "data.beaconscore.proposal")
	if err != nil {
		return nil, err
	}
	syncCommittee, err := beaconchainNumber(record["sync_committee"], "data.beaconscore.sync_committee")
	if err != nil {
		return nil, err
	}

	return map[string]any{"total": total, "attestation": attestation, "proposal": proposal, "syncCommittee": syncCommittee}, nil
}

func beaconchainAttestationDuties(record map[string]any) (map[string]any, error) {
	fields := map[string]string{
		"included": "included", "assigned": "assigned", "correctHead": "correct_head",
		"correctSource": "correct_source", "correctTarget": "correct_target",
		"valuableCorrectHead": "valuable_correct_head", "valuableCorrectSource": "valuable_correct_source",
		"valuableCorrectTarget": "valuable_correct_target", "missed": "missed",
	}
	output := map[string]any{}
	for name, key := range fields {
		value, err := beaconchainInteger(record[key], "data.duties.attestation."+key)
		if err != nil {
			return nil, err
		}
		output[name] = value
	}
	for name, key := range map[string]string{
		"avgInclusionDelay":                     "avg_inclusion_delay",
		"avgInclusionDelayExcludingMissedSlots": "avg_inclusion_delay_excluding_missed_slots",
	} {
		value, err := beaconchainNumber(record[key], "data.duties.attestation."+key)
		if err != nil {
			return nil, err
		}
		output[name] = value
	}

	return output, nil
}

func beaconchainSyncDuties(record map[string]any) (map[string]any, error) {
	output := map[string]any{}
	for name, key := range map[string]string{"successful": "successful", "assigned": "assigned", "missed": "missed", "scheduled": "scheduled"} {
		value, err := beaconchainInteger(record[key], "data.duties.sync_committee."+key)
		if err != nil {
			return nil, err
		}
		output[name] = value
	}

	return output, nil
}

func beaconchainProposalDuties(record map[string]any) (map[string]any, error) {
	output := map[string]any{}
	for name, key := range map[string]string{"successful": "successful", "assigned": "assigned", "missed": "missed", "includedSlashings": "included_slashings"} {
		value, err := beaconchainInteger(record[key], "data.duties.proposal."+key)
		if err != nil {
			return nil, err
		}
		output[name] = value
	}

	return output, nil
}

func beaconchainRange(value any) (map[string]any, error) {
	record, err := beaconchainObject(value, "range")
	if err != nil {
		return nil, err
	}
	output := map[string]any{}
	for _, key := range []string{"slot", "epoch", "timestamp"} {
		bounds, err := beaconchainObject(record[key], "range."+key)
		if err != nil {
			return nil, err
		}
		start, err := beaconchainInteger(bounds["start"], "range."+key+".start")
		if err != nil {
			return nil, err
		}
		end, err := beaconchainInteger(bounds["end"], "range."+key+".end")
		if err != nil {
			return nil, err
		}
		output[key] = map[string]any{"start": start, "end": end}
	}

	return output, nil
}

func beaconchainPagingOutput(value any) (map[string]any, error) {
	record, err := beaconchainObject(value, "paging")
	if err != nil {
		return nil, err
	}
	pageSize, err := beaconchainInteger(record["page_size"], "paging.page_size")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"nextCursor":     beaconchainNullableString(record["next_cursor"]),
		"previousCursor": beaconchainNullableString(record["prev_cursor"]),
		"pageSize":       pageSize,
	}, nil
}

func beaconchainObject(value any, field string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
	}

	return record, nil
}

func beaconchainArray(value any, field string) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
	}

	return items, nil
}

func beaconchainString(value any, field string) (string, error) {
	text, ok := value.(string)
	if !ok || text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
	}

	return text, nil
}

func beaconchainScalarString(value any, field string) (string, error) {
	switch typed := value.(type) {
	case string:
		if typed != "" {
			return typed, nil
		}
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return fmt.Sprintf("%v", typed), nil
		}
	case int:
		return fmt.Sprintf("%d", typed), nil
	}

	return "", contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
}

func beaconchainInteger(value any, field string) (int, error) {
	switch typed := value.(type) {
	case int:
		return typed, nil
	case float64:
		if typed == math.Trunc(typed) && !math.IsInf(typed, 0) {
			return int(typed), nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
}

func beaconchainNumber(value any, field string) (float64, error) {
	switch typed := value.(type) {
	case int:
		return float64(typed), nil
	case float64:
		if !math.IsNaN(typed) && !math.IsInf(typed, 0) {
			return typed, nil
		}
	}

	return 0, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
}

func beaconchainBoolean(value any, field string) (bool, error) {
	parsed, ok := value.(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "Beaconcha.in response is missing %s", field)
	}

	return parsed, nil
}

func beaconchainNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok {
		return text
	}

	return nil
}

func beaconchainErrorMessage(payload any) string {
	if message, ok := payload.(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	record, _ := payload.(map[string]any)
	for _, key := range []string{"error", "message"} {
		if message, ok := record[key].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}

	return ""
}
