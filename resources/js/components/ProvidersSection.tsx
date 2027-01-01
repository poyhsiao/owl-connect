import { Form, Link } from '@inertiajs/react';
import { useEffect, useMemo, useState } from 'react';

import CredentialInput, { type CredentialField } from '@/components/CredentialInput';

export type ProviderAuthSetup = {
    type: string;
    label?: string;
    description?: string;
    fields?: CredentialField[];
    scopes?: string[];
    optionalScopes?: string[];
};

export type ProviderAction = {
    id: string;
    name: string;
    description?: string;
    requiredScopes?: string[];
};

export type ProviderItem = {
    service: string;
    displayName: string;
    description?: string;
    categories?: string[];
    scenario?: string;
    authTypes: string[];
    auth?: ProviderAuthSetup[];
    homepageUrl?: string;
    iconUrl?: string;
    actions?: ProviderAction[];
};

export type ConsoleConnection = {
    id: number;
    provider: string;
    name: string;
    auth_type: string;
    status: string;
    revision: number;
    source?: string;
};

export type OAuthProvider = {
    service: string;
    configured: boolean;
    clientId?: string;
    missingFields?: string[];
    expectedRedirectUri?: string;
};

export type ProvidersSectionProps = {
    section: string;
    locale: string;
    translations: Record<string, string>;
    permissions: string[];
    providers?: ProviderItem[];
    connections?: ConsoleConnection[];
    oauthProviders?: OAuthProvider[];
    oauthProvider?: OAuthProvider | null;
    detail?: ProviderItem | null;
};

type StatusFilter = 'all' | 'connected' | 'no_setup' | 'not_connected' | 'oauth_needs_config';
type ViewMode = 'discover' | 'manage';
type ManagedSource = 'all' | 'built_in' | 'own_key';

type ProviderStatus = {
    connected: boolean;
    noSetupRequired: boolean;
    oauthClientRequired: boolean;
    connections: ConsoleConnection[];
};

const pageSize = 48;
const defaultConnectionName = 'default';
const connectionNamePattern = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/;
const inputClass =
    'rounded-md border border-[#1b1b18]/15 bg-transparent px-2 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:bg-black/20 dark:text-[#EDEDEC] disabled:opacity-50';
const buttonClass =
    'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:text-[#EDEDEC] disabled:opacity-50';

const scenarioOptions = [
    { id: 'ai', en: 'AI', zh: 'AI' },
    { id: 'cross-border-ecommerce', en: 'Cross-border commerce', zh: '跨境電商' },
    { id: 'investment', en: 'Investment', zh: '投資理財' },
    { id: 'communication', en: 'Communication', zh: '溝通協作' },
    { id: 'productivity', en: 'Productivity', zh: '生產力' },
    { id: 'marketing', en: 'Marketing', zh: '行銷' },
    { id: 'data-storage', en: 'Data & storage', zh: '資料與儲存' },
    { id: 'developer', en: 'Developer tools', zh: '開發工具' },
] as const;

const statusOptions: { id: StatusFilter; label: string; zh: string }[] = [
    { id: 'all', label: 'All', zh: '全部' },
    { id: 'connected', label: 'Connected', zh: '已連線' },
    { id: 'no_setup', label: 'No setup', zh: '免設定' },
    { id: 'not_connected', label: 'Not connected', zh: '未連線' },
    { id: 'oauth_needs_config', label: 'OAuth needs setup', zh: 'OAuth 待設定' },
];

function authTypesOf(provider: ProviderItem): string[] {
    return provider.auth && provider.auth.length > 0 ? provider.auth.map((auth) => auth.type) : provider.authTypes;
}

function resolveStatus(
    provider: ProviderItem,
    connections: ConsoleConnection[],
    oauthProviders: OAuthProvider[],
): ProviderStatus {
    const authTypes = authTypesOf(provider);
    const noSetupRequired = authTypes.every((type) => type === 'no_auth');
    const serviceConnections = noSetupRequired
        ? []
        : connections.filter((connection) => connection.provider === provider.service);
    const oauthConfig = oauthProviders.find((config) => config.service === provider.service);
    const oauthOnly = authTypes.includes('oauth2') && authTypes.every((type) => type === 'oauth2');

    return {
        noSetupRequired,
        connected: serviceConnections.length > 0,
        oauthClientRequired: serviceConnections.length === 0 && oauthOnly && !oauthConfig?.configured,
        connections: serviceConnections,
    };
}

