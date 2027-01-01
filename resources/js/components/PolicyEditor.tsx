import { useEffect, useId, useMemo, useState } from 'react';
import type { ReactNode } from 'react';

import PolicySuggestionInput from '@/components/PolicySuggestionInput';
import {
    connectionGrantIssue,
    connectionOptions,
    filterPolicyRuleCandidates,
    isKnownPolicyRule,
    maxPolicyRules,
    parsePolicyLines,
    policyRuleCandidates,
    policyRuleIssue,
    validatePolicyEditorDraft,
} from '@/lib/policy';
import type {
    AllowMode,
    ConnectionGrantDraft,
    ConnectionOption,
    PolicyDraftIssue,
    PolicyEditorDraft,
    PolicyProvider,
    PolicyResource,
    PolicyRules,
} from '@/types/policy';

type PolicyEditorProps = {
    draft: PolicyEditorDraft;
    providers: PolicyProvider[];
    includeProxies: boolean;
    includeConnections?: boolean;
    proxyAccess?: 'constraint' | 'grant';
    connections?: ConnectionOption[];
    connectionEditor?: ReactNode;
    connectionInvalid?: boolean;
    onChange: (draft: PolicyEditorDraft) => void;
};

const buttonClass = 'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50';
const badgeClass = 'rounded border border-black/10 px-1.5 py-0.5 text-xs';

export default function PolicyEditor({
    draft,
    providers,
    includeProxies,
    includeConnections = false,
    proxyAccess = 'constraint',
    connections = [],
    connectionEditor,
    connectionInvalid = false,
    onChange,
}: PolicyEditorProps) {
    const issues = validatePolicyEditorDraft(draft, includeProxies, includeConnections);
    const actionIssue = issues.find((issue) => issue.field === 'allowedActions' || issue.field === 'blockedActions');
    const proxyIssue = issues.find((issue) => issue.field === 'allowedProxies' || issue.field === 'blockedProxies');
    const connectionIssue = issues.find(
        (issue) => issue.field === 'allowedConnections' || issue.field === 'blockedConnections',
    );
    const [activeTab, setActiveTab] = useState<'action' | 'proxy' | 'connections' | 'connection'>('action');
    const tabs: { key: 'action' | 'proxy' | 'connections' | 'connection'; label: string; issue?: boolean }[] = [
        { key: 'action', label: 'Action permissions', issue: Boolean(actionIssue) },
    ];
    if (includeProxies) {
        tabs.push({ key: 'proxy', label: 'Provider proxy', issue: Boolean(proxyIssue) });
    }
    if (includeConnections) {
        tabs.push({ key: 'connections', label: 'Connection permissions', issue: Boolean(connectionIssue) });
    }
    if (connectionEditor) {
        tabs.push({ key: 'connection', label: 'Connection access', issue: connectionInvalid });
    }

    return (
        <div className="space-y-3">
            <div
                role="tablist"
                aria-label="Policy resource"
                className="flex flex-wrap gap-2 border-b border-black/10 pb-2"
            >
                {tabs.map((tab) => (
                    <button
                        key={tab.key}
                        type="button"
                        role="tab"
                        aria-selected={activeTab === tab.key}
                        className={
                            activeTab === tab.key
                                ? 'rounded-md border border-black/20 px-3 py-1 text-sm font-medium'
                                : 'rounded-md border border-transparent px-3 py-1 text-sm text-[#706f6c]'
                        }
                        onClick={() => setActiveTab(tab.key)}
                    >
                        {tab.label}
                        {tab.issue ? <span aria-label="has validation issues"> ⚠</span> : null}
                    </button>
                ))}
            </div>

            {activeTab === 'action' ? (
                <div role="tabpanel" className="space-y-3">
                    <PolicyResourceEditor
                        resource="action"
                        draft={draft}
                        providers={providers}
                        connections={connections}
                        onChange={onChange}
                    />
                    {actionIssue ? <PolicyEditorError issue={actionIssue} /> : null}
                </div>
            ) : null}

            {activeTab === 'proxy' && includeProxies ? (
                <div role="tabpanel" className="space-y-3">
                    <PolicyResourceEditor
                        resource="proxy"
                        draft={draft}
                        providers={providers}
                        connections={connections}
                        proxyAccess={proxyAccess}
                        onChange={onChange}
                    />
                    {proxyIssue ? <PolicyEditorError issue={proxyIssue} /> : null}
                </div>
            ) : null}

            {activeTab === 'connections' && includeConnections ? (
                <div role="tabpanel" className="space-y-3">
                    <PolicyResourceEditor
                        resource="connection"
                        draft={draft}
                        providers={providers}
                        connections={connections}
                        onChange={onChange}
                    />
                    {connectionIssue ? <PolicyEditorError issue={connectionIssue} /> : null}
                </div>
            ) : null}

            {activeTab === 'connection' && connectionEditor ? <div role="tabpanel">{connectionEditor}</div> : null}
        </div>
    );
}

