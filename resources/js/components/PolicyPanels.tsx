import { Form } from '@inertiajs/react';
import { useEffect, useMemo, useState } from 'react';

import { ConnectionGrantEditor, default as PolicyEditor } from '@/components/PolicyEditor';
import PolicyTester from '@/components/PolicyTester';
import { postJson } from '@/lib/http';
import {
    connectionGrantIssue,
    createConnectionGrantDraft,
    createPolicyEditorDraft,
    normalizePolicyRules,
    policyEditorDraftEquals,
    policyRulesFromEditorDraft,
    tokenGrantPayload,
    validatePolicyEditorDraft,
} from '@/lib/policy';
import type {
    ConnectionGrantDraft,
    ConnectionOption,
    PolicyEditorDraft,
    PolicyProvider,
    PolicyRules,
    PolicyToken,
} from '@/lib/policy';

const buttonClass = 'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50';
const thClass = 'border-b border-black/10 px-2 py-2 text-left font-medium';
const tdClass = 'border-b border-black/5 px-2 py-2 align-top';

type AccessPolicyToolsProps = {
    workspaceId: number | null;
    runtimePolicy: Partial<PolicyRules> | undefined;
    deploymentPolicy: PolicyRules;
    providers: PolicyProvider[];
    connections: ConnectionOption[];
    tokens: PolicyToken[];
    canManage: boolean;
};

export function AccessPolicyTools({
    workspaceId,
    runtimePolicy,
    deploymentPolicy,
    providers,
    connections,
    tokens,
    canManage,
}: AccessPolicyToolsProps) {
    const [liveTokens, setLiveTokens] = useState<PolicyToken[]>(tokens);

    useEffect(() => {
        setLiveTokens(tokens);
    }, [tokens]);

    return (
        <>
            <div>
                <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Runtime policy</h3>
                {runtimePolicy ? (
                    <RuntimePolicyPanel
                        workspaceId={workspaceId}
                        runtimePolicy={runtimePolicy}
                        deploymentPolicy={deploymentPolicy}
                        providers={providers}
                        tokens={liveTokens}
                        canManage={canManage}
                    />
                ) : (
                    <p className="text-sm text-[#706f6c]">Nothing here yet.</p>
                )}
            </div>
            <div className="mt-6">
                <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Runtime token scopes</h3>
                {workspaceId ? (
                    <TokenGrantsPanel
                        workspaceId={workspaceId}
                        tokens={tokens}
                        providers={providers}
                        connections={connections}
                        canManage={canManage}
                        onTokensChange={setLiveTokens}
                    />
                ) : (
                    <p className="text-sm text-[#706f6c]">Nothing here yet.</p>
                )}
            </div>
        </>
    );
}

type RuntimePolicyPanelProps = {
    workspaceId: number | null;
    runtimePolicy: Partial<PolicyRules> | undefined;
    deploymentPolicy: PolicyRules;
    providers: PolicyProvider[];
    tokens: PolicyToken[];
    canManage: boolean;
};