function matchStatus(status: ProviderStatus, filter: StatusFilter): boolean {
    switch (filter) {
        case 'connected':
            return status.connected;
        case 'no_setup':
            return status.noSetupRequired;
        case 'not_connected':
            return !status.connected && !status.noSetupRequired;
        case 'oauth_needs_config':
            return status.oauthClientRequired;
        default:
            return true;
    }
}

function readInitialQuery(): { view: ViewMode; q: string; status: StatusFilter; category: string; scenario: string } {
    const params = new URLSearchParams(window.location.search);
    const view = params.get('view') === 'manage' ? 'manage' : 'discover';
    const status = statusOptions.some((option) => option.id === params.get('status'))
        ? (params.get('status') as StatusFilter)
        : 'all';
    return {
        view,
        q: params.get('q') ?? '',
        status,
        category: params.get('category') ?? 'all',
        scenario: params.get('scenario') ?? 'all',
    };
}

function authTypeLabel(type: string, t: (key: string, fallback: string) => string): string {
    if (type === 'api_key') return t('providers.authLabels.apiKey', 'API key');
    if (type === 'oauth2') return t('providers.authLabels.oauth', 'OAuth');
    if (type === 'custom_credential') return t('providers.authLabels.custom', 'Custom credential');
    if (type === 'no_auth') return t('providers.authLabels.noAuth', 'No auth');
    return type;
}

function StatusBadge({ status, t }: { status: ProviderStatus; t: (key: string, fallback: string) => string }) {
    if (status.connected) {
        return (
            <span className="rounded border border-emerald-600/30 bg-emerald-50 px-1.5 py-0.5 text-xs text-emerald-800 dark:bg-emerald-950 dark:text-emerald-300">
                {t('providers.configuredBadge', 'Connected')}
            </span>
        );
    }
    if (status.noSetupRequired) {
        return (
            <span className="rounded border border-black/10 px-1.5 py-0.5 text-xs text-[#706f6c]">
                {t('providers.noSetupBadge', 'No setup')}
            </span>
        );
    }
    if (status.oauthClientRequired) {
        return (
            <span className="rounded border border-amber-600/30 bg-amber-50 px-1.5 py-0.5 text-xs text-amber-800 dark:bg-amber-950 dark:text-amber-300">
                {t('providers.oauthClientRequiredBadge', 'OAuth app required')}
            </span>
        );
    }
    return (
        <span className="rounded border border-black/10 px-1.5 py-0.5 text-xs text-[#706f6c]">
            {t('providers.unconfiguredBadge', 'Not connected')}
        </span>
    );
}

export default function ProvidersSection({
    section,
    locale,
    translations,
    permissions,
    providers = [],
    connections = [],
    oauthProviders = [],
    oauthProvider = null,
    detail = null,
}: ProvidersSectionProps) {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const localeQuery = `locale=${encodeURIComponent(locale)}`;
    const emptyState = <p className="text-sm text-[#706f6c]">{t('common.empty', 'Nothing to show')}</p>;

    if (section === 'provider-detail') {
        if (!detail) {
            return (
                <section>
                    <Link href={`/console/providers?${localeQuery}`} className="text-sm underline">
                        ← {t('providers.backToProviders', 'Back to providers')}
                    </Link>
                    <p className="mt-4 text-sm text-[#706f6c]">
                        {t('providers.notFound', 'Provider not found in this workspace.')}
                    </p>
                </section>
            );
        }
        return (
            <ProviderDetail
                provider={detail}
                connections={connections}
                oauthProvider={oauthProvider}
                permissions={permissions}
                t={t}
                localeQuery={localeQuery}
                emptyState={emptyState}
            />
        );
    }

    return (
        <ProviderBrowser
            providers={providers}
            connections={connections}
            oauthProviders={oauthProviders}
            locale={locale}
            t={t}
            localeQuery={localeQuery}
            emptyState={emptyState}
        />
    );
}

type Translate = (key: string, fallback: string) => string;

