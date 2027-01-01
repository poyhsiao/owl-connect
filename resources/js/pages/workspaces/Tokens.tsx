import { Form, Link, usePage } from '@inertiajs/react';
import { useMemo, useState } from 'react';

import { ConnectionGrantEditor, default as PolicyEditor } from '@/components/PolicyEditor';
import { TokenGrantsPanel } from '@/components/PolicyPanels';
import {
    connectionGrantIssue,
    createConnectionGrantDraft,
    createPolicyEditorDraft,
    policyRulesFromEditorDraft,
    tokenGrantPayload,
    validatePolicyEditorDraft,
} from '@/lib/policy';
import type {
    ConnectionGrantDraft,
    ConnectionOption,
    PolicyEditorDraft,
    PolicyProvider,
    PolicyToken,
} from '@/lib/policy';

type Workspace = { id: number; name: string };

type PageProps = {
    workspace: Workspace;
    tokens: PolicyToken[];
    newToken: string | null;
    providers?: PolicyProvider[];
    connections?: ConnectionOption[];
    canManage?: boolean;
    status?: string | null;
    errors?: Record<string, string>;
};

const inputClass = 'rounded-md border border-[#1b1b18]/15 px-2 py-1.5 text-sm';
const buttonClass = 'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50';

export default function Tokens() {
    const page = usePage<PageProps>();
    const { workspace, tokens, newToken, status, canManage = false } = page.props;
    const providers = page.props.providers ?? [];
    const connections = page.props.connections ?? [];
    const errors = page.props.errors ?? {};
    const errorMessages = Object.values(errors);
    const statusMessage = typeof page.flash?.status === 'string' ? page.flash.status : status;

    const [name, setName] = useState('');
    const [draft, setDraft] = useState<PolicyEditorDraft>(() => createPolicyEditorDraft(null));
    const [connectionDraft, setConnectionDraft] = useState<ConnectionGrantDraft>(() => createConnectionGrantDraft());
    const issues = useMemo(() => validatePolicyEditorDraft(draft, true), [draft]);
    const connectionIssue = connectionGrantIssue(connectionDraft);
    const rules = useMemo(() => policyRulesFromEditorDraft(draft), [draft]);
    const payload = tokenGrantPayload(rules, connectionDraft);

    return (
        <main className="mx-auto my-10 max-w-4xl px-4">
            <h1 className="text-lg font-medium">Runtime tokens — {workspace.name}</h1>
            {statusMessage ? (
                <p role="status" className="mt-3 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                    {statusMessage}
                </p>
            ) : null}
            {newToken ? (
                <div className="mt-3 rounded-md border border-red-300 p-3">
                    <strong className="text-sm">New token (shown once — copy it now):</strong>
                    <code className="mt-2 block break-all">{newToken}</code>
                </div>
            ) : null}
            {errorMessages.length > 0 ? (
                <ul role="alert" className="mt-3 text-sm text-red-700">
                    {errorMessages.map((message) => (
                        <li key={message}>{message}</li>
                    ))}
                </ul>
            ) : null}

            <section className="mt-6">
                <h2 className="mb-2 text-base font-medium">Tokens</h2>
                <TokenGrantsPanel
                    workspaceId={workspace.id}
                    tokens={tokens}
                    providers={providers}
                    connections={connections}
                    canManage={canManage}
                />
            </section>

            <section className="mt-8 rounded-md border border-black/10 p-4">
                <h2 className="mb-3 text-base font-medium">Create token</h2>
                <Form
                    method="post"
                    action={`/workspaces/${workspace.id}/tokens`}
                    className="space-y-4"
                    onSuccess={() => {
                        setName('');
                        setDraft(createPolicyEditorDraft(null));
                        setConnectionDraft(createConnectionGrantDraft());
                    }}
                >
                    {({ processing }) => (
                        <>
                            <label className="flex max-w-sm flex-col gap-1 text-sm text-[#706f6c]">
                                Name
                                <input
                                    name="name"
                                    required
                                    placeholder="e.g. CI pipeline"
                                    value={name}
                                    onChange={(event) => setName(event.target.value)}
                                    className={inputClass}
                                />
                            </label>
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
                            {payload.allowedActions.map((rule, index) => (
                                <input
                                    key={`allowed-action-${index}`}
                                    type="hidden"
                                    name="allowed_actions[]"
                                    value={rule}
                                />
                            ))}
                            {payload.blockedActions.map((rule, index) => (
                                <input
                                    key={`blocked-action-${index}`}
                                    type="hidden"
                                    name="blocked_actions[]"
                                    value={rule}
                                />
                            ))}
                            {payload.allowedProxies.map((rule, index) => (
                                <input
                                    key={`allowed-proxy-${index}`}
                                    type="hidden"
                                    name="allowed_proxies[]"
                                    value={rule}
                                />
                            ))}
                            {payload.allowedTriggers.map((rule, index) => (
                                <input
                                    key={`allowed-trigger-${index}`}
                                    type="hidden"
                                    name="allowed_triggers[]"
                                    value={rule}
                                />
                            ))}
                            {payload.allowedConnections.map((rule, index) => (
                                <input
                                    key={`allowed-connection-${index}`}
                                    type="hidden"
                                    name="allowed_connections[]"
                                    value={rule}
                                />
                            ))}
                            {issues.length > 0 || connectionIssue ? (
                                <p role="alert" className="text-sm text-red-700">
                                    Fix the policy validation errors before creating the token.
                                </p>
                            ) : null}
                            <button
                                type="submit"
                                disabled={
                                    processing ||
                                    !canManage ||
                                    !name.trim() ||
                                    issues.length > 0 ||
                                    connectionIssue != null
                                }
                                className={buttonClass}
                            >
                                Create token
                            </button>
                            {!canManage ? <p className="text-xs text-[#706f6c]">Requires tokens.manage.</p> : null}
                        </>
                    )}
                </Form>
            </section>

            <p className="mt-6">
                <Link href="/dashboard" className="text-sm underline">
                    Back to dashboard
                </Link>
            </p>
        </main>
    );
}
