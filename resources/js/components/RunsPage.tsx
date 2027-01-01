import { useEffect, useRef, useState } from 'react';

export type RunFilters = {
    service: string;
    actionId: string;
    caller: string;
    ok: string;
};

export type RunLogView = {
    id: string;
    service: string;
    actionId: string;
    caller: string;
    startedAt: string;
    completedAt?: string;
    createdAtLabel?: string;
    durationMs?: number;
    ok: boolean;
    connectionId?: number;
    connectionName?: string;
    runtimeTokenId?: number;
    policy?: {
        allowed: boolean;
        code?: string;
        checks?: { source: string; outcome: string; rule?: string }[];
    };
    inputSummary?: string;
    outputSummary?: string;
    errorCode?: string;
    errorMessage?: string;
};

export type ServiceOption = {
    service: string;
    count: number;
};

type RunsPageProps = {
    initialRuns: RunLogView[];
    nextCursor?: string;
    filters: RunFilters;
    serviceOptions?: ServiceOption[];
    translations: Record<string, string>;
};

const pageLimit = 50;
const detailThreshold = 120;

const allValue = '__all__';
const inputClass =
    'rounded-md border border-[#1b1b18]/15 bg-transparent px-2 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:bg-black/20 dark:text-[#EDEDEC] disabled:opacity-50';
const buttonClass =
    'rounded-md border border-[#1b1b18]/15 px-2.5 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:text-[#EDEDEC] disabled:opacity-50';
const thClass = 'border-b border-black/10 px-2 py-2 text-left font-medium whitespace-nowrap dark:border-white/15';
const tdClass = 'border-b border-black/5 px-2 py-2 align-top dark:border-white/10';

function parseFilters(input: Partial<RunFilters> | Record<string, string> | undefined): RunFilters {
    const caller = input?.caller ?? '';
    const ok = input?.ok ?? '';
    return {
        service: input?.service ?? '',
        actionId: input?.actionId ?? '',
        caller: caller === 'http' || caller === 'mcp' || caller === 'web' ? caller : '',
        ok: ok === 'true' || ok === 'false' ? ok : '',
    };
}

function filtersPath(filters: RunFilters, cursor?: string): string {
    const query = new URLSearchParams({ limit: String(pageLimit) });
    if (cursor) query.set('cursor', cursor);
    if (filters.service) query.set('service', filters.service);
    if (filters.actionId) query.set('actionId', filters.actionId);
    if (filters.caller) query.set('caller', filters.caller);
    if (filters.ok) query.set('ok', filters.ok);
    return `/api/console/runs?${query.toString()}`;
}

function syncUrl(filters: RunFilters): void {
    const query = new URLSearchParams(window.location.search);
    for (const key of ['service', 'actionId', 'caller', 'ok']) {
        const value = filters[key as keyof RunFilters];
        if (value) query.set(key, value);
        else query.delete(key);
    }
    const suffix = query.toString();
    window.history.pushState(null, '', `${window.location.pathname}${suffix ? `?${suffix}` : ''}`);
}

function compactSummary(value?: string | null): string {
    if (!value) return '';
    return value.length > detailThreshold ? `${value.slice(0, detailThreshold - 3)}...` : value;
}

function prettySummary(value?: string | null): string {
    if (!value) return '';
    try {
        return JSON.stringify(JSON.parse(value), null, 2);
    } catch {
        return value;
    }
}

function durationLabel(run: RunLogView): string {
    if (typeof run.durationMs === 'number') return `${run.durationMs} ms`;
    if (run.completedAt) {
        const ms = Math.max(0, new Date(run.completedAt).getTime() - new Date(run.startedAt).getTime());
        return `${ms} ms`;
    }
    return '—';
}