function PolicyEditorError({ issue }: { issue: PolicyDraftIssue }) {
    let message = 'Use *, provider.*, an exact provider.action id, or an exact provider id for proxy rules.';
    if (issue.code === 'required') {
        if (issue.field === 'allowedActions') {
            message = 'Add at least one action allow rule, or choose no additional restriction.';
        } else if (issue.field === 'allowedConnections') {
            message = 'Add at least one connection allow rule, or choose no additional restriction.';
        } else {
            message = 'Add at least one provider allow rule, or choose no additional restriction.';
        }
    } else if (issue.code === 'too_long') {
        message = 'Rules must not exceed 256 UTF-8 bytes.';
    } else if (issue.code === 'too_many') {
        message = 'A rule list cannot contain more than 128 rules.';
    } else if (issue.field === 'allowedConnections' || issue.field === 'blockedConnections') {
        message = 'Use * or a valid connection name (letters, digits, underscores, or hyphens).';
    }
    return (
        <p role="alert" className="text-sm text-red-700">
            {message}
            {issue.rule ? <code className="ml-1">{issue.rule}</code> : null}
        </p>
    );
}

type PolicyResourceEditorProps = {
    resource: PolicyResource;
    draft: PolicyEditorDraft;
    providers: PolicyProvider[];
    connections: ConnectionOption[];
    proxyAccess?: 'constraint' | 'grant';
    onChange: (draft: PolicyEditorDraft) => void;
};