function ProviderBrowser({
    providers,
    connections,
    oauthProviders,
    locale,
    t,
    localeQuery,
    emptyState,
}: {
    providers: ProviderItem[];
    connections: ConsoleConnection[];
    oauthProviders: OAuthProvider[];
    locale: string;
    t: Translate;
    localeQuery: string;
    emptyState: React.ReactNode;
}) {
    const [initial] = useState(readInitialQuery);
    const [view, setView] = useState<ViewMode>(initial.view);
    const [query, setQuery] = useState(initial.q);
    const [statusFilter, setStatusFilter] = useState<StatusFilter>(initial.status);
    const [categoryFilter, setCategoryFilter] = useState(initial.category);
    const [scenarioFilter, setScenarioFilter] = useState<string>(initial.scenario);
    const [managedSource, setManagedSource] = useState<ManagedSource>('all');
    const [limit, setLimit] = useState(pageSize);

    const statusByService = useMemo(
        () =>
            new Map(
                providers.map((provider) => [provider.service, resolveStatus(provider, connections, oauthProviders)]),
            ),
        [connections, oauthProviders, providers],
    );

    const sortedProviders = useMemo(
        () =>
            [...providers].sort((a, b) => {
                const left = statusByService.get(a.service)?.connected ?? false;
                const right = statusByService.get(b.service)?.connected ?? false;
                if (left !== right) return left ? -1 : 1;
                return a.displayName.localeCompare(b.displayName);
            }),
        [providers, statusByService],
    );

    const managedProviders = sortedProviders.filter((p) => statusByService.get(p.service)?.connected);
    const sourceManagedProviders = managedProviders.filter((provider) => {
        const list = statusByService.get(provider.service)?.connections ?? [];
        return (
            managedSource === 'all' ||
            (managedSource === 'built_in' && list.some((c) => c.source === 'saas')) ||
            (managedSource === 'own_key' && list.some((c) => c.source !== 'saas'))
        );
    });

    const baseProviders = view === 'manage' ? sourceManagedProviders : sortedProviders;
    const normalizedQuery = query.trim().toLowerCase();
    const searched = normalizedQuery
        ? baseProviders.filter((provider) =>
              [provider.displayName, provider.service, ...(provider.categories ?? []), ...provider.authTypes]
                  .join(' ')
                  .toLowerCase()
                  .includes(normalizedQuery),
          )
        : baseProviders;
    const scenarioMatched = scenarioFilter === 'all' ? searched : searched.filter((p) => p.scenario === scenarioFilter);
    const categoryMatched =
        categoryFilter === 'all'
            ? scenarioMatched
            : scenarioMatched.filter((p) => (p.categories ?? []).includes(categoryFilter));
    const visible =
        view === 'manage'
            ? categoryMatched
            : categoryMatched.filter((p) =>
                  matchStatus(
                      statusByService.get(p.service) ?? {
                          connected: false,
                          noSetupRequired: false,
                          oauthClientRequired: false,
                          connections: [],
                      },
                      statusFilter,
                  ),
              );

    const categoryCounts = useMemo(() => {
        const counts = new Map<string, number>();
        for (const provider of visible) {
            for (const category of provider.categories ?? []) {
                counts.set(category, (counts.get(category) ?? 0) + 1);
            }
        }
        return [...counts.entries()].sort((a, b) => a[0].localeCompare(b[0]));
    }, [visible]);

    const scenarioCounts = useMemo(() => {
        const counts = new Map<string, number>();
        for (const provider of sortedProviders) {
            const scenario = provider.scenario ?? 'other';
            counts.set(scenario, (counts.get(scenario) ?? 0) + 1);
        }
        return counts;
    }, [sortedProviders]);

    const statusCounts = useMemo(() => {
        const counts = new Map<StatusFilter, number>();
        for (const option of statusOptions) {
            counts.set(
                option.id,
                categoryMatched.filter((p) =>
                    matchStatus(
                        statusByService.get(p.service) ?? {
                            connected: false,
                            noSetupRequired: false,
                            oauthClientRequired: false,
                            connections: [],
                        },
                        option.id,
                    ),
                ).length,
            );
        }
        return counts;
    }, [categoryMatched, statusByService]);

    useEffect(() => {
        setLimit(pageSize);
        const params = new URLSearchParams(window.location.search);
        for (const key of ['view', 'q', 'status', 'category', 'scenario']) params.delete(key);
        if (view !== 'discover') params.set('view', view);
        if (query.trim()) params.set('q', query.trim());
        if (statusFilter !== 'all') params.set('status', statusFilter);
        if (categoryFilter !== 'all') params.set('category', categoryFilter);
        if (scenarioFilter !== 'all') params.set('scenario', scenarioFilter);
        const suffix = params.toString();
        window.history.replaceState(null, '', `${window.location.pathname}${suffix ? `?${suffix}` : ''}`);
    }, [view, query, statusFilter, categoryFilter, scenarioFilter]);

    const filtersActive =
        query.trim() !== '' || statusFilter !== 'all' || categoryFilter !== 'all' || scenarioFilter !== 'all';
    function resetFilters(): void {
        setQuery('');
        setStatusFilter('all');
        setCategoryFilter('all');
        setScenarioFilter('all');
    }
    function selectView(next: ViewMode): void {
        setView(next);
        setManagedSource('all');
        resetFilters();
    }

    const rendered = visible.slice(0, limit);
    const scenarioTitle = (id: string): string => {
        const option = scenarioOptions.find((item) => item.id === id);
        if (!option) return id;
        const key =
            id === 'cross-border-ecommerce' ? 'crossBorderEcommerce' : id === 'data-storage' ? 'dataStorage' : id;
        return t(`providers.discovery.scenarios.${key}.title`, locale === 'zh-TW' ? option.zh : option.en);
    };

    return (
        <section className="space-y-6">
            <h2 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                {t('providers.title', 'Providers')}
            </h2>

            <div className="flex flex-wrap gap-x-4 gap-y-2 border-b border-black/10 pb-3" role="tablist">
                <button
                    type="button"
                    role="tab"
                    aria-selected={view === 'discover'}
                    onClick={() => selectView('discover')}
                    className={view === 'discover' ? 'text-sm font-semibold underline' : 'text-sm'}
                >
                    {t('providers.views.discover', 'Discover')} ({sortedProviders.length})
                </button>
                <button
                    type="button"
                    role="tab"
                    aria-selected={view === 'manage'}
                    onClick={() => selectView('manage')}
                    className={view === 'manage' ? 'text-sm font-semibold underline' : 'text-sm'}
                >
                    {t('providers.views.manage', 'Manage')} ({managedProviders.length})
                </button>
            </div>

            {view === 'manage' && managedProviders.length > 0 ? (
                <div className="flex flex-wrap gap-2">
                    {(['all', 'own_key', 'built_in'] as const).map((source) => (
                        <button
                            key={source}
                            type="button"
                            aria-pressed={managedSource === source}
                            onClick={() => setManagedSource(source)}
                            className={buttonClass}
                        >
                            {source === 'all'
                                ? t('providers.managedSources.all', 'All')
                                : source === 'own_key'
                                  ? t('providers.managedSources.ownKey', 'Own key')
                                  : t('providers.managedSources.builtIn', 'Hosted')}
                        </button>
                    ))}
                </div>
            ) : null}

            {view === 'discover' && !query.trim() ? (
                <div>
                    <h3 className="mb-3 text-sm font-medium text-[#706f6c]">
                        {t('providers.discovery.browseByTask', 'Browse by task')}
                    </h3>
                    <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
                        {scenarioOptions.map((option) => (
                            <button
                                key={option.id}
                                type="button"
                                onClick={() => {
                                    setView('discover');
                                    setScenarioFilter(scenarioFilter === option.id ? 'all' : option.id);
                                }}
                                className="rounded-md border border-black/10 px-3 py-2 text-left text-sm hover:border-black/30 dark:border-white/15"
                            >
                                <span className="font-medium">{scenarioTitle(option.id)}</span>
                                <span className="ml-2 text-xs text-[#706f6c]">
                                    {scenarioCounts.get(option.id) ?? 0}
                                </span>
                            </button>
                        ))}
                    </div>
                </div>
            ) : null}

            <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <input
                        type="search"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        placeholder={t('providers.searchPlaceholder', 'Search providers')}
                        aria-label={t('providers.searchPlaceholder', 'Search providers')}
                        className={`${inputClass} w-full max-w-xs`}
                    />
                    <div className="flex flex-wrap items-center gap-2 text-xs text-[#706f6c]">
                        <span>
                            {rendered.length} / {visible.length} {t('providers.resultCountSuffix', 'providers')}
                        </span>
                        {filtersActive ? (
                            <button type="button" onClick={resetFilters} className="underline">
                                {t('providers.resetFilters', 'Reset filters')}
                            </button>
                        ) : null}
                    </div>
                </div>

                <div className="flex flex-wrap items-center gap-2">
                    {view === 'discover' ? (
                        <div
                            className="flex flex-wrap gap-1.5"
                            role="group"
                            aria-label={t('providers.statusFilterLabel', 'Status filter')}
                        >
                            {statusOptions.map((option) => (
                                <button
                                    key={option.id}
                                    type="button"
                                    aria-pressed={statusFilter === option.id}
                                    disabled={option.id !== 'all' && (statusCounts.get(option.id) ?? 0) === 0}
                                    onClick={() => setStatusFilter(option.id)}
                                    className={buttonClass}
                                >
                                    {locale === 'zh-TW' ? option.zh : option.label} ({statusCounts.get(option.id) ?? 0})
                                </button>
                            ))}
                        </div>
                    ) : null}
                    <select
                        value={categoryFilter}
                        onChange={(event) => setCategoryFilter(event.target.value)}
                        aria-label={t('providers.categoryFilterLabel', 'Category filter')}
                        className={inputClass}
                    >
                        <option value="all">{t('providers.categories.all', 'All categories')}</option>
                        {categoryCounts.map(([category, count]) => (
                            <option key={category} value={category}>
                                {category} ({count})
                            </option>
                        ))}
                    </select>
                    {scenarioFilter !== 'all' ? (
                        <button type="button" onClick={() => setScenarioFilter('all')} className={buttonClass}>
                            {scenarioTitle(scenarioFilter)} ×
                        </button>
                    ) : null}
                </div>

                {rendered.length === 0 ? (
                    <div className="space-y-2">
                        {emptyState}
                        {filtersActive ? (
                            <button type="button" onClick={resetFilters} className="text-sm underline">
                                {t('providers.resetFilters', 'Reset filters')}
                            </button>
                        ) : null}
                    </div>
                ) : (
                    <>
                        <ul className="grid gap-2 sm:grid-cols-2 lg:grid-cols-3">
                            {rendered.map((provider) => {
                                const status = statusByService.get(provider.service) ?? {
                                    connected: false,
                                    noSetupRequired: false,
                                    oauthClientRequired: false,
                                    connections: [],
                                };
                                return (
                                    <li key={provider.service}>
                                        <Link
                                            href={`/console/providers/${encodeURIComponent(provider.service)}?${localeQuery}`}
                                            className="flex items-center justify-between gap-2 rounded-md border border-black/10 px-3 py-2 hover:border-black/30 dark:border-white/15"
                                        >
                                            <span className="min-w-0">
                                                <span className="block truncate text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                                    {provider.displayName || provider.service}
                                                </span>
                                                <span className="block truncate text-xs text-[#706f6c]">
                                                    {provider.service}
                                                </span>
                                            </span>
                                            <StatusBadge status={status} t={t} />
                                        </Link>
                                    </li>
                                );
                            })}
                        </ul>
                        {rendered.length < visible.length ? (
                            <button type="button" onClick={() => setLimit((n) => n + pageSize)} className={buttonClass}>
                                {t('providers.showMore', 'Show more')} ({visible.length - rendered.length})
                            </button>
                        ) : null}
                    </>
                )}
            </div>
        </section>
    );
}