export default function RunsPage({
    initialRuns,
    nextCursor: initialCursor = '',
    filters: initialFilters,
    serviceOptions: initialServiceOptions = [],
    translations,
}: RunsPageProps) {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const [runs, setRuns] = useState<RunLogView[]>(initialRuns);
    const [nextCursor, setNextCursor] = useState<string>(initialCursor);
    const [filters, setFilters] = useState<RunFilters>(() => parseFilters(initialFilters));
    const [actionDraft, setActionDraft] = useState<string>(initialFilters.actionId ?? '');
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState<string | null>(null);
    const [copiedID, setCopiedID] = useState<string | null>(null);
    const [expanded, setExpanded] = useState<Set<string>>(() => new Set());
    const requestGeneration = useRef(0);

    useEffect(() => {
        if (!copiedID) return;
        const timeout = window.setTimeout(() => setCopiedID(null), 1500);
        return () => window.clearTimeout(timeout);
    }, [copiedID]);

    useEffect(() => {
        function onPopState(): void {
            const next = parseFilters(Object.fromEntries(new URLSearchParams(window.location.search)));
            setFilters(next);
            setActionDraft(next.actionId);
            void fetchPage(next);
        }
        window.addEventListener('popstate', onPopState);
        return () => window.removeEventListener('popstate', onPopState);
    }, []);

    async function fetchPage(nextFilters: RunFilters, cursor?: string, append = false): Promise<void> {
        const generation = ++requestGeneration.current;
        setLoading(true);
        setError(null);
        try {
            const response = await fetch(filtersPath(nextFilters, cursor), {
                credentials: 'same-origin',
                headers: { Accept: 'application/json', 'X-Requested-With': 'XMLHttpRequest' },
            });
            const payload = await response.json().catch(() => ({}));
            if (!response.ok) {
                throw new Error(
                    typeof payload.error === 'string'
                        ? payload.error
                        : t('runs.loadMoreFailed', 'Could not load runs.'),
                );
            }
            if (generation !== requestGeneration.current) return;
            const items = Array.isArray(payload.items) ? (payload.items as RunLogView[]) : [];
            setRuns((current) => (append ? [...current, ...items] : items));
            setNextCursor(typeof payload.nextCursor === 'string' ? payload.nextCursor : '');
        } catch (caught) {
            if (generation !== requestGeneration.current) return;
            setError(caught instanceof Error ? caught.message : t('runs.loadMoreFailed', 'Could not load runs.'));
        } finally {
            if (generation === requestGeneration.current) setLoading(false);
        }
    }

    function applyFilters(nextFilters: RunFilters): void {
        const normalized = parseFilters(nextFilters);
        requestGeneration.current += 1;
        setFilters(normalized);
        setActionDraft(normalized.actionId);
        setLoading(false);
        setError(null);
        syncUrl(normalized);
        void fetchPage(normalized);
    }

    function updateFilter(name: keyof RunFilters, value: string): void {
        applyFilters({ ...filters, [name]: value });
    }

    function toggleResult(id: string): void {
        setExpanded((current) => {
            const next = new Set(current);
            if (next.has(id)) next.delete(id);
            else next.add(id);
            return next;
        });
    }

    async function copyExecutionID(id: string): Promise<void> {
        try {
            await navigator.clipboard.writeText(id);
            setCopiedID(id);
        } catch {
            setError(t('runs.copyFailed', 'Could not copy execution ID.'));
        }
    }

    const serviceCounts = new Map<string, number>();
    const seenIDs = new Set<string>();
    const callers = new Set<string>(['http', 'mcp', 'web']);
    for (const run of runs) {
        if (seenIDs.has(run.id)) continue;
        seenIDs.add(run.id);
        serviceCounts.set(run.service, (serviceCounts.get(run.service) ?? 0) + 1);
        callers.add(run.caller);
    }
    for (const option of initialServiceOptions) {
        serviceCounts.set(option.service, Math.max(serviceCounts.get(option.service) ?? 0, option.count));
    }
    if (filters.service && !serviceCounts.has(filters.service)) {
        serviceCounts.set(filters.service, 0);
    }
    const serviceOptions = [...serviceCounts.entries()].sort(([a], [b]) => a.localeCompare(b));
    const callerOptions = [...callers].sort();

    return (
        <section className="space-y-4 text-[#1b1b18] dark:text-[#EDEDEC]">
            <div>
                <h2 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                    {t('runs.title', 'Runs')}
                </h2>
                <p className="text-xs text-[#706f6c] dark:text-[#A3A39F]">
                    {t('runs.timezoneNote', 'Times are shown in the workspace timezone.')}
                </p>
            </div>

            <div className="flex flex-wrap items-center gap-2">
                <form
                    className="flex items-center gap-1"
                    onSubmit={(event) => {
                        event.preventDefault();
                        updateFilter('actionId', actionDraft.trim());
                    }}
                >
                    <input
                        type="search"
                        value={actionDraft}
                        onChange={(event) => setActionDraft(event.target.value)}
                        placeholder={t('runs.actionPlaceholder', 'Filter by action ID')}
                        aria-label={t('runs.action', 'Action')}
                        className={inputClass}
                    />
                    <button
                        type="submit"
                        className={buttonClass}
                        aria-label={t('runs.applyActionFilter', 'Apply action filter')}
                    >
                        {t('runs.applyActionFilter', 'Apply action filter')}
                    </button>
                </form>
                <label className="flex items-center gap-1 text-xs text-[#706f6c] dark:text-[#A3A39F]">
                    <span>{t('runs.service', 'Service')}</span>
                    <select
                        aria-label={t('runs.service', 'Service')}
                        value={filters.service || allValue}
                        onChange={(event) =>
                            updateFilter('service', event.target.value === allValue ? '' : event.target.value)
                        }
                        className={inputClass}
                    >
                        <option value={allValue}>{t('runs.allServices', 'All services')}</option>
                        {serviceOptions.map(([service, count]) => (
                            <option key={service} value={service}>
                                {service} ({count})
                            </option>
                        ))}
                    </select>
                </label>
                <label className="flex items-center gap-1 text-xs text-[#706f6c] dark:text-[#A3A39F]">
                    <span>{t('runs.caller', 'Caller')}</span>
                    <select
                        aria-label={t('runs.caller', 'Caller')}
                        value={filters.caller || allValue}
                        onChange={(event) =>
                            updateFilter('caller', event.target.value === allValue ? '' : event.target.value)
                        }
                        className={inputClass}
                    >
                        <option value={allValue}>{t('runs.allCallers', 'All callers')}</option>
                        {callerOptions.map((caller) => (
                            <option key={caller} value={caller}>
                                {caller}
                            </option>
                        ))}
                    </select>
                </label>
                <label className="flex items-center gap-1 text-xs text-[#706f6c] dark:text-[#A3A39F]">
                    <span>{t('runs.status', 'Status')}</span>
                    <select
                        aria-label={t('runs.status', 'Status')}
                        value={filters.ok || allValue}
                        onChange={(event) =>
                            updateFilter('ok', event.target.value === allValue ? '' : event.target.value)
                        }
                        className={inputClass}
                    >
                        <option value={allValue}>{t('runs.allStatuses', 'All statuses')}</option>
                        <option value="true">{t('common.success', 'Success')}</option>
                        <option value="false">{t('common.failed', 'Failed')}</option>
                    </select>
                </label>
            </div>

            {runs.length === 0 && !loading ? (
                <div className="rounded-md border border-black/10 p-6 text-center dark:border-white/15">
                    <p className="text-sm font-medium">{t('runs.noRunsTitle', 'No runs found')}</p>
                    <p className="mt-1 text-xs text-[#706f6c] dark:text-[#A3A39F]">
                        {t('runs.noRunsDescription', 'Try clearing or changing the filters.')}
                    </p>
                </div>
            ) : (
                <div className="overflow-x-auto">
                    <table className="w-full text-sm">
                        <thead>
                            <tr>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.timing', 'Timing')}
                                </th>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.status', 'Status')}
                                </th>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.action', 'Action')}
                                </th>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.context', 'Context')}
                                </th>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.input', 'Input')}
                                </th>
                                <th scope="col" className={thClass}>
                                    {t('runs.table.result', 'Result')}
                                </th>
                            </tr>
                        </thead>
                        <tbody>
                            {runs.map((run) => {
                                const isExpanded = expanded.has(run.id);
                                const output = run.outputSummary ?? '';
                                const expandable = output.length > detailThreshold;
                                const lastCheck = run.policy?.checks?.at(-1);
                                return (
                                    <RunRowGroup key={run.id} run={run} isExpanded={isExpanded}>
                                        <td className={tdClass}>
                                            <div>{run.createdAtLabel ?? run.startedAt}</div>
                                            <div className="text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                {durationLabel(run)}
                                            </div>
                                        </td>
                                        <td className={tdClass}>
                                            <span
                                                className={
                                                    run.ok
                                                        ? 'rounded border border-emerald-300 bg-emerald-50 px-1.5 py-0.5 text-xs text-emerald-800 dark:border-emerald-700 dark:bg-emerald-950 dark:text-emerald-300'
                                                        : 'rounded border border-red-300 bg-red-50 px-1.5 py-0.5 text-xs text-red-800 dark:border-red-700 dark:bg-red-950 dark:text-red-300'
                                                }
                                            >
                                                {run.ok ? t('common.success', 'Success') : t('common.failed', 'Failed')}
                                            </span>
                                        </td>
                                        <td className={tdClass}>
                                            <div className="font-mono text-xs">{run.actionId}</div>
                                            <div className="mt-1 flex items-center gap-1 font-mono text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                <span>{run.id}</span>
                                                <button
                                                    type="button"
                                                    onClick={() => void copyExecutionID(run.id)}
                                                    title={
                                                        copiedID === run.id
                                                            ? t('runs.copiedExecutionId', 'Execution ID copied')
                                                            : t('runs.copyExecutionId', 'Copy execution ID')
                                                    }
                                                    aria-label={
                                                        copiedID === run.id
                                                            ? t('runs.copiedExecutionId', 'Execution ID copied')
                                                            : t('runs.copyExecutionId', 'Copy execution ID')
                                                    }
                                                    className="rounded px-1 text-[#706f6c] dark:text-[#A3A39F] hover:bg-black/5 dark:hover:bg-white/10"
                                                >
                                                    {copiedID === run.id ? '✓' : '⧉'}
                                                </button>
                                            </div>
                                        </td>
                                        <td className={tdClass}>
                                            <div className="font-mono text-xs">{run.caller}</div>
                                            <div className="text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                {run.connectionName ??
                                                    (run.connectionId ? `#${run.connectionId}` : '—')}
                                            </div>
                                            {run.policy ? (
                                                <div className="font-mono text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                    {t(
                                                        run.policy.allowed
                                                            ? 'runs.policyAllowed'
                                                            : 'runs.policyBlocked',
                                                        run.policy.allowed ? 'Policy allowed' : 'Policy blocked',
                                                    )}
                                                    {lastCheck
                                                        ? ` · ${t(`access.policy.sources.${lastCheck.source}`, lastCheck.source)}${lastCheck.rule ? `: ${lastCheck.rule}` : ''}`
                                                        : ''}
                                                </div>
                                            ) : null}
                                            {run.runtimeTokenId ? (
                                                <div className="font-mono text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                    {t('runs.runtimeToken', 'Token')}: #{run.runtimeTokenId}
                                                </div>
                                            ) : null}
                                        </td>
                                        <td className={`${tdClass} max-w-[18rem] break-all font-mono text-xs`}>
                                            {compactSummary(run.inputSummary)}
                                        </td>
                                        <td className={`${tdClass} max-w-[22rem] break-all font-mono text-xs`}>
                                            {run.ok ? (
                                                <div className="flex items-start gap-1">
                                                    <pre className="whitespace-pre-wrap break-all">
                                                        {compactSummary(output)}
                                                    </pre>
                                                    {expandable ? (
                                                        <button
                                                            type="button"
                                                            onClick={() => toggleResult(run.id)}
                                                            aria-expanded={isExpanded}
                                                            aria-label={t(
                                                                isExpanded
                                                                    ? 'runs.collapseResult'
                                                                    : 'runs.expandResult',
                                                                isExpanded ? 'Collapse result' : 'Expand result',
                                                            )}
                                                            title={t(
                                                                isExpanded
                                                                    ? 'runs.collapseResult'
                                                                    : 'runs.expandResult',
                                                                isExpanded ? 'Collapse result' : 'Expand result',
                                                            )}
                                                            className="rounded px-1 hover:bg-black/5 dark:hover:bg-white/10"
                                                        >
                                                            {isExpanded ? '▴' : '▾'}
                                                        </button>
                                                    ) : null}
                                                </div>
                                            ) : (
                                                <>
                                                    <div>{run.errorCode ?? '—'}</div>
                                                    {run.errorMessage ? (
                                                        <div className="mt-1 text-xs text-[#706f6c] dark:text-[#A3A39F]">
                                                            {run.errorMessage}
                                                        </div>
                                                    ) : null}
                                                </>
                                            )}
                                        </td>
                                    </RunRowGroup>
                                );
                            })}
                        </tbody>
                    </table>
                </div>
            )}

            {error ? (
                <p role="alert" className="text-sm text-red-700 dark:text-red-400">
                    {error}
                </p>
            ) : null}
            {nextCursor ? (
                <div>
                    <button
                        type="button"
                        disabled={loading}
                        onClick={() => void fetchPage(filters, nextCursor, true)}
                        className={buttonClass}
                    >
                        {loading ? '… ' : ''}
                        {t('runs.loadMore', 'Load more')}
                    </button>
                </div>
            ) : null}
        </section>
    );
}

function RunRowGroup({
    run,
    isExpanded,
    children,
}: {
    run: RunLogView;
    isExpanded: boolean;
    children: React.ReactNode;
}) {
    return (
        <>
            <tr>{children}</tr>
            {isExpanded ? (
                <tr>
                    <td
                        colSpan={6}
                        className="border-b border-black/5 bg-black/[0.02] p-3 dark:border-white/10 dark:bg-white/[0.04]"
                    >
                        <pre className="whitespace-pre-wrap break-all font-mono text-xs">
                            {prettySummary(run.outputSummary)}
                        </pre>
                    </td>
                </tr>
            ) : null}
        </>
    );
}