export function RuntimePolicyPanel({
    workspaceId,
    runtimePolicy,
    deploymentPolicy,
    providers,
    tokens,
    canManage,
}: RuntimePolicyPanelProps) {
    const [saved, setSaved] = useState<PolicyRules>(() => normalizePolicyRules(runtimePolicy));
    const [editing, setEditing] = useState(false);
    const [draft, setDraft] = useState<PolicyEditorDraft>(() => createPolicyEditorDraft(runtimePolicy));
    const [saving, setSaving] = useState(false);
    const [status, setStatus] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        const normalized = normalizePolicyRules(runtimePolicy);
        setSaved(normalized);
        setDraft(createPolicyEditorDraft(normalized));
        setEditing(false);
    }, [runtimePolicy]);

    const savedDraft = useMemo(() => createPolicyEditorDraft(saved), [saved]);
    const dirty = !policyEditorDraftEquals(draft, savedDraft);
    const issues = validatePolicyEditorDraft(draft, true);
    const draftRules = useMemo(() => policyRulesFromEditorDraft(draft), [draft]);
    const previewRuntime = editing ? draftRules : saved;
    const readout: [string, string[]][] = [
        ['Allowed actions', previewRuntime.allowedActions],
        ['Blocked actions', previewRuntime.blockedActions],
        ['Allowed proxies', previewRuntime.allowedProxies],
        ['Blocked proxies', previewRuntime.blockedProxies],
        ['Allowed triggers', previewRuntime.allowedTriggers],
        ['Blocked triggers', previewRuntime.blockedTriggers],
        ['Allowed connections', previewRuntime.allowedConnections],
        ['Blocked connections', previewRuntime.blockedConnections],
    ];

    function startEditing() {
        setDraft(createPolicyEditorDraft(saved));
        setEditing(true);
        setStatus(null);
        setError(null);
    }

    function discard() {
        setEditing(false);
        setDraft(createPolicyEditorDraft(saved));
        setError(null);
        setStatus(null);
    }

    async function save() {
        if (!workspaceId || !canManage || issues.length > 0 || !dirty) {
            return;
        }
        setSaving(true);
        setError(null);
        setStatus(null);
        try {
            const updated = await postJson<Partial<PolicyRules>>(`/workspaces/${workspaceId}/policy`, draftRules);
            const normalized = normalizePolicyRules({ ...saved, ...updated });
            setSaved(normalized);
            setDraft(createPolicyEditorDraft(normalized));
            setEditing(false);
            setStatus('Policy saved.');
        } catch (caught) {
            setError(caught instanceof Error ? caught.message : 'Failed to save policy.');
        } finally {
            setSaving(false);
        }
    }

    return (
        <div>
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Runtime policy</h3>
                {!editing ? (
                    <button
                        type="button"
                        className={buttonClass}
                        disabled={!canManage || !workspaceId}
                        onClick={startEditing}
                    >
                        Edit policy
                    </button>
                ) : null}
            </div>
            {status ? (
                <p role="status" className="mb-2 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                    {status}
                </p>
            ) : null}
            {error ? (
                <p role="alert" className="mb-2 rounded-md bg-red-50 px-3 py-2 text-sm text-red-800">
                    {error}
                </p>
            ) : null}
            {!editing ? (
                <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm text-[#706f6c]">
                    {readout.map(([label, values]) => (
                        <div key={label} className="contents">
                            <dt className="font-medium text-[#1b1b18] dark:text-[#EDEDEC]">{label}</dt>
                            <dd>{values.join(', ') || '—'}</dd>
                        </div>
                    ))}
                </dl>
            ) : (
                <div className="space-y-3">
                    <PolicyEditor draft={draft} providers={providers} includeProxies onChange={setDraft} />
                    {issues.length > 0 ? (
                        <ul role="alert" className="text-sm text-red-700">
                            {issues.map((issue, index) => (
                                <li key={`${issue.field}-${issue.code}-${issue.rule ?? index}`}>
                                    {issue.field}: {issue.code}
                                    {issue.rule ? ` (${issue.rule})` : ''}
                                </li>
                            ))}
                        </ul>
                    ) : null}
                    <div className="flex flex-wrap items-center gap-2">
                        <button type="button" className={buttonClass} onClick={discard} disabled={saving}>
                            Discard changes
                        </button>
                        <button
                            type="button"
                            className={buttonClass}
                            onClick={() => void save()}
                            disabled={!dirty || issues.length > 0 || saving || !canManage}
                        >
                            {saving ? 'Saving policy…' : 'Save policy'}
                        </button>
                        <span className="text-xs text-[#706f6c]">
                            {dirty ? 'Unsaved changes' : 'No unsaved changes'}
                        </span>
                    </div>
                </div>
            )}
            {!canManage ? <p className="mt-1 text-xs text-[#706f6c]">Requires tokens.manage.</p> : null}
            <PolicyTester
                deployment={deploymentPolicy}
                runtime={previewRuntime}
                providers={providers}
                tokens={tokens}
            />
        </div>
    );
}

