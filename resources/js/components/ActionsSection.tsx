import { Link } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';

type Translate = (key: string, fallback: string) => string;

export type ActionExecution = {
    locallyExecutable: boolean;
    noAuthRunnable: boolean;
};

export type ActionSummary = {
    id: string;
    service: string;
    providerName: string;
    name: string;
    description?: string;
    operationType?: string;
    requiredScopes?: string[];
    providerPermissions?: string[];
    execution: ActionExecution;
};

export type ActionConnection = {
    id: number;
    provider: string;
    name: string;
    authType: string;
    status: string;
};

export type ActionPage = {
    actions: ActionSummary[];
    serviceOptions: { service: string; displayName: string; count: number }[];
    connections: ActionConnection[];
    filters: { q: string; service: string; page: number; limit: number };
    total: number;
    hasMore: boolean;
};

export type ActionDetail = {
    action: {
        id: string;
        service: string;
        name: string;
        description?: string;
        operationType?: string;
        requiredScopes?: string[];
        providerPermissions?: string[];
        inputSchema?: JsonSchema;
        outputSchema?: JsonSchema;
        followUpActions?: string[];
    };
    providerName: string;
    service: string;
    execution: ActionExecution;
    agentMdUrl: string;
    agentMdApiUrl: string;
    connections: ActionConnection[];
};

type JsonSchema = {
    type?: string;
    description?: string;
    default?: unknown;
    const?: unknown;
    enum?: unknown[];
    anyOf?: JsonSchema[];
    properties?: Record<string, JsonSchema>;
    required?: string[];
};

const inputClass =
    'rounded-md border border-[#1b1b18]/15 bg-transparent px-2.5 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:bg-black/20 dark:text-[#EDEDEC]';
const buttonClass =
    'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:text-[#EDEDEC] disabled:opacity-50';

function readInitialQuery(): { q: string; service: string; action: string } {
    const params = new URLSearchParams(window.location.search);
    return {
        q: params.get('q') ?? '',
        service: params.get('service') ?? '',
        action: params.get('action') ?? '',
    };
}

function syncUrl(state: { q: string; service: string; action: string }, mode: 'push' | 'replace'): void {
    const params = new URLSearchParams(window.location.search);
    const entries: [string, string][] = [
        ['q', state.q],
        ['service', state.service],
        ['action', state.action],
    ];
    for (const [key, value] of entries) {
        if (value) params.set(key, value);
        else params.delete(key);
    }
    const suffix = params.toString();
    const url = `${window.location.pathname}${suffix ? `?${suffix}` : ''}`;
    if (mode === 'push') window.history.pushState(null, '', url);
    else window.history.replaceState(null, '', url);
}

function goLiteral(value: unknown): string {
    if (value === null || value === undefined) return 'nil';
    if (Array.isArray(value)) return `[]any{${value.map(goLiteral).join(', ')}}`;
    if (typeof value === 'object') {
        const fields = Object.entries(value as Record<string, unknown>).map(
            ([key, item]) => `${JSON.stringify(key)}: ${goLiteral(item)}`,
        );
        return `map[string]any{${fields.join(', ')}}`;
    }
    return JSON.stringify(value);
}

function actionPath(query: string, service: string, page: number, limit: number): string {
    const params = new URLSearchParams({ page: String(page), limit: String(limit) });
    if (query) params.set('q', query);
    if (service) params.set('service', service);
    return `/api/console/actions?${params.toString()}`;
}

