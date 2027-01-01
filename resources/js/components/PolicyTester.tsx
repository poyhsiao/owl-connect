import { useMemo, useState } from 'react';

import PolicySuggestionInput from '@/components/PolicySuggestionInput';
import { evaluatePolicy, filterPolicyRuleCandidates, policyLayers, policyRuleCandidates } from '@/lib/policy';
import type { PolicyEvaluation, PolicyProvider, PolicyRules, PolicyToken } from '@/lib/policy';

type PolicyTesterProps = {
    deployment: PolicyRules;
    runtime: PolicyRules;
    providers: PolicyProvider[];
    tokens: PolicyToken[];
    compact?: boolean;
};

const buttonClass = 'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50';
const selectClass = 'rounded-md border border-[#1b1b18]/15 px-2 py-1.5 text-sm';

export default function PolicyTester({ deployment, runtime, providers, tokens, compact = false }: PolicyTesterProps) {
    const [resource, setResource] = useState<'action' | 'proxy'>('action');
    const [tokenId, setTokenId] = useState('none');
    const [input, setInput] = useState('');
    const [testedValue, setTestedValue] = useState('');
    const candidates = useMemo(
        () =>
            policyRuleCandidates(providers, resource).filter(
                (candidate) => candidate !== '*' && !candidate.endsWith('.*'),
            ),
        [providers, resource],
    );
    const suggestions = useMemo(
        () => (input.trim() ? filterPolicyRuleCandidates(candidates, input, 6) : []),
        [candidates, input],
    );
    const token = tokens.find((item) => String(item.id) === tokenId);
    const layers = policyLayers({ deployment, runtime }, token);
    const result = testedValue ? evaluatePolicy(testedValue, resource, layers) : null;

    function changeResource(next: 'action' | 'proxy') {
        setResource(next);
        setInput('');
        setTestedValue('');
    }

    return (
        <section className="mt-4 space-y-3 rounded-md border border-black/10 p-3">
            <div>
                <h3 className="text-sm font-medium">Permission tester</h3>
                {!compact ? (
                    <p className="text-xs text-[#706f6c]">
                        Check an action or provider against the same layered policy used at execution time.
                    </p>
                ) : null}
            </div>
            <form
                className="flex flex-wrap items-start gap-2"
                onSubmit={(event) => {
                    event.preventDefault();
                    setTestedValue(input.trim());
                }}
            >
                <fieldset className="flex items-center gap-2 text-sm">
                    <legend className="sr-only">Permission type</legend>
                    <label className="flex items-center gap-1">
                        <input
                            type="radio"
                            name={`policy-tester-resource-${compact ? 'compact' : 'default'}`}
                            value="action"
                            checked={resource === 'action'}
                            onChange={() => changeResource('action')}
                        />
                        Action
                    </label>
                    <label className="flex items-center gap-1">
                        <input
                            type="radio"
                            name={`policy-tester-resource-${compact ? 'compact' : 'default'}`}
                            value="proxy"
                            checked={resource === 'proxy'}
                            onChange={() => changeResource('proxy')}
                        />
                        Provider proxy
                    </label>
                </fieldset>
                {tokens.length > 0 ? (
                    <select
                        aria-label="Runtime token"
                        className={selectClass}
                        value={tokenId}
                        onChange={(event) => setTokenId(event.target.value)}
                    >
                        <option value="none">No token layer</option>
                        {tokens.map((item) => (
                            <option key={item.id} value={String(item.id)}>
                                {item.name}
                                {item.revoked ? ' (revoked)' : ''}
                            </option>
                        ))}
                    </select>
                ) : null}
                <div className="min-w-48 flex-1">
                    <label className="sr-only" htmlFor={`policy-tester-${compact ? 'compact' : 'default'}-${resource}`}>
                        Action or provider id
                    </label>
                    <PolicySuggestionInput
                        id={`policy-tester-${compact ? 'compact' : 'default'}-${resource}`}
                        value={input}
                        suggestions={suggestions}
                        placeholder={resource === 'action' ? 'github.create_issue' : 'github'}
                        onChange={setInput}
                    />
                </div>
                <button type="submit" disabled={!input.trim()} className={buttonClass}>
                    Test
                </button>
            </form>
            {result ? <PolicyDecisionTrace value={testedValue} result={result} /> : null}
        </section>
    );
}

function PolicyDecisionTrace({ value, result }: { value: string; result: PolicyEvaluation }) {
    const sourceLabels = {
        deployment: 'Deployment constraint',
        runtime: 'Runtime policy',
        token: 'Token policy',
    };
    const outcomeLabels = {
        unrestricted: 'No additional restriction',
        allow_match: 'Matched allow rule',
        allow_miss: 'Not included in allow rules',
        block_match: 'Matched block rule',
    };
    return (
        <details className="rounded-md border border-black/10 p-3" open>
            <summary className="flex cursor-pointer flex-wrap items-center gap-2 text-sm">
                <span
                    className={
                        result.allowed
                            ? 'rounded border border-emerald-300 bg-emerald-50 px-1.5 py-0.5 text-xs text-emerald-800'
                            : 'rounded border border-red-300 bg-red-50 px-1.5 py-0.5 text-xs text-red-800'
                    }
                >
                    {result.allowed ? 'Allowed' : 'Blocked'}
                </span>
                <code>{value}</code>
                <span className="text-[#706f6c]">Decision trace</span>
            </summary>
            <ol className="mt-2 space-y-1 text-sm">
                {result.trace.map((check) => (
                    <li key={check.source} className="flex flex-wrap items-center gap-2">
                        <strong>{sourceLabels[check.source]}</strong>
                        <span className="text-[#706f6c]">{outcomeLabels[check.outcome]}</span>
                        {check.rule ? <code>{check.rule}</code> : null}
                    </li>
                ))}
            </ol>
            {result.code ? <p className="mt-1 text-xs text-[#706f6c]">Decision code: {result.code}</p> : null}
        </details>
    );
}