function PolicyResourceEditor({
    resource,
    draft,
    providers,
    connections,
    proxyAccess = 'constraint',
    onChange,
}: PolicyResourceEditorProps) {
    const fields = resourceFields(resource);
    const allowMode = draft[fields.allowMode];
    const grantsProxy = resource === 'proxy' && proxyAccess === 'grant';
    const allowVisible = grantsProxy || allowMode === 'restricted';
    const blockVisible = !grantsProxy;

    function setAllowMode(mode: AllowMode) {
        onChange({
            ...draft,
            [fields.allowMode]: mode,
            rules: mode === 'unrestricted' ? { ...draft.rules, [fields.allowed]: [] } : draft.rules,
        });
    }

    function setRules(field: keyof PolicyRules, values: string[]) {
        onChange({
            ...draft,
            ...(grantsProxy && field === fields.allowed
                ? { [fields.allowMode]: values.length > 0 ? 'restricted' : 'unrestricted' }
                : {}),
            rules: { ...draft.rules, [field]: values },
        });
    }

    return (
        <div className="space-y-4 rounded-md border border-black/10 p-3">
            {!grantsProxy ? (
                <fieldset className="space-y-2">
                    <legend className="text-sm font-medium">Allow scope</legend>
                    <label className="flex items-start gap-2 text-sm">
                        <input
                            type="radio"
                            name={`${resource}-allow-mode`}
                            value="unrestricted"
                            checked={allowMode === 'unrestricted'}
                            onChange={() => setAllowMode('unrestricted')}
                        />
                        <span>
                            <strong className="block">No additional restriction</strong>
                            <small className="text-[#706f6c]">
                                {resource === 'action'
                                    ? 'Keep the action scope inherited from deployment constraints.'
                                    : resource === 'connection'
                                      ? 'Keep the connection scope inherited from workspace policy defaults.'
                                      : 'Keep the provider scope inherited from deployment constraints.'}
                            </small>
                        </span>
                    </label>
                    <label className="flex items-start gap-2 text-sm">
                        <input
                            type="radio"
                            name={`${resource}-allow-mode`}
                            value="restricted"
                            checked={allowMode === 'restricted'}
                            onChange={() => setAllowMode('restricted')}
                        />
                        <span>
                            <strong className="block">Only allow the rules below</strong>
                            <small className="text-[#706f6c]">
                                {resource === 'action'
                                    ? 'Require every action to match at least one runtime allow rule.'
                                    : resource === 'connection'
                                      ? 'Require every connection to match at least one allow rule.'
                                      : 'Require every provider proxy to match at least one runtime allow rule.'}
                            </small>
                        </span>
                    </label>
                </fieldset>
            ) : null}

            {grantsProxy ? (
                <p className="text-xs text-[#706f6c]">
                    An empty list denies all provider proxy requests for this token.
                </p>
            ) : null}
            {allowVisible ? (
                <RuleListEditor
                    resource={resource}
                    effect="allow"
                    values={draft.rules[fields.allowed]}
                    providers={providers}
                    connections={connections}
                    onChange={(values) => setRules(fields.allowed, values)}
                />
            ) : null}
            {blockVisible ? (
                <RuleListEditor
                    resource={resource}
                    effect="block"
                    values={draft.rules[fields.blocked]}
                    providers={providers}
                    connections={connections}
                    onChange={(values) => setRules(fields.blocked, values)}
                />
            ) : null}

            <details className="rounded-md border border-black/10 p-3">
                <summary className="cursor-pointer text-sm font-medium">Advanced text editing</summary>
                <p className="mt-1 text-xs text-[#706f6c]">
                    {grantsProxy
                        ? 'Enter one raw rule per line. An empty proxy grant denies all proxy requests for this token.'
                        : 'Enter one raw rule per line. Empty allow rules mean this layer adds no restriction.'}
                </p>
                <div className="mt-2 grid gap-3 sm:grid-cols-2">
                    <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                        Raw allow rules
                        <AdvancedRuleTextarea
                            value={allowVisible ? draft.rules[fields.allowed] : []}
                            placeholder={
                                resource === 'action' ? 'github.*' : resource === 'connection' ? 'default' : 'github'
                            }
                            onChange={(values) => {
                                onChange({
                                    ...draft,
                                    [fields.allowMode]: values.length > 0 ? 'restricted' : 'unrestricted',
                                    rules: { ...draft.rules, [fields.allowed]: values },
                                });
                            }}
                        />
                    </label>
                    {blockVisible ? (
                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                            Raw block rules
                            <AdvancedRuleTextarea
                                value={draft.rules[fields.blocked]}
                                placeholder={resource === 'action' ? 'github.delete_repository' : '*'}
                                onChange={(values) => setRules(fields.blocked, values)}
                            />
                        </label>
                    ) : null}
                </div>
            </details>
        </div>
    );
}

function AdvancedRuleTextarea({
    value,
    placeholder,
    onChange,
}: {
    value: string[];
    placeholder: string;
    onChange: (values: string[]) => void;
}) {
    const [text, setText] = useState(value.join('\n'));
    useEffect(() => {
        if (parsePolicyLines(text).join('\n') !== value.join('\n')) {
            setText(value.join('\n'));
        }
    }, [text, value]);
    return (
        <textarea
            value={text}
            placeholder={placeholder}
            rows={4}
            className="w-full rounded-md border border-[#1b1b18]/15 px-2 py-1.5 font-mono text-sm"
            onChange={(event) => {
                setText(event.target.value);
                onChange(parsePolicyLines(event.target.value));
            }}
        />
    );
}

type RuleListEditorProps = {
    resource: PolicyResource;
    effect: 'allow' | 'block';
    values: string[];
    providers: PolicyProvider[];
    connections: ConnectionOption[];
    onChange: (values: string[]) => void;
};