type TokenGrantsPanelProps = {
    workspaceId: number;
    tokens: PolicyToken[];
    providers: PolicyProvider[];
    connections: ConnectionOption[];
    canManage: boolean;
    onTokensChange?: (tokens: PolicyToken[]) => void;
};

type GrantResponse = {
    id?: number;
    name?: string;
    allowedActions?: string[];
    blockedActions?: string[];
    allowedProxies?: string[];
    allowedTriggers?: string[];
    allowedConnections?: string[];
};

export function TokenGrantsPanel({
    workspaceId,
    tokens,
    providers,
    connections,
    canManage,
    onTokensChange,
}: TokenGrantsPanelProps) {
    const [items, setItems] = useState<PolicyToken[]>(tokens);
    const [editingId, setEditingId] = useState<number | null>(null);
    const [draft, setDraft] = useState<PolicyEditorDraft>(() => createPolicyEditorDraft(null));
    const [connectionDraft, setConnectionDraft] = useState<ConnectionGrantDraft>(() => createConnectionGrantDraft());
    const [saving, setSaving] = useState(false);
    const [status, setStatus] = useState<string | null>(null);
    const [error, setError] = useState<string | null>(null);

    useEffect(() => {
        setItems(tokens);
    }, [tokens]);

    const editingToken = items.find((token) => token.id === editingId) ?? null;
    const issues = validatePolicyEditorDraft(draft, true);
    const connectionIssue = connectionGrantIssue(connectionDraft);

    function startEditing(token: PolicyToken) {
        setEditingId(token.id);
        setDraft(
            createPolicyEditorDraft({
                allowedActions: token.allowedActions,
                blockedActions: token.blockedActions,
                allowedProxies: token.allowedProxies,
                blockedProxies: [],
                allowedTriggers: token.allowedTriggers,
                blockedTriggers: [],
                allowedConnections: token.allowedConnections,
                blockedConnections: [],
            }),
        );
        setConnectionDraft(createConnectionGrantDraft(token.allowedConnections));
        setStatus(null);
        setError(null);
    }

    function closeEditor() {
        setEditingId(null);
        setError(null);
    }

    async function save() {
        if (!editingToken || !canManage || issues.length > 0 || connectionIssue) {
            return;
        }
        setSaving(true);
        setError(null);
        setStatus(null);
        const rules = policyRulesFromEditorDraft(draft);
        const payload = tokenGrantPayload(rules, connectionDraft);
        try {
            const response = await postJson<GrantResponse>(
                `/workspaces/${workspaceId}/tokens/${editingToken.id}/grants`,
                payload,
            );
            setItems((current) => {
                const next = current.map((token) =>
                    token.id === editingToken.id
                        ? {
                              ...token,
                              name: response.name ?? token.name,
                              allowedActions: response.allowedActions ?? payload.allowedActions,
                              blockedActions: response.blockedActions ?? payload.blockedActions,
                              allowedProxies: response.allowedProxies ?? payload.allowedProxies,
                              allowedTriggers: response.allowedTriggers ?? payload.allowedTriggers,
                              allowedConnections: response.allowedConnections ?? payload.allowedConnections,
                          }
                        : token,
                );
                onTokensChange?.(next);
                return next;
            });
            setEditingId(null);
            setStatus('Token policy saved.');
        } catch (caught) {
            setError(caught instanceof Error ? caught.message : 'Failed to save token policy.');
        } finally {
            setSaving(false);
        }
    }

    return (
        <div className="space-y-3">
            {status ? (
                <p role="status" className="rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                    {status}
                </p>
            ) : null}
            {error ? (
                <p role="alert" className="rounded-md bg-red-50 px-3 py-2 text-sm text-red-800">
                    {error}
                </p>
            ) : null}
            {items.length === 0 ? (
                <p className="text-sm text-[#706f6c]">No runtime tokens.</p>
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead>
                            <tr>
                                <th scope="col" className={thClass}>
                                    Token
                                </th>
                                <th scope="col" className={thClass}>
                                    Prefix
                                </th>
                                <th scope="col" className={thClass}>
                                    Status
                                </th>
                                <th scope="col" className={thClass}>
                                    Actions
                                </th>
                                <th scope="col" className={thClass}>
                                    Blocked actions
                                </th>
                                <th scope="col" className={thClass}>
                                    Proxies
                                </th>
                                <th scope="col" className={thClass}>
                                    Triggers
                                </th>
                                <th scope="col" className={thClass}>
                                    Connections
                                </th>
                                <th scope="col" className={thClass}>
                                    Edit
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {items.map((token) => (
                                <tr key={token.id}>
                                    <td className={tdClass}>{token.name}</td>
                                    <td className={tdClass}>
                                        <code>{token.tokenPrefix ?? '—'}…</code>
                                    </td>
                                    <td className={tdClass}>{token.revoked ? 'revoked' : 'active'}</td>
                                    <td className={tdClass}>{token.allowedActions.join(', ') || '—'}</td>
                                    <td className={tdClass}>{token.blockedActions.join(', ') || '—'}</td>
                                    <td className={tdClass}>{token.allowedProxies.join(', ') || '—'}</td>
                                    <td className={tdClass}>{token.allowedTriggers.join(', ') || '—'}</td>
                                    <td className={tdClass}>{token.allowedConnections.join(', ') || '—'}</td>
                                    <td className={tdClass}>
                                        <div className="flex flex-wrap items-center gap-2">
                                            <button
                                                type="button"
                                                className={buttonClass}
                                                disabled={!canManage}
                                                onClick={() => startEditing(token)}
                                            >
                                                Edit policy
                                            </button>
                                            {!token.revoked && canManage ? (
                                                <Form
                                                    method="post"
                                                    action={`/workspaces/${workspaceId}/tokens/${token.id}/revoke`}
                                                >
                                                    {({ processing }) => (
                                                        <button
                                                            type="submit"
                                                            disabled={processing}
                                                            className={buttonClass}
                                                        >
                                                            Revoke
                                                        </button>
                                                    )}
                                                </Form>
                                            ) : null}
                                        </div>
                                    </td>
                                </tr>
                            ))}
                        </tbody>
                    </table>
                </div>
            )}
            {!canManage ? <p className="text-xs text-[#706f6c]">Requires tokens.manage.</p> : null}
            {editingToken ? (
                <section className="space-y-3 rounded-md border border-black/10 p-3">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                        <h4 className="text-sm font-medium">Edit token policy: {editingToken.name}</h4>
                        <button type="button" className={buttonClass} onClick={closeEditor}>
                            Close
                        </button>
                    </div>
                    <PolicyEditor
                        draft={draft}
                        providers={providers}
                        includeProxies
                        proxyAccess="grant"
                        connectionInvalid={connectionIssue != null}
                        connectionEditor={
                            <ConnectionGrantEditor
                                draft={connectionDraft}
                                connections={connections}
                                providers={providers}
                                onChange={setConnectionDraft}
                            />
                        }
                        onChange={setDraft}
                    />
                    {issues.length > 0 ? (
                        <ul role="alert" className="text-sm text-red-700">
                            {issues.map((issue, index) => (
                                <li key={`${issue.field}-${issue.code}-${issue.rule ?? index}`}>
                                    {issue.field}: {issue.code}
                                    {issue.rule ? ` (${issue.rule})` : ''}
                                </li>
                            ))}
                        </ul>
                    ) : null}
                    <div className="flex flex-wrap items-center gap-2">
                        <button type="button" className={buttonClass} onClick={closeEditor} disabled={saving}>
                            Cancel
                        </button>
                        <button
                            type="button"
                            className={buttonClass}
                            onClick={() => void save()}
                            disabled={!canManage || issues.length > 0 || connectionIssue != null || saving}
                        >
                            {saving ? 'Saving policy…' : 'Save policy'}
                        </button>
                    </div>
                </section>
            ) : null}
        </div>
    );
}