function ProviderDetail({
    provider,
    connections,
    oauthProvider,
    permissions,
    t,
    localeQuery,
    emptyState,
}: {
    provider: ProviderItem;
    connections: ConsoleConnection[];
    oauthProvider: OAuthProvider | null;
    permissions: string[];
    t: Translate;
    localeQuery: string;
    emptyState: React.ReactNode;
}) {
    const canWrite = permissions.includes('connections.write');
    const canDelete = permissions.includes('connections.delete');
    const [creating, setCreating] = useState(connections.length === 0);
    const [newName, setNewName] = useState(connections.length === 0 ? defaultConnectionName : '');
    const [selectedName, setSelectedName] = useState<string | undefined>();
    const [pendingName, setPendingName] = useState<string | undefined>();
    const selectedConnection = !creating && selectedName ? connections.find((c) => c.name === selectedName) : undefined;
    const authSetups = provider.auth ?? [];
    const [selectedAuthType, setSelectedAuthType] = useState<string>(() =>
        getInitialAuthType(provider, selectedConnection),
    );
    const auth = authSetups.find((setup) => setup.type === selectedAuthType) ?? authSetups[0];
    const [values, setValues] = useState<Record<string, string>>({});
    const detailPath = `/console/providers/${encodeURIComponent(provider.service)}?${localeQuery}`;

    useEffect(() => {
        setSelectedAuthType(getInitialAuthType(provider, selectedConnection));
        setValues({});
    }, [provider.service, selectedConnection?.auth_type, selectedConnection?.id]);

    useEffect(() => {
        if (!creating || !pendingName) return;
        const created = connections.find((connection) => connection.name === pendingName);
        if (created) {
            setSelectedName(created.name);
            setCreating(false);
            setNewName('');
            setPendingName(undefined);
            setValues({});
        }
    }, [connections, creating, pendingName]);

    const duplicateName = creating && connections.some((c) => c.name === newName.trim());
    const invalidName = creating && newName.trim() !== '' && !connectionNamePattern.test(newName.trim());
    const nameError = creating
        ? !newName.trim()
            ? t('providers.connectionNameErrors.required', 'Connection name is required.')
            : invalidName
              ? t('providers.connectionNameErrors.invalid', 'Use letters, digits, underscores or hyphens (max 64).')
              : duplicateName
                ? t('providers.connectionNameErrors.duplicate', 'A connection with this name already exists.')
                : undefined
        : undefined;
    const fields = auth?.type === 'oauth2' ? [] : (auth?.fields ?? []);
    const missingFields = fields.some((field) => field.required && !values[field.key]?.trim());
    const oauthConfigured = oauthProvider?.configured ?? false;
    const noAuth = auth?.type === 'no_auth';
    const oauth = auth?.type === 'oauth2';
    const canSubmit = canWrite && !nameError && (oauth ? oauthConfigured : !missingFields);

    const status = resolveStatus(provider, connections, oauthProvider ? [oauthProvider] : []);
    const authLabels = [...new Set(authTypesOf(provider))].map((type) => {
        const setup = authSetups.find((item) => item.type === type);
        return setup?.label && setup.type === 'custom_credential' ? setup.label : authTypeLabel(type, t);
    });
    const scopes = [...new Set((provider.actions ?? []).flatMap((action) => action.requiredScopes ?? []))];

    function credentialsJSON(): string {
        const payload: Record<string, string> = {};
        for (const [key, value] of Object.entries(values)) {
            if (value.trim() !== '') payload[key] = value;
        }
        return JSON.stringify(payload);
    }

    return (
        <section className="space-y-6">
            <div className="flex flex-wrap items-start justify-between gap-4">
                <div>
                    <Link href={`/console/providers?${localeQuery}`} className="text-sm underline">
                        ← {t('providers.backToProviders', 'Back to providers')}
                    </Link>
                    <h2 className="mt-3 flex flex-wrap items-center gap-2 text-xl font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                        {provider.displayName || provider.service}
                        <StatusBadge status={status} t={t} />
                    </h2>
                    <p className="mt-1 text-xs text-[#706f6c]">{provider.service}</p>
                    {provider.description ? (
                        <p className="mt-2 text-sm text-[#706f6c]">{provider.description}</p>
                    ) : null}
                    <div className="mt-2 flex flex-wrap gap-2 text-xs text-[#706f6c]">
                        {authLabels.map((label) => (
                            <span key={label} className="rounded border border-black/10 px-2 py-0.5">
                                {label}
                            </span>
                        ))}
                        {(provider.categories ?? []).map((category) => (
                            <span key={category} className="rounded border border-black/10 px-2 py-0.5">
                                {category}
                            </span>
                        ))}
                    </div>
                </div>
                {provider.homepageUrl ? (
                    <a href={provider.homepageUrl} target="_blank" rel="noreferrer" className="text-sm underline">
                        {t('providers.providerHomepage', 'Provider homepage')} ↗
                    </a>
                ) : null}
            </div>

            <div className="rounded-md border border-black/10 p-4 dark:border-white/15">
                <h3 className="text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                    {t('providers.connection', 'Connection')}
                </h3>
                <p className="mt-1 text-xs text-[#706f6c]">
                    {noAuth
                        ? t('providers.connectionDescriptions.noSetup', 'No setup required for this provider.')
                        : selectedConnection
                          ? t('providers.connectionDescriptions.connected', 'Update or disconnect this connection.')
                          : t('providers.connectionDescriptions.notConnected', 'Connect to use this provider.')}
                </p>

                {connections.length > 0 ? (
                    <ul
                        className="mt-3 divide-y divide-black/5 border-y border-black/5"
                        aria-label={t('providers.savedConnections', 'Saved connections')}
                    >
                        {connections.map((connection) => {
                            const selected = !creating && selectedName === connection.name;
                            return (
                                <li
                                    key={connection.id}
                                    className="flex flex-wrap items-center justify-between gap-2 py-2"
                                >
                                    <div>
                                        <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                            {connection.name}{' '}
                                            <span className="font-normal text-[#706f6c]">
                                                {authTypeLabel(connection.auth_type, t)} · {connection.status}
                                            </span>
                                        </p>
                                    </div>
                                    <button
                                        type="button"
                                        disabled={selected || !canWrite}
                                        aria-pressed={selected}
                                        onClick={() => {
                                            setSelectedName(connection.name);
                                            setCreating(false);
                                            setNewName('');
                                        }}
                                        className={buttonClass}
                                    >
                                        {selected
                                            ? t('providers.buttons.selected', 'Selected')
                                            : t('providers.buttons.manageConnection', 'Manage connection')}
                                    </button>
                                </li>
                            );
                        })}
                    </ul>
                ) : null}

                {creating ? (
                    <div className="mt-3 space-y-1">
                        <label className="block text-sm font-medium" htmlFor="provider-connection-name">
                            {t('providers.connectionName', 'Connection name')}
                        </label>
                        <div className="flex flex-wrap gap-2">
                            <input
                                id="provider-connection-name"
                                value={newName}
                                maxLength={64}
                                disabled={!canWrite}
                                onChange={(event) => setNewName(event.target.value)}
                                aria-invalid={Boolean(nameError)}
                                className={inputClass}
                                placeholder={t('providers.connectionNamePlaceholder', 'default')}
                            />
                            {connections.length > 0 ? (
                                <button
                                    type="button"
                                    onClick={() => {
                                        setCreating(false);
                                        setNewName('');
                                        setPendingName(undefined);
                                    }}
                                    className={buttonClass}
                                >
                                    {t('providers.buttons.cancel', 'Cancel')}
                                </button>
                            ) : null}
                        </div>
                        <small className={nameError ? 'block text-xs text-red-700' : 'block text-xs text-[#706f6c]'}>
                            {nameError ??
                                t('providers.connectionNameDescription', 'Letters, digits, underscores or hyphens.')}
                        </small>
                    </div>
                ) : (
                    <div className="mt-3 flex flex-wrap gap-2">
                        {canWrite ? (
                            <button
                                type="button"
                                onClick={() => {
                                    setSelectedName(undefined);
                                    setCreating(true);
                                    setNewName('');
                                    setPendingName(undefined);
                                    setValues({});
                                    setSelectedAuthType(getInitialAuthType(provider, undefined));
                                }}
                                className={buttonClass}
                            >
                                + {t('providers.buttons.addConnection', 'Add connection')}
                            </button>
                        ) : null}
                        <button
                            type="button"
                            onClick={() => {
                                setSelectedName(undefined);
                                setPendingName(undefined);
                                setValues({});
                            }}
                            className={buttonClass}
                        >
                            {t('providers.buttons.clearSelection', 'Clear selection')}
                        </button>
                    </div>
                )}

                {authSetups.length > 1 && selectedConnection === undefined ? (
                    <div
                        className="mt-4 flex flex-wrap gap-1.5"
                        role="group"
                        aria-label={t('providers.connectionMethod', 'Authentication method')}
                    >
                        {authSetups.map((setup) => (
                            <button
                                key={setup.type}
                                type="button"
                                aria-pressed={auth?.type === setup.type}
                                disabled={!canWrite}
                                onClick={() => {
                                    setSelectedAuthType(setup.type);
                                    setValues({});
                                }}
                                className={buttonClass}
                            >
                                {setup.type === 'custom_credential' && setup.label
                                    ? setup.label
                                    : authTypeLabel(setup.type, t)}
                            </button>
                        ))}
                    </div>
                ) : null}

                {oauth && !oauthConfigured ? (
                    <p className="mt-3 text-sm text-amber-700">
                        {t(
                            'providers.connectionMessages.configureOAuthFirst',
                            'Configure this provider’s OAuth app before connecting.',
                        )}{' '}
                        {permissions.includes('oauth_apps.write') ? (
                            <Link href={`/console/oauth-apps?${localeQuery}`} className="underline">
                                {t('providers.buttons.configureOAuthClient', 'Configure OAuth app')}
                            </Link>
                        ) : null}
                    </p>
                ) : null}
                {auth?.description ? <p className="mt-2 text-xs text-[#706f6c]">{auth.description}</p> : null}

                {creating || selectedConnection ? (
                    <Form
                        key={`${selectedAuthType}:${creating ? 'new' : selectedConnection?.id}`}
                        method="post"
                        action={
                            !creating && selectedConnection && !oauth
                                ? `/console/connections/${selectedConnection.id}/credential`
                                : '/console/connections/requests'
                        }
                        onSubmit={() => setPendingName(creating ? newName.trim() : undefined)}
                        className="mt-4 space-y-3"
                    >
                        {({ errors, processing }) => (
                            <>
                                {Object.keys(errors).length > 0 ? (
                                    <ul role="alert" className="text-sm text-red-700">
                                        {Object.entries(errors).map(([field, message]) => (
                                            <li key={field}>
                                                {field}: {typeof message === 'string' ? message : 'Invalid value'}
                                            </li>
                                        ))}
                                    </ul>
                                ) : null}
                                <input type="hidden" name="provider" value={provider.service} />
                                <input
                                    type="hidden"
                                    name="name"
                                    value={creating ? newName.trim() : (selectedConnection?.name ?? '')}
                                />
                                <input type="hidden" name="auth_type" value={selectedAuthType} />
                                <input type="hidden" name="return_uri" value={detailPath} />
                                {!creating && selectedConnection && !oauth ? (
                                    <>
                                        <input type="hidden" name="revision" value={selectedConnection.revision} />
                                        <input type="hidden" name="credentials" value={credentialsJSON()} />
                                    </>
                                ) : null}
                                {noAuth ? (
                                    <p className="rounded bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                                        {t('providers.connectionMessages.noAuth', 'No credential is needed.')}
                                    </p>
                                ) : null}
                                {oauth ? (
                                    <p className="text-xs text-[#706f6c]">
                                        {oauthProvider?.expectedRedirectUri
                                            ? `${t('oauthApps.callbackUrl', 'Callback URL')}: ${oauthProvider.expectedRedirectUri}`
                                            : t(
                                                  'providers.connectionMessages.connectOAuth',
                                                  'You will be redirected to the provider to authorize access.',
                                              )}
                                    </p>
                                ) : null}
                                {fields.map((field) => (
                                    <CredentialInput
                                        key={field.key}
                                        field={field}
                                        name={
                                            !creating && selectedConnection && !oauth
                                                ? `field[${field.key}]`
                                                : `values[${field.key}]`
                                        }
                                        value={values[field.key] ?? ''}
                                        onChange={(value) =>
                                            setValues((current) => ({ ...current, [field.key]: value }))
                                        }
                                    />
                                ))}
                                {!creating && selectedConnection && !oauth && fields.length > 0 ? (
                                    <p className="text-xs text-[#706f6c]">
                                        {t(
                                            'providers.connectionDescriptions.updateCredentials',
                                            'Enter all credential fields again to rotate the stored secret.',
                                        )}
                                    </p>
                                ) : null}
                                {canWrite && !noAuth ? (
                                    <div className="flex flex-wrap gap-2">
                                        <button
                                            type="submit"
                                            disabled={processing || !canSubmit}
                                            className={buttonClass}
                                        >
                                            {oauth
                                                ? t('providers.buttons.connectProvider', 'Connect')
                                                : t('providers.buttons.saveConnection', 'Save connection')}
                                        </button>
                                    </div>
                                ) : null}
                            </>
                        )}
                    </Form>
                ) : (
                    emptyState
                )}

                {!creating && selectedConnection && canDelete ? (
                    <Form
                        method="post"
                        action={`/console/connections/${selectedConnection.id}/retire`}
                        className="mt-3"
                    >
                        <button type="submit" className={buttonClass}>
                            {t('providers.buttons.disconnect', 'Disconnect')}
                        </button>
                    </Form>
                ) : null}
            </div>

            <div className="rounded-md border border-black/10 p-4 dark:border-white/15">
                <h3 className="text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                    {t('providers.scopes', 'Scopes')}
                </h3>
                {scopes.length > 0 ? (
                    <p className="mt-2 text-xs text-[#706f6c]">{scopes.join(', ')}</p>
                ) : (
                    <p className="mt-2 text-xs text-[#706f6c]">{t('providers.noScopes', 'No scopes declared.')}</p>
                )}
            </div>

            <div className="rounded-md border border-black/10 p-4 dark:border-white/15">
                <h3 className="text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                    {t('providers.actions', 'Actions')} ({provider.actions?.length ?? 0})
                </h3>
                {provider.actions && provider.actions.length > 0 ? (
                    <ul className="mt-2 divide-y divide-black/5">
                        {provider.actions.map((action) => (
                            <li key={action.id} className="py-2 text-sm">
                                <span className="font-medium">{action.name}</span>{' '}
                                <code className="text-xs text-[#706f6c]">{action.id}</code>
                                {action.description ? (
                                    <span className="block text-xs text-[#706f6c]">{action.description}</span>
                                ) : null}
                            </li>
                        ))}
                    </ul>
                ) : (
                    <p className="mt-2 text-xs text-[#706f6c]">{t('providers.noActions', 'No actions.')}</p>
                )}
            </div>
        </section>
    );
}

function getInitialAuthType(provider: ProviderItem, connection: ConsoleConnection | undefined): string {
    const setups = provider.auth ?? [];
    const matched = setups.find((setup) => setup.type === connection?.auth_type);
    return (
        (matched ?? setups.find((setup) => setup.type === 'api_key') ?? setups[0])?.type ??
        provider.authTypes[0] ??
        'api_key'
    );
}