function shellSingleQuote(value: string): string {
    return `'${value.replace(/'/g, `'\\''`)}'`;
}

function describeSchemaType(schema?: JsonSchema): string {
    if (!schema) return 'unknown';
    if (schema.const !== undefined) return JSON.stringify(schema.const);
    if (Array.isArray(schema.enum)) return schema.enum.map((value) => JSON.stringify(value)).join(' | ');
    if (Array.isArray(schema.anyOf)) return schema.anyOf.map((value) => describeSchemaType(value)).join(' | ');
    return typeof schema.type === 'string' ? schema.type : 'unknown';
}

function exampleValue(schema?: JsonSchema): unknown {
    if (!schema) return '';
    if (schema.default !== undefined) return schema.default;
    if (schema.const !== undefined) return schema.const;
    if (Array.isArray(schema.enum)) return schema.enum[0];
    if (schema.type === 'integer' || schema.type === 'number') return 1;
    if (schema.type === 'boolean') return false;
    if (schema.type === 'array') return [];
    if (schema.type === 'object') return {};
    return '';
}

function exampleInput(schema?: JsonSchema): string {
    const properties = schema?.properties && typeof schema.properties === 'object' ? schema.properties : {};
    const requiredFields = Array.isArray(schema?.required)
        ? schema.required.filter((key): key is string => typeof key === 'string')
        : [];
    const value: Record<string, unknown> = {};
    for (const key of requiredFields) {
        value[key] = exampleValue(properties[key]);
    }
    return JSON.stringify(value, null, 2);
}

type Parameter = { name: string; required: boolean; type: string; description: string };

function parameterSummaries(schema?: JsonSchema): Parameter[] {
    const requiredFields = Array.isArray(schema?.required)
        ? schema.required.filter((key): key is string => typeof key === 'string')
        : [];
    const required = new Set(requiredFields);
    const properties = schema?.properties && typeof schema.properties === 'object' ? schema.properties : {};
    return Object.entries(properties).map(([name, property]) => ({
        name,
        required: required.has(name),
        type: describeSchemaType(property),
        description: typeof property.description === 'string' ? property.description : '',
    }));
}

function actionConnectionName(connection: ActionConnection): string {
    return connection.name?.trim() || 'default';
}

function reconcileConnectionName(current: string | undefined, connections: ActionConnection[]): string | undefined {
    if (current && connections.some((connection) => actionConnectionName(connection) === current)) return current;
    if (connections.length === 1) return actionConnectionName(connections[0]);
    return connections.find((connection) => actionConnectionName(connection) === 'default') ? 'default' : undefined;
}

function buildExamples(detail: ActionDetail, origin: string, connectionName?: string): Record<string, string> {
    const endpoint = `${origin}/v1/actions/${encodeURIComponent(detail.action.id)}`;
    const input = JSON.parse(exampleInput(detail.action.inputSchema)) as Record<string, unknown>;
    const body = { input };
    const bodyJson = JSON.stringify(body, null, 2);
    const connectionOption = connectionName ? `, ${JSON.stringify(connectionName)}` : '';
    const mcpBody = JSON.stringify(
        {
            jsonrpc: '2.0',
            id: 1,
            method: 'tools/call',
            params: {
                name: 'execute_action',
                arguments: {
                    actionId: detail.action.id,
                    ...(connectionName ? { connectionName } : {}),
                    input,
                },
            },
        },
        null,
        2,
    );

    return {
        sdk: [
            'import "app/sdk/owl"',
            '',
            `client := owl.New(${JSON.stringify(origin)}, os.Getenv("OWL_RUNTIME_TOKEN"))`,
            `result, err := client.Execute(ctx, ${JSON.stringify(detail.action.id)}${connectionOption}, ${goLiteral(input)})`,
            'if err != nil {',
            '    log.Fatal(err)',
            '}',
            'fmt.Println(result.Status, string(result.Body))',
        ].join('\n'),
        cli: [
            `export OWL_BASE_URL=${shellSingleQuote(origin)}`,
            'export OWL_RUNTIME_TOKEN="<RUNTIME_TOKEN>"',
            '',
            `owl execute ${shellSingleQuote(detail.action.id)} \\`,
            ...(connectionName ? [`  -connection ${shellSingleQuote(connectionName)} \\`] : []),
            `  -input ${shellSingleQuote(JSON.stringify(input))}`,
        ].join('\n'),
        curl: [
            `curl -s ${shellSingleQuote(endpoint)} \\`,
            "  -H 'content-type: application/json' \\",
            '  -H "Authorization: Bearer $OWL_RUNTIME_TOKEN" \\',
            ...(connectionName ? [`  -H ${shellSingleQuote(`x-oo-connector-alias: ${connectionName}`)} \\`] : []),
            `  -d ${shellSingleQuote(JSON.stringify(body))}`,
        ].join('\n'),
        mcp: [
            `curl -s ${shellSingleQuote(`${origin}/mcp`)} \\`,
            "  -H 'content-type: application/json' \\",
            '  -H "Authorization: Bearer $OWL_RUNTIME_TOKEN" \\',
            `  -d ${shellSingleQuote(mcpBody)}`,
        ].join('\n'),
        agent: [
            `Read ${origin}${detail.agentMdApiUrl} to discover the request contract for ${detail.action.name}.`,
            `Then call ${endpoint} with JSON shaped as ${bodyJson}.`,
            'Use the runtime endpoint above. Do not call the provider API directly unless explicitly asked.',
        ].join('\n'),
    };
}

export type ActionsSectionProps = {
    initialPage: ActionPage;
    translations: Record<string, string>;
    permissions: string[];
    workspaceId: number | null;
};

export default function ActionsSection({ initialPage, translations, permissions, workspaceId }: ActionsSectionProps) {
    const t: Translate = (key, fallback) => translations[key] ?? fallback;
    const [initial] = useState(readInitialQuery);
    const [query, setQuery] = useState(initial.q);
    const [service, setService] = useState(initial.service);
    const [selectedActionId, setSelectedActionId] = useState(initial.action);
    const [actions, setActions] = useState<ActionSummary[]>(initialPage.actions);
    const [serviceOptions, setServiceOptions] = useState(initialPage.serviceOptions);
    const [total, setTotal] = useState(initialPage.total);
    const [hasMore, setHasMore] = useState(initialPage.hasMore);
    const [page, setPage] = useState(initialPage.filters.page);
    const [loading, setLoading] = useState(false);
    const [listError, setListError] = useState<string | null>(null);
    const generation = useRef(0);

    useEffect(() => {
        syncUrl({ q: query, service, action: selectedActionId }, 'replace');
    }, [query, service, selectedActionId]);

    useEffect(() => {
        function onPopState(): void {
            const next = readInitialQuery();
            setQuery(next.q);
            setService(next.service);
            setSelectedActionId(next.action);
        }
        window.addEventListener('popstate', onPopState);
        return () => window.removeEventListener('popstate', onPopState);
    }, []);

    async function fetchPage(
        q: string,
        selectedService: string,
        targetPage: number,
        append: boolean,
        requestGeneration: number,
    ): Promise<void> {
        setLoading(true);
        setListError(null);
        try {
            const response = await fetch(
                actionPath(q, selectedService, targetPage, initialPage.filters?.limit ?? 120),
                {
                    credentials: 'same-origin',
                    headers: { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
                },
            );
            if (!response.ok) throw new Error(String(response.status));
            const next = (await response.json()) as ActionPage;
            if (requestGeneration !== generation.current) return;
            setActions((current) => (append ? [...current, ...next.actions] : next.actions));
            setServiceOptions(next.serviceOptions);
            setTotal(next.total);
            setHasMore(next.hasMore);
            setPage(targetPage);
        } catch {
            if (requestGeneration === generation.current) {
                setListError(t('actions.loadError', 'Could not load actions.'));
            }
        } finally {
            if (requestGeneration === generation.current) setLoading(false);
        }
    }

    useEffect(() => {
        const timer = window.setTimeout(() => {
            const requestGeneration = ++generation.current;
            void fetchPage(query.trim(), service, 1, false, requestGeneration);
        }, 200);
        return () => window.clearTimeout(timer);
    }, [query, service]);

    const filtersActive = query.trim() !== '' || service !== '';

    return (
        <section className="space-y-4">
            <h2 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">{t('actions.title', 'Actions')}</h2>

            <div className="flex flex-wrap items-end gap-3">
                <label className="flex min-w-56 flex-1 flex-col gap-1 text-sm text-[#706f6c]">
                    {t('actions.searchPlaceholder', 'Search actions')}
                    <input
                        type="search"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        placeholder={t('actions.searchPlaceholder', 'Search actions')}
                        className={inputClass}
                    />
                </label>
                <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                    {t('actions.provider', 'Provider')}
                    <select value={service} onChange={(event) => setService(event.target.value)} className={inputClass}>
                        <option value="">{t('actions.allProviders', 'All providers')}</option>
                        {serviceOptions.map((option) => (
                            <option key={option.service} value={option.service}>
                                {option.displayName} ({option.service})
                            </option>
                        ))}
                    </select>
                </label>
                {filtersActive ? (
                    <button
                        type="button"
                        className={buttonClass}
                        onClick={() => {
                            setQuery('');
                            setService('');
                        }}
                    >
                        {t('actions.clear', 'Clear filters')}
                    </button>
                ) : null}
            </div>

            <div className="grid gap-4 lg:grid-cols-[minmax(260px,1fr)_minmax(0,2fr)]">
                <div className="flex flex-col rounded-md border border-black/10 dark:border-white/15">
                    <div className="flex items-center justify-between gap-2 border-b border-black/10 px-3 py-2 dark:border-white/15">
                        <strong className="text-sm font-medium">
                            {t('actions.actionsCount', 'Actions ({count})').replace('{count}', String(total))}
                        </strong>
                        {loading ? <span className="text-xs text-[#706f6c]">…</span> : null}
                    </div>
                    {listError ? (
                        <p role="alert" className="p-3 text-sm text-red-700">
                            {listError}
                        </p>
                    ) : null}
                    {actions.length === 0 && !loading ? (
                        <div className="space-y-1 p-3">
                            <p className="text-sm font-medium">{t('actions.noActionsTitle', 'No actions found')}</p>
                            <p className="text-sm text-[#706f6c]">
                                {t('actions.noActionsDescription', 'No actions match the current filters.')}
                            </p>
                        </div>
                    ) : (
                        <ul className="max-h-[70vh] divide-y divide-black/5 overflow-y-auto dark:divide-white/10">
                            {actions.map((action) => {
                                const selected = selectedActionId === action.id;
                                return (
                                    <li key={action.id}>
                                        <button
                                            type="button"
                                            onClick={() => {
                                                setSelectedActionId(action.id);
                                                syncUrl({ q: query, service, action: action.id }, 'push');
                                            }}
                                            aria-current={selected ? 'true' : undefined}
                                            className={`flex w-full items-start justify-between gap-2 px-3 py-2 text-left text-sm ${
                                                selected
                                                    ? 'bg-[#1b1b18]/5 font-medium dark:bg-white/10'
                                                    : 'hover:bg-[#1b1b18]/5 dark:hover:bg-white/5'
                                            }`}
                                        >
                                            <span className="min-w-0">
                                                <span className="block truncate">{action.name}</span>
                                                <span className="block truncate font-mono text-xs text-[#706f6c]">
                                                    {action.id}
                                                </span>
                                                <span className="block truncate text-xs text-[#706f6c]">
                                                    {action.providerName} ·{' '}
                                                    {action.execution.locallyExecutable
                                                        ? t('actions.locallyExecutable', 'Locally executable')
                                                        : t('actions.catalogOnly', 'Catalog only')}{' '}
                                                    ·{' '}
                                                    {action.execution.noAuthRunnable
                                                        ? t('actions.noAuth', 'No auth')
                                                        : t('actions.needsCredential', 'Credential required')}
                                                </span>
                                            </span>
                                            <span aria-hidden="true">›</span>
                                        </button>
                                    </li>
                                );
                            })}
                        </ul>
                    )}
                    {hasMore ? (
                        <div className="flex items-center justify-between gap-2 border-t border-black/10 px-3 py-2 text-xs text-[#706f6c] dark:border-white/15">
                            <span>
                                {t('actions.showing', `${actions.length} of ${total} shown`)
                                    .replace('{shown}', String(actions.length))
                                    .replace('{total}', String(total))}
                            </span>
                            <button
                                type="button"
                                className={buttonClass}
                                disabled={loading}
                                onClick={() =>
                                    void fetchPage(query.trim(), service, page + 1, true, generation.current)
                                }
                            >
                                {t('actions.showMore', 'Show more')}
                            </button>
                        </div>
                    ) : null}
                </div>

                <div className="rounded-md border border-black/10 p-4 dark:border-white/15">
                    {selectedActionId ? (
                        <ActionDetailPanel
                            actionId={selectedActionId}
                            translations={translations}
                            canDebug={permissions.includes('connections.write')}
                            workspaceId={workspaceId}
                        />
                    ) : (
                        <p className="text-sm text-[#706f6c]">
                            {t(
                                'actions.selectActionDescription',
                                'Select an action to see its parameters and examples.',
                            )}
                        </p>
                    )}
                </div>
            </div>
        </section>
    );
}

function ActionDetailPanel({
    actionId,
    translations,
    canDebug,
    workspaceId,
}: {
    actionId: string;
    translations: Record<string, string>;
    canDebug: boolean;
    workspaceId: number | null;
}) {
    const t: Translate = (key, fallback) => translations[key] ?? fallback;
    const [detail, setDetail] = useState<ActionDetail | null>(null);
    const [error, setError] = useState<string | null>(null);
    const [debugOpen, setDebugOpen] = useState(false);

    useEffect(() => {
        let cancelled = false;
        setDetail(null);
        setError(null);
        setDebugOpen(false);
        fetch(`/api/console/actions/${encodeURIComponent(actionId)}`, {
            credentials: 'same-origin',
            headers: { Accept: 'application/json' },
        })
            .then((response) => {
                if (!response.ok) throw new Error(String(response.status));
                return response.json() as Promise<ActionDetail>;
            })
            .then((loaded) => {
                if (!cancelled) setDetail(loaded);
            })
            .catch(() => {
                if (!cancelled) setError(t('actions.actionNotFound', 'Action not found.'));
            });
        return () => {
            cancelled = true;
        };
    }, [actionId]);

    if (error)
        return (
            <p role="alert" className="text-sm text-red-700">
                {error}
            </p>
        );
    if (!detail) {
        return <p className="text-sm text-[#706f6c]">{t('actions.loadingDetails', 'Loading action details…')}</p>;
    }

    const parameters = parameterSummaries(detail.action.inputSchema);
    const scopes = detail.action.requiredScopes ?? [];

    return (
        <div className="space-y-4">
            <div className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h3 className="text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]">{detail.action.name}</h3>
                    <p className="font-mono text-xs text-[#706f6c]">{detail.action.id}</p>
                </div>
                <div className="flex flex-wrap gap-1.5 text-xs">
                    <span className="rounded border border-black/10 px-1.5 py-0.5 dark:border-white/20">
                        {detail.execution.locallyExecutable
                            ? t('actions.locallyExecutable', 'Locally executable')
                            : t('actions.catalogOnly', 'Catalog only')}
                    </span>
                    <span className="rounded border border-black/10 px-1.5 py-0.5 dark:border-white/20">
                        {detail.execution.noAuthRunnable
                            ? t('actions.noAuth', 'No auth')
                            : t('actions.needsCredential', 'Credential required')}
                    </span>
                    <span className="rounded border border-black/10 px-1.5 py-0.5 dark:border-white/20">
                        {detail.providerName}
                    </span>
                </div>
            </div>

            {detail.action.description ? <p className="text-sm text-[#706f6c]">{detail.action.description}</p> : null}

            <div className="flex flex-wrap gap-2">
                {canDebug && detail.execution.locallyExecutable ? (
                    <button type="button" className={buttonClass} onClick={() => setDebugOpen((open) => !open)}>
                        {debugOpen
                            ? t('actions.closeDebug', 'Close debug runner')
                            : t('actions.debugAction', 'Debug action')}
                    </button>
                ) : null}
                <a href={detail.agentMdUrl} target="_blank" rel="noreferrer" className={buttonClass}>
                    Agent.md
                </a>
                <Link href={`/console/providers/${encodeURIComponent(detail.service)}`} className={buttonClass}>
                    {t('actions.provider', 'Provider')}
                </Link>
            </div>

            <div>
                <h4 className="mb-1 text-sm font-medium">{t('actions.requiredScopes', 'Required scopes')}</h4>
                {scopes.length === 0 ? (
                    <p className="text-sm text-[#706f6c]">{t('providers.noScopes', 'No scopes declared.')}</p>
                ) : (
                    <div className="flex flex-wrap gap-1.5">
                        {scopes.map((scope) => (
                            <code key={scope} className="rounded bg-black/5 px-1.5 py-0.5 text-xs dark:bg-white/10">
                                {scope}
                            </code>
                        ))}
                    </div>
                )}
            </div>

            <details className="rounded-md border border-black/10 p-3 dark:border-white/15">
                <summary className="cursor-pointer text-sm font-medium">
                    {t('actions.parameters', 'Parameters')} ({parameters.length})
                </summary>
                {parameters.length === 0 ? (
                    <p className="mt-2 text-sm text-[#706f6c]">
                        {t('actions.noInputParameters', 'No input parameters.')}
                    </p>
                ) : (
                    <ul className="mt-2 divide-y divide-black/5 text-sm dark:divide-white/10">
                        {parameters.map((parameter) => (
                            <li key={parameter.name} className="flex flex-wrap items-start justify-between gap-2 py-2">
                                <div>
                                    <code className="font-medium">{parameter.name}</code>
                                    {parameter.description ? (
                                        <p className="text-xs text-[#706f6c]">{parameter.description}</p>
                                    ) : null}
                                </div>
                                <span className="text-xs text-[#706f6c]">
                                    {parameter.required
                                        ? t('actions.required', 'required')
                                        : t('actions.optional', 'optional')}{' '}
                                    · {parameter.type}
                                </span>
                            </li>
                        ))}
                    </ul>
                )}
            </details>

            <ExampleTabs detail={detail} translations={translations} />

            {debugOpen && canDebug ? (
                <DebugRunner detail={detail} translations={translations} workspaceId={workspaceId} />
            ) : null}
        </div>
    );
}

function ExampleTabs({ detail, translations }: { detail: ActionDetail; translations: Record<string, string> }) {
    const t: Translate = (key, fallback) => translations[key] ?? fallback;
    const tabs = [
        { id: 'sdk', label: 'SDK' },
        { id: 'cli', label: 'CLI' },
        { id: 'curl', label: 'cURL' },
        { id: 'mcp', label: 'MCP' },
        { id: 'agent', label: 'Agent.md' },
    ] as const;
    type TabId = (typeof tabs)[number]['id'];
    const [active, setActive] = useState<TabId>('sdk');
    const [connectionName, setConnectionName] = useState<string | undefined>(() =>
        reconcileConnectionName(undefined, detail.connections),
    );
    const [copied, setCopied] = useState(false);
    const examples = buildExamples(detail, window.location.origin, connectionName);
    const selected = tabs.find((tab) => tab.id === active) ?? tabs[0];

    useEffect(() => {
        setConnectionName((current) => reconcileConnectionName(current, detail.connections));
    }, [detail.connections]);

    async function copyExample(): Promise<void> {
        try {
            await navigator.clipboard.writeText(examples[selected.id]);
            setCopied(true);
            window.setTimeout(() => setCopied(false), 1500);
        } catch {
            setCopied(false);
        }
    }

    return (
        <section className="rounded-md border border-black/10 p-3 dark:border-white/15">
            <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <div>
                    <h4 className="text-sm font-medium">{t('actions.useFromClient', 'Use from a client')}</h4>
                    <p className="text-xs text-[#706f6c]">
                        {t('actions.clientExampleHelp', 'Examples use a Workspace Runtime Token.')}
                    </p>
                </div>
                <div className="flex items-center gap-2">
                    {detail.connections.length > 1 ? (
                        <select
                            aria-label={t('actions.connection', 'Connection')}
                            value={connectionName ?? ''}
                            onChange={(event) => setConnectionName(event.target.value || undefined)}
                            className={inputClass}
                        >
                            <option value="">{t('actions.selectConnection', 'Select connection')}</option>
                            {detail.connections.map((connection) => (
                                <option key={connection.id} value={actionConnectionName(connection)}>
                                    {actionConnectionName(connection)}
                                </option>
                            ))}
                        </select>
                    ) : null}
                    <button type="button" className={buttonClass} onClick={() => void copyExample()}>
                        {copied
                            ? t('actions.copiedExample', 'Copied')
                            : t('actions.copyExample', `Copy ${selected.label}`).replace('{label}', selected.label)}
                    </button>
                </div>
            </div>
            <div
                className="mb-2 flex flex-wrap gap-1"
                role="tablist"
                aria-label={t('actions.actionExamples', 'Action examples')}
            >
                {tabs.map((tab) => (
                    <button
                        key={tab.id}
                        type="button"
                        role="tab"
                        aria-selected={active === tab.id}
                        onClick={() => setActive(tab.id)}
                        className={`rounded px-2 py-1 text-xs ${
                            active === tab.id
                                ? 'bg-[#1b1b18] text-[#EDEDEC] dark:bg-[#EDEDEC] dark:text-[#1b1b18]'
                                : 'border border-black/10 dark:border-white/20'
                        }`}
                    >
                        {tab.label}
                    </button>
                ))}
            </div>
            <pre className="overflow-x-auto rounded bg-black/5 p-3 text-xs leading-relaxed dark:bg-white/5">
                <code>{examples[selected.id]}</code>
            </pre>
        </section>
    );
}

function DebugRunner({
    detail,
    translations,
    workspaceId,
}: {
    detail: ActionDetail;
    translations: Record<string, string>;
    workspaceId: number | null;
}) {
    const t: Translate = (key, fallback) => translations[key] ?? fallback;
    const [input, setInput] = useState(() => exampleInput(detail.action.inputSchema));
    const [connectionName, setConnectionName] = useState<string | undefined>(() =>
        reconcileConnectionName(undefined, detail.connections),
    );
    const [running, setRunning] = useState(false);
    const [result, setResult] = useState<{ ok: boolean; body: string } | null>(null);

    const connectionRequired = detail.connections.length > 1 && !connectionName;

    async function run(): Promise<void> {
        let parsed: Record<string, unknown>;
        try {
            parsed = input.trim() ? (JSON.parse(input) as Record<string, unknown>) : {};
        } catch {
            setResult({ ok: false, body: t('actions.invalidInput', 'Input must be valid JSON.') });
            return;
        }
        setRunning(true);
        setResult(null);
        try {
            const csrf = document.querySelector('meta[name="csrf-token"]')?.getAttribute('content') ?? '';
            const response = await fetch(`/api/console/actions/${encodeURIComponent(detail.action.id)}/debug`, {
                method: 'POST',
                credentials: 'same-origin',
                headers: {
                    'Content-Type': 'application/json',
                    Accept: 'application/json',
                    'X-Requested-With': 'XMLHttpRequest',
                    ...(csrf ? { 'X-CSRF-TOKEN': csrf } : {}),
                },
                body: JSON.stringify({
                    workspaceId,
                    input: parsed,
                    ...(connectionName ? { connectionName } : {}),
                }),
            });
            const payload = (await response.json()) as unknown;
            const body = response.ok && typeof payload === 'string' ? payload : JSON.stringify(payload, null, 2);
            setResult({ ok: response.ok, body });
        } catch (error) {
            setResult({
                ok: false,
                body: error instanceof Error ? error.message : t('actions.actionFailed', 'Action failed.'),
            });
        } finally {
            setRunning(false);
        }
    }

    return (
        <section className="space-y-3 rounded-md border border-black/20 p-3 dark:border-white/25">
            <h4 className="text-sm font-medium">{t('actions.debugAction', 'Debug action')}</h4>
            {detail.connections.length > 1 ? (
                <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                    {t('actions.connection', 'Connection')}
                    <select
                        value={connectionName ?? ''}
                        onChange={(event) => setConnectionName(event.target.value || undefined)}
                        className={inputClass}
                    >
                        <option value="">{t('actions.selectConnection', 'Select connection')}</option>
                        {detail.connections.map((connection) => (
                            <option key={connection.id} value={actionConnectionName(connection)}>
                                {actionConnectionName(connection)}
                            </option>
                        ))}
                    </select>
                    {connectionRequired ? (
                        <span className="text-xs text-amber-700">
                            {t('actions.connectionRequired', 'Select a connection before running.')}
                        </span>
                    ) : null}
                </label>
            ) : null}
            <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                {t('actions.input', 'Input (JSON)')}
                <textarea
                    rows={6}
                    spellCheck={false}
                    value={input}
                    onChange={(event) => setInput(event.target.value)}
                    className={`${inputClass} font-mono text-xs leading-relaxed`}
                />
            </label>
            <button
                type="button"
                className={buttonClass}
                disabled={running || connectionRequired}
                onClick={() => void run()}
            >
                {running ? t('actions.running', 'Running…') : t('actions.run', 'Run')}
            </button>
            {result ? (
                <div className="space-y-1">
                    <div className="flex items-center gap-2 text-xs">
                        <span
                            className={`rounded border px-1.5 py-0.5 ${
                                result.ok
                                    ? 'border-emerald-600/30 bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300'
                                    : 'border-red-600/30 bg-red-50 text-red-800 dark:bg-red-950 dark:text-red-300'
                            }`}
                        >
                            {result.ok ? t('common.success', 'Success') : t('common.failed', 'Failed')}
                        </span>
                        <span className="font-mono text-[#706f6c]">{detail.action.id}</span>
                    </div>
                    <pre className="max-h-80 overflow-auto rounded bg-black/5 p-3 text-xs leading-relaxed dark:bg-white/5">
                        <code>{result.body}</code>
                    </pre>
                </div>
            ) : null}
        </section>
    );
}