function RuleListEditor({ resource, effect, values, providers, connections, onChange }: RuleListEditorProps) {
    const listId = useId();
    const [input, setInput] = useState('');
    const [error, setError] = useState<string | null>(null);
    const candidates = useMemo(
        () => policyRuleCandidates(providers, resource, connections),
        [providers, resource, connections],
    );
    const suggestions = useMemo(
        () => (input.trim() ? filterPolicyRuleCandidates(candidates, input, 6) : []),
        [candidates, input],
    );
    const resourceLabel = resource === 'action' ? 'action' : resource === 'proxy' ? 'provider' : 'connection';
    const inputLabel = `Search or enter ${effect === 'allow' ? 'an allowed' : 'a blocked'} ${resourceLabel}${resource === 'action' ? ' rule' : ''}`;
    const hint =
        resource === 'action'
            ? effect === 'allow'
                ? 'Use an exact action id, provider.*, or *.'
                : 'Block wins even when the same action is allowed elsewhere.'
            : resource === 'proxy'
              ? effect === 'allow'
                  ? 'Use a provider id, provider.*, or *.'
                  : 'Blocked providers cannot receive proxy requests.'
              : 'Use a connection name or *.';

    function addRule(): boolean {
        const rule = input.trim();
        if (!rule) {
            setError('Enter a rule before adding it.');
            return false;
        }
        const issue = policyRuleIssue(rule, resource);
        if (issue) {
            setError(issue === 'too_long' ? 'Rules must not exceed 256 UTF-8 bytes.' : 'Invalid rule format.');
            return false;
        }
        if (values.includes(rule)) {
            setError('This rule is already in the list.');
            return false;
        }
        if (values.length >= maxPolicyRules) {
            setError('A rule list cannot contain more than 128 rules.');
            return false;
        }
        onChange([...values, rule]);
        setInput('');
        setError(null);
        return true;
    }

    return (
        <section className="space-y-2">
            <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                    <h4 className="text-sm font-medium">{effect === 'allow' ? 'Allow rules' : 'Always block'}</h4>
                    <p className="text-xs text-[#706f6c]">{hint}</p>
                </div>
                <span className="text-xs text-[#706f6c]">{values.length} rules</span>
            </div>
            <div className="flex items-start gap-2">
                <div className="flex-1">
                    <label className="sr-only" htmlFor={`${listId}-input`}>
                        {inputLabel}
                    </label>
                    <PolicySuggestionInput
                        id={`${listId}-input`}
                        value={input}
                        suggestions={suggestions}
                        invalid={Boolean(error)}
                        placeholder={inputLabel}
                        onChange={(value) => {
                            setInput(value);
                            setError(null);
                        }}
                        onSubmit={addRule}
                    />
                </div>
                <button type="button" className={buttonClass} aria-label="Add rule" onClick={addRule}>
                    Add
                </button>
            </div>
            {error ? (
                <p role="alert" className="text-sm text-red-700">
                    {error}
                </p>
            ) : null}
            {values.length > 0 ? (
                <ul className="divide-y divide-black/5 rounded-md border border-black/10">
                    {values.map((rule) => {
                        const known = isKnownPolicyRule(rule, resource, providers, connections);
                        return (
                            <li key={rule} className="flex flex-wrap items-center gap-2 px-2 py-1.5 text-sm">
                                <code>{rule}</code>
                                {!known ? (
                                    <span className="text-xs text-amber-700">Not found in the current catalog</span>
                                ) : null}
                                <span className={badgeClass}>{effect === 'allow' ? 'Allow' : 'Block'}</span>
                                <button
                                    type="button"
                                    className="ml-auto text-xs text-red-700 underline"
                                    aria-label={`Remove ${rule}`}
                                    onClick={() => onChange(values.filter((value) => value !== rule))}
                                >
                                    Remove
                                </button>
                            </li>
                        );
                    })}
                </ul>
            ) : (
                <p className="text-xs text-[#706f6c]">No rules in this list.</p>
            )}
        </section>
    );
}

function resourceFields(resource: PolicyResource): {
    allowed: 'allowedActions' | 'allowedProxies' | 'allowedConnections';
    blocked: 'blockedActions' | 'blockedProxies' | 'blockedConnections';
    allowMode: 'actionAllowMode' | 'proxyAllowMode' | 'connectionAllowMode';
} {
    if (resource === 'proxy') {
        return { allowed: 'allowedProxies', blocked: 'blockedProxies', allowMode: 'proxyAllowMode' };
    }
    if (resource === 'connection') {
        return {
            allowed: 'allowedConnections',
            blocked: 'blockedConnections',
            allowMode: 'connectionAllowMode',
        };
    }
    return { allowed: 'allowedActions', blocked: 'blockedActions', allowMode: 'actionAllowMode' };
}

type ConnectionGrantEditorProps = {
    draft: ConnectionGrantDraft;
    connections: ConnectionOption[];
    providers: PolicyProvider[];
    onChange: (draft: ConnectionGrantDraft) => void;
};

export function ConnectionGrantEditor({ draft, connections, providers, onChange }: ConnectionGrantEditorProps) {
    const listId = useId();
    const options = connectionOptions(connections, providers);
    const knownNames = new Set(options.map((option) => option.name));
    const unknownNames = draft.names.filter((name) => !knownNames.has(name));
    const allOptions = [
        ...options,
        ...unknownNames.map((name) => ({
            name,
            providers: ['Not found in the current connections'],
        })),
    ];
    const issue = connectionGrantIssue(draft);

    function setMode(mode: AllowMode) {
        onChange({ mode, names: mode === 'unrestricted' ? [] : draft.names });
    }

    return (
        <div className="space-y-4 rounded-md border border-black/10 p-3">
            <fieldset className="space-y-2">
                <legend className="text-sm font-medium">Connection access</legend>
                <label className="flex items-start gap-2 text-sm">
                    <input
                        type="radio"
                        name={`${listId}-connection-mode`}
                        value="unrestricted"
                        checked={draft.mode === 'unrestricted'}
                        onChange={() => setMode('unrestricted')}
                    />
                    <span>
                        <strong className="block">No additional restriction</strong>
                        <small className="text-[#706f6c]">
                            This token can use any stored connection, including default when the request omits a name.
                        </small>
                    </span>
                </label>
                <label className="flex items-start gap-2 text-sm">
                    <input
                        type="radio"
                        name={`${listId}-connection-mode`}
                        value="restricted"
                        checked={draft.mode === 'restricted'}
                        onChange={() => setMode('restricted')}
                    />
                    <span>
                        <strong className="block">Only allow the rules below</strong>
                        <small className="text-[#706f6c]">
                            This token can use only the selected provider connections.
                        </small>
                    </span>
                </label>
            </fieldset>
            {draft.mode === 'restricted' ? (
                <section className="space-y-2">
                    <div className="flex items-center justify-between">
                        <h4 className="text-sm font-medium">Allowed connections</h4>
                        <span className="text-xs text-[#706f6c]">{draft.names.length} connections</span>
                    </div>
                    <p className="text-xs text-[#706f6c]">
                        Select a provider&apos;s default connection to allow its unnamed HTTP, MCP, or proxy requests.
                    </p>
                    {allOptions.length > 0 ? (
                        <div className="grid gap-2 sm:grid-cols-2">
                            {allOptions.map((option, index) => {
                                const checked = draft.names.includes(option.name);
                                return (
                                    <label
                                        key={option.name}
                                        className="flex items-center gap-2 text-sm"
                                        htmlFor={`${listId}-${index}`}
                                    >
                                        <input
                                            id={`${listId}-${index}`}
                                            type="checkbox"
                                            value={option.name}
                                            checked={checked}
                                            disabled={!checked && draft.names.length >= maxPolicyRules}
                                            onChange={(event) =>
                                                onChange({
                                                    mode: 'restricted',
                                                    names: event.target.checked
                                                        ? [...draft.names, option.name]
                                                        : draft.names.filter((name) => name !== option.name),
                                                })
                                            }
                                        />
                                        <span>
                                            <code>{option.name}</code>
                                            <small className="ml-1 text-xs text-[#706f6c]">
                                                {option.providers.join(', ')}
                                            </small>
                                        </span>
                                    </label>
                                );
                            })}
                        </div>
                    ) : (
                        <p className="text-xs text-[#706f6c]">No connections in this list.</p>
                    )}
                    {issue ? (
                        <p role="alert" className="text-sm text-red-700">
                            {issue === 'required'
                                ? 'Select at least one connection, or choose no additional restriction.'
                                : issue === 'too_many'
                                  ? 'A connection list cannot contain more than 128 connections.'
                                  : 'Connection names must start with a letter or digit and contain only letters, digits, underscores, or hyphens.'}
                        </p>
                    ) : null}
                </section>
            ) : null}
        </div>
    );
}
