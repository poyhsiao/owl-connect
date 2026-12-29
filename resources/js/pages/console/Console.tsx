import { Form, Head, Link, usePage } from '@inertiajs/react';
import { useEffect, useState } from 'react';

type ConsoleProps = {
    section: string;
    locale: string;
    translations: Record<string, string>;
    workspace: {
        id: number;
        name: string;
        slug: string;
        timezone: string;
        settings: string | null;
    } | null;
    workspaces: { id: number; name: string; slug: string }[];
    permissions: string[];
    isSuperAdmin?: boolean;
    data: Record<string, any>;
};

type Counts = {
    connections: number;
    runs: number;
    members: number;
    providers: number;
    actions: number;
};

type Provider = {
    service: string;
    displayName: string;
    description?: string;
    authTypes: string[];
    actions: { id: number | string; name: string; description?: string }[];
};

type OAuthClientConfigField = {
    key: string;
    label: string;
    inputType: string;
    required: boolean;
    secret: boolean;
    placeholder?: string;
    description?: string;
    location?: string;
    defaultValue?: string;
};

type OAuth2AuthDefinition = {
    authorizationUrl: string;
    tokenUrl: string;
    scopes: string[];
    optionalScopes?: string[];
    tokenEndpointAuthMethod: string;
    clientConfigFields?: OAuthClientConfigField[];
    clientSetup?: { docsUrl?: string; steps: string[] };
};

type OAuthProvider = {
    service: string;
    displayName: string;
    description?: string;
    configured: boolean;
    appId?: number;
    clientId?: string;
    secretConfigured: boolean;
    missingFields: string[];
    expectedRedirectUri: string;
    redirectUri?: string;
    requestedScopes?: string[];
    effectiveScopes: string[];
    extra?: Record<string, string>;
    auth: OAuth2AuthDefinition;
};

type ManagedProject = {
    id: number;
    managed_project_id: string;
    project_id: string;
    base_url: string;
    cleanup_paused: number;
};

type OAuthSource = {
    service: string;
    managed_project_id: string;
    provider_config_id: string;
};

type InstanceIdentity = {
    id: number;
    instance_id: string;
};

type ActionItem = {
    id: number;
    service: string;
    name: string;
    description?: string;
    operationType?: string;
    requiredScopes?: string[];
};

type Run = {
    id: number;
    provider: string;
    action: string;
    kind: string;
    caller: string;
    status: string;
    createdAtLabel: string;
    durationMs?: number;
    errorMessage?: string;
};

type Member = {
    id: number;
    userID: number;
    roleID: number;
    email: string;
    name: string;
    roleName: string;
    permissions: string[];
};

type Role = {
    id: number;
    name: string;
    description?: string;
    isTemplate: boolean;
    permissions: string[];
};

type Permission = {
    id: number;
    key: string;
    label?: string;
};

type RuntimePolicy = {
    allowedActions: string[];
    blockedActions: string[];
    allowedProxies: string[];
    blockedProxies: string[];
    allowedTriggers: string[];
    blockedTriggers: string[];
    blockedConnections: string[];
};

type RuntimeTokenScope = {
    id: number;
    name: string;
    tokenPrefix: string;
    revoked: boolean;
    allowedActions: string[];
    allowedProxies: string[];
    allowedTriggers: string[];
    allowedConnections: string[];
};

type ResourceFile = {
    id: number;
    path: string;
    filename: string;
    mime?: string;
    size: number;
    status: string;
};

const inputClass = 'rounded-md border border-[#1b1b18]/15 px-2 py-1.5 text-sm disabled:opacity-50';
const buttonClass = 'rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50';
const thClass = 'border-b border-black/10 px-2 py-2 text-left font-medium';
const tdClass = 'border-b border-black/5 px-2 py-2 align-top';

export default function Console({
    section,
    locale,
    translations,
    workspace,
    workspaces,
    permissions,
    isSuperAdmin = false,
    data,
}: ConsoleProps) {
    const page = usePage();
    const status = (page.props as { status?: string }).status;
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;

    const [timezone, setTimezone] = useState<string>(workspace?.timezone ?? '');
    const [localeValue, setLocaleValue] = useState<string>(locale);
    const [suggestedTimezone, setSuggestedTimezone] = useState<string>('');
    const [suggestedLocale, setSuggestedLocale] = useState<string>('');

    useEffect(() => {
        setSuggestedTimezone(Intl.DateTimeFormat().resolvedOptions().timeZone ?? '');
        setSuggestedLocale(navigator.language ?? '');
    }, []);

    const canManageMembers = permissions.includes('members.manage');
    const canManageRoles = permissions.includes('roles.manage');
    const emptyState = <p className="text-sm text-[#706f6c]">{t('common.empty', 'Nothing to show')}</p>;

    const sections = [
        { key: 'overview', label: t('nav.overview', 'Overview') },
        { key: 'providers', label: t('nav.providers', 'Providers') },
        { key: 'oauth-apps', label: t('nav.oauthApps', 'OAuth apps') },
        { key: 'actions', label: t('nav.actions', 'Actions') },
        { key: 'runs', label: t('nav.runs', 'Runs') },
        { key: 'access', label: t('nav.access', 'Access') },
        { key: 'resources', label: t('nav.resources', 'Resources') },
        { key: 'settings', label: t('nav.settings', 'Settings') },
        ...(isSuperAdmin ? [{ key: 'deployment', label: t('nav.deployment', 'Deployment') }] : []),
    ];
    const current = sections.find((item) => item.key === section);

    function renderSection() {
        switch (section) {
            case 'overview': {
                const counts = data.counts as Counts | undefined;
                const cards = [
                    { label: 'Connections', value: counts?.connections },
                    { label: 'Runs', value: counts?.runs },
                    { label: 'Members', value: counts?.members },
                    { label: 'Providers', value: counts?.providers },
                    { label: 'Actions', value: counts?.actions },
                ];
                return (
                    <section>
                        <h2 className="mb-3 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('overview.title', 'Overview')}
                        </h2>
                        <dl className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                            {cards.map((card) => (
                                <div key={card.label} className="rounded-md border border-black/10 px-4 py-3">
                                    <dt className="text-xs text-[#706f6c]">{card.label}</dt>
                                    <dd className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                        {card.value ?? '—'}
                                    </dd>
                                </div>
                            ))}
                        </dl>
                    </section>
                );
            }
            case 'providers': {
                const providers = (data.providers ?? []) as Provider[];
                return (
                    <section>
                        <h2 className="mb-3 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('providers.title', 'Providers')}
                        </h2>
                        {providers.length === 0 ? (
                            emptyState
                        ) : (
                            <ul className="divide-y divide-black/5">
                                {providers.map((provider) => (
                                    <li key={provider.service} className="py-3">
                                        <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                            {provider.displayName}{' '}
                                            <span className="font-normal text-[#706f6c]">{provider.service}</span>
                                        </p>
                                        {provider.description ? (
                                            <p className="mt-1 text-sm text-[#706f6c]">{provider.description}</p>
                                        ) : null}
                                        <p className="mt-1 text-xs text-[#706f6c]">
                                            Auth types: {provider.authTypes.join(', ') || '—'}
                                        </p>
                                        <ul className="mt-2 flex flex-wrap gap-2">
                                            {provider.actions.map((action) => (
                                                <li
                                                    key={action.id}
                                                    className="rounded border border-black/10 px-2 py-1 text-xs"
                                                >
                                                    {action.name}
                                                </li>
                                            ))}
                                        </ul>
                                    </li>
                                ))}
                            </ul>
                        )}
                    </section>
                );
            }
            case 'oauth-apps': {
                const providers = (data.oauthProviders ?? []) as OAuthProvider[];
                const canManageOAuthApps = permissions.includes('oauth_apps.write');
                const pageErrors = (page.props as { errors?: Record<string, string> }).errors;
                return (
                    <section>
                        <h2 className="mb-3 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('oauthApps.title', 'OAuth apps')}
                        </h2>
                        {pageErrors && Object.keys(pageErrors).length > 0 ? (
                            <ul role="alert" className="mb-3 text-sm text-red-700">
                                {Object.entries(pageErrors).map(([field, message]) => (
                                    <li key={field}>
                                        {field}: {message}
                                    </li>
                                ))}
                            </ul>
                        ) : null}
                        {providers.length === 0 ? (
                            emptyState
                        ) : (
                            <ul className="divide-y divide-black/5">
                                {providers.map((provider) => {
                                    const auth = provider.auth;
                                    const scopes = Array.from(
                                        new Set([...(auth.scopes ?? []), ...(auth.optionalScopes ?? [])]),
                                    );
                                    const selectedScopes =
                                        provider.requestedScopes && provider.requestedScopes.length > 0
                                            ? provider.requestedScopes
                                            : (auth.scopes ?? []);
                                    return (
                                        <li key={provider.service} className="py-4">
                                            <div className="flex flex-wrap items-start justify-between gap-2">
                                                <div>
                                                    <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                                        {provider.displayName}{' '}
                                                        <span className="font-normal text-[#706f6c]">
                                                            {provider.service}
                                                        </span>
                                                    </p>
                                                    <p className="mt-1 text-xs text-[#706f6c]">
                                                        {provider.configured
                                                            ? t('oauthApps.configured', 'Configured')
                                                            : t('oauthApps.notConfigured', 'Not configured')}
                                                        {provider.configured && provider.clientId ? (
                                                            <>
                                                                {' · '}
                                                                <code>{provider.clientId}</code>
                                                            </>
                                                        ) : null}
                                                        {provider.secretConfigured
                                                            ? t('oauthApps.secretStored', ' · secret stored')
                                                            : ''}
                                                    </p>
                                                    {provider.missingFields.length > 0 ? (
                                                        <p className="mt-1 text-xs text-amber-700">
                                                            {t('oauthApps.missingFields', 'Missing fields')}:{' '}
                                                            {provider.missingFields.join(', ')}
                                                        </p>
                                                    ) : null}
                                                    <p className="mt-1 text-xs text-[#706f6c]">
                                                        {t('oauthApps.callbackUrl', 'Callback URL')}:{' '}
                                                        <code>{provider.expectedRedirectUri}</code>
                                                    </p>
                                                </div>
                                                {provider.configured && provider.appId ? (
                                                    <Form
                                                        method="post"
                                                        action={`/console/oauth-apps/${provider.appId}/delete`}
                                                    >
                                                        {({ processing }) => (
                                                            <button
                                                                type="submit"
                                                                disabled={processing || !canManageOAuthApps}
                                                                className={buttonClass}
                                                            >
                                                                {t('oauthApps.delete', 'Delete')}
                                                            </button>
                                                        )}
                                                    </Form>
                                                ) : null}
                                            </div>
                                            {auth.clientSetup ? (
                                                <div className="mt-2 text-xs text-[#706f6c]">
                                                    <ol className="ml-4 list-decimal space-y-1">
                                                        {auth.clientSetup.steps.map((step) => (
                                                            <li key={step}>{step}</li>
                                                        ))}
                                                    </ol>
                                                    {auth.clientSetup.docsUrl ? (
                                                        <a
                                                            className="underline"
                                                            href={auth.clientSetup.docsUrl}
                                                            target="_blank"
                                                            rel="noreferrer noopener"
                                                        >
                                                            Setup guide
                                                        </a>
                                                    ) : null}
                                                </div>
                                            ) : null}
                                            <Form method="post" action="/console/oauth-apps" className="mt-3">
                                                {({ processing }) => (
                                                    <fieldset
                                                        disabled={!canManageOAuthApps}
                                                        className="grid gap-3 sm:grid-cols-2"
                                                    >
                                                        <input type="hidden" name="provider" value={provider.service} />
                                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                                            {t('oauthApps.clientId', 'Client ID')}
                                                            <input
                                                                name="client_id"
                                                                defaultValue={provider.clientId ?? ''}
                                                                required
                                                                className={inputClass}
                                                            />
                                                        </label>
                                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                                            {t('oauthApps.clientSecret', 'Client secret')}
                                                            <input
                                                                name="client_secret"
                                                                type="password"
                                                                required={
                                                                    !provider.configured ||
                                                                    provider.missingFields.includes('clientSecret')
                                                                }
                                                                placeholder={
                                                                    provider.secretConfigured
                                                                        ? t(
                                                                              'oauthApps.secretPlaceholder',
                                                                              'Stored; leave blank to keep',
                                                                          )
                                                                        : ''
                                                                }
                                                                className={inputClass}
                                                            />
                                                        </label>
                                                        {scopes.length > 0 ? (
                                                            <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                                                {t('oauthApps.requestedScopes', 'Requested scopes')}
                                                                <select
                                                                    name="requested_scopes[]"
                                                                    multiple
                                                                    defaultValue={selectedScopes}
                                                                    size={Math.min(6, scopes.length)}
                                                                    className={inputClass}
                                                                >
                                                                    {scopes.map((scope) => (
                                                                        <option key={scope} value={scope}>
                                                                            {scope}
                                                                        </option>
                                                                    ))}
                                                                </select>
                                                            </label>
                                                        ) : null}
                                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                                            {t('oauthApps.redirectUri', 'Redirect URI override')}
                                                            <input
                                                                name="redirect_uri"
                                                                defaultValue={provider.redirectUri ?? ''}
                                                                placeholder={provider.expectedRedirectUri}
                                                                className={inputClass}
                                                            />
                                                        </label>
                                                        {(auth.clientConfigFields ?? []).map((field) => (
                                                            <label
                                                                key={field.key}
                                                                className="flex flex-col gap-1 text-sm text-[#706f6c]"
                                                            >
                                                                {field.label}
                                                                <input
                                                                    name={`extra[${field.key}]`}
                                                                    type={
                                                                        field.secret || field.inputType === 'password'
                                                                            ? 'password'
                                                                            : 'text'
                                                                    }
                                                                    defaultValue={
                                                                        field.secret
                                                                            ? ''
                                                                            : (provider.extra?.[field.key] ??
                                                                              field.defaultValue ??
                                                                              '')
                                                                    }
                                                                    required={
                                                                        field.required &&
                                                                        provider.missingFields.includes(field.key)
                                                                    }
                                                                    placeholder={
                                                                        field.secret && provider.configured
                                                                            ? t(
                                                                                  'oauthApps.secretPlaceholder',
                                                                                  'Stored; leave blank to keep',
                                                                              )
                                                                            : (field.placeholder ?? '')
                                                                    }
                                                                    className={inputClass}
                                                                />
                                                                {field.description ? (
                                                                    <span className="text-xs text-[#706f6c]">
                                                                        {field.description}
                                                                    </span>
                                                                ) : null}
                                                            </label>
                                                        ))}
                                                        <div className="sm:col-span-2">
                                                            <button
                                                                type="submit"
                                                                disabled={processing || !canManageOAuthApps}
                                                                className={buttonClass}
                                                            >
                                                                {t('common.save', 'Save')}
                                                            </button>
                                                        </div>
                                                    </fieldset>
                                                )}
                                            </Form>
                                            {!canManageOAuthApps ? (
                                                <p className="mt-1 text-xs text-[#706f6c]">
                                                    Requires oauth_apps.write.
                                                </p>
                                            ) : null}
                                        </li>
                                    );
                                })}
                            </ul>
                        )}
                    </section>
                );
            }
            case 'actions': {
                const actions = (data.actions ?? []) as ActionItem[];
                return (
                    <section>
                        <h2 className="mb-3 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('actions.title', 'Actions')}
                        </h2>
                        {actions.length === 0 ? (
                            emptyState
                        ) : (
                            <div className="overflow-x-auto">
                                <table className="w-full text-sm">
                                    <thead>
                                        <tr>
                                            <th scope="col" className={thClass}>
                                                Service
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Name
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Description
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Operation
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Required scopes
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {actions.map((action) => (
                                            <tr key={action.id}>
                                                <td className={tdClass}>{action.service}</td>
                                                <td className={tdClass}>{action.name}</td>
                                                <td className={tdClass}>{action.description ?? '—'}</td>
                                                <td className={tdClass}>{action.operationType ?? '—'}</td>
                                                <td className={tdClass}>{action.requiredScopes?.join(', ') || '—'}</td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                    </section>
                );
            }
            case 'runs': {
                const runs = (data.runs ?? []) as Run[];
                return (
                    <section>
                        <h2 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('runs.title', 'Runs')}
                        </h2>
                        <p className="mb-3 text-xs text-[#706f6c]">
                            Times are shown in the workspace timezone ({workspace?.timezone ?? '—'}).
                        </p>
                        {runs.length === 0 ? (
                            emptyState
                        ) : (
                            <div className="overflow-x-auto">
                                <table className="w-full text-sm">
                                    <thead>
                                        <tr>
                                            <th scope="col" className={thClass}>
                                                Created
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Provider
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Action
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Kind
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Caller
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Status
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Duration (ms)
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Error
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {runs.map((run) => (
                                            <tr key={run.id}>
                                                <td className={tdClass}>{run.createdAtLabel}</td>
                                                <td className={tdClass}>{run.provider}</td>
                                                <td className={tdClass}>{run.action}</td>
                                                <td className={tdClass}>{run.kind}</td>
                                                <td className={tdClass}>{run.caller}</td>
                                                <td className={tdClass}>{run.status}</td>
                                                <td className={tdClass}>{run.durationMs ?? '—'}</td>
                                                <td className={tdClass}>{run.errorMessage ?? '—'}</td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                    </section>
                );
            }
            case 'access': {
                const members = (data.members ?? []) as Member[];
                const roles = (data.roles ?? []) as Role[];
                const allPermissions = (data.allPermissions ?? []) as Permission[];
                const runtimePolicy = data.runtimePolicy as RuntimePolicy | undefined;
                const runtimeTokens = (data.runtimeTokens ?? []) as RuntimeTokenScope[];
                return (
                    <section className="space-y-6">
                        <h2 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('access.title', 'Access')}
                        </h2>

                        <div>
                            <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                {t('members.title', 'Members')}
                            </h3>
                            {members.length === 0 ? (
                                emptyState
                            ) : (
                                <div className="overflow-x-auto">
                                    <table className="w-full text-sm">
                                        <thead>
                                            <tr>
                                                <th scope="col" className={thClass}>
                                                    Name
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('member.email', 'Email')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('member.role', 'Role')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    Permissions
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    Change role
                                                </th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {members.map((member) => (
                                                <tr key={member.id}>
                                                    <td className={tdClass}>{member.name}</td>
                                                    <td className={tdClass}>{member.email}</td>
                                                    <td className={tdClass}>{member.roleName}</td>
                                                    <td className={tdClass}>{member.permissions.join(', ') || '—'}</td>
                                                    <td className={tdClass}>
                                                        <Form
                                                            method="post"
                                                            action={`/console/members/${member.id}/role`}
                                                        >
                                                            {({ processing }) => (
                                                                <div className="flex items-center gap-2">
                                                                    <select
                                                                        name="role_id"
                                                                        defaultValue={member.roleID}
                                                                        disabled={!canManageMembers}
                                                                        className={inputClass}
                                                                    >
                                                                        {roles.map((role) => (
                                                                            <option key={role.id} value={role.id}>
                                                                                {role.name}
                                                                            </option>
                                                                        ))}
                                                                    </select>
                                                                    <button
                                                                        type="submit"
                                                                        disabled={processing || !canManageMembers}
                                                                        className={buttonClass}
                                                                    >
                                                                        {t('common.save', 'Save')}
                                                                    </button>
                                                                </div>
                                                            )}
                                                        </Form>
                                                    </td>
                                                </tr>
                                            ))}
                                        </tbody>
                                    </table>
                                </div>
                            )}
                            <Form method="post" action="/console/members" className="mt-3">
                                {({ processing }) => (
                                    <fieldset disabled={!canManageMembers} className="flex flex-wrap items-end gap-3">
                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                            {t('member.email', 'Email')}
                                            <input name="email" type="email" required className={inputClass} />
                                        </label>
                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                            {t('member.role', 'Role')}
                                            <select name="role_id" className={inputClass}>
                                                {roles.map((role) => (
                                                    <option key={role.id} value={role.id}>
                                                        {role.name}
                                                    </option>
                                                ))}
                                            </select>
                                        </label>
                                        <button
                                            type="submit"
                                            disabled={processing || !canManageMembers}
                                            className={buttonClass}
                                        >
                                            {t('common.create', 'Create')}
                                        </button>
                                    </fieldset>
                                )}
                            </Form>
                            {!canManageMembers ? (
                                <p className="mt-1 text-xs text-[#706f6c]">Requires members.manage.</p>
                            ) : null}
                        </div>

                        <div>
                            <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                {t('roles.title', 'Roles')}
                            </h3>
                            {roles.length === 0 ? (
                                emptyState
                            ) : (
                                <ul className="divide-y divide-black/5">
                                    {roles.map((role) => (
                                        <li key={role.id} className="py-3">
                                            <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                                {role.name}
                                                {role.isTemplate ? ' (template)' : ''}
                                            </p>
                                            {role.description ? (
                                                <p className="mt-1 text-sm text-[#706f6c]">{role.description}</p>
                                            ) : null}
                                            <p className="mt-1 text-xs text-[#706f6c]">
                                                {t('role.permissions', 'Permissions')}:{' '}
                                                {role.permissions.join(', ') || '—'}
                                            </p>
                                            <Form method="post" action={`/console/roles/${role.id}/permissions`}>
                                                {({ processing }) => (
                                                    <fieldset disabled={!canManageRoles} className="mt-2">
                                                        <div className="flex flex-wrap gap-3">
                                                            {allPermissions.map((permission) => (
                                                                <label
                                                                    key={permission.id}
                                                                    className="flex items-center gap-1 text-xs text-[#706f6c]"
                                                                >
                                                                    <input
                                                                        type="checkbox"
                                                                        name="permissions[]"
                                                                        value={permission.key}
                                                                        defaultChecked={role.permissions.includes(
                                                                            permission.key,
                                                                        )}
                                                                    />
                                                                    {permission.label ?? permission.key}
                                                                </label>
                                                            ))}
                                                        </div>
                                                        <button
                                                            type="submit"
                                                            disabled={processing || !canManageRoles}
                                                            className={buttonClass + ' mt-2'}
                                                        >
                                                            {t('common.save', 'Save')}
                                                        </button>
                                                    </fieldset>
                                                )}
                                            </Form>
                                        </li>
                                    ))}
                                </ul>
                            )}
                            {allPermissions.length === 0 ? emptyState : null}
                            <Form method="post" action="/console/roles" className="mt-3">
                                {({ processing }) => (
                                    <fieldset disabled={!canManageRoles} className="space-y-2">
                                        <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                            {t('role.name', 'Name')}
                                            <input name="name" required className={inputClass} />
                                        </label>
                                        <div className="flex flex-wrap gap-3">
                                            {allPermissions.map((permission) => (
                                                <label
                                                    key={permission.id}
                                                    className="flex items-center gap-1 text-xs text-[#706f6c]"
                                                >
                                                    <input
                                                        type="checkbox"
                                                        name="permissions[]"
                                                        value={permission.key}
                                                    />
                                                    {permission.label ?? permission.key}
                                                </label>
                                            ))}
                                        </div>
                                        <button
                                            type="submit"
                                            disabled={processing || !canManageRoles}
                                            className={buttonClass}
                                        >
                                            {t('common.create', 'Create')}
                                        </button>
                                    </fieldset>
                                )}
                            </Form>
                            {!canManageRoles ? (
                                <p className="mt-1 text-xs text-[#706f6c]">Requires roles.manage.</p>
                            ) : null}
                        </div>

                        <div>
                            <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                {t('runtimePolicy.title', 'Runtime policy')}
                            </h3>
                            {runtimePolicy ? (
                                <dl className="grid grid-cols-[max-content_1fr] gap-x-4 gap-y-1 text-sm text-[#706f6c]">
                                    {(
                                        [
                                            [
                                                t('runtimePolicy.allowedActions', 'Allowed actions'),
                                                runtimePolicy.allowedActions,
                                            ],
                                            [
                                                t('runtimePolicy.blockedActions', 'Blocked actions'),
                                                runtimePolicy.blockedActions,
                                            ],
                                            [
                                                t('runtimePolicy.allowedProxies', 'Allowed proxies'),
                                                runtimePolicy.allowedProxies,
                                            ],
                                            [
                                                t('runtimePolicy.blockedProxies', 'Blocked proxies'),
                                                runtimePolicy.blockedProxies,
                                            ],
                                            [
                                                t('runtimePolicy.allowedTriggers', 'Allowed triggers'),
                                                runtimePolicy.allowedTriggers,
                                            ],
                                            [
                                                t('runtimePolicy.blockedTriggers', 'Blocked triggers'),
                                                runtimePolicy.blockedTriggers,
                                            ],
                                            [
                                                t('runtimePolicy.blockedConnections', 'Blocked connections'),
                                                runtimePolicy.blockedConnections,
                                            ],
                                        ] as [string, string[]][]
                                    ).map(([label, values]) => (
                                        <div key={label} className="contents">
                                            <dt className="font-medium text-[#1b1b18] dark:text-[#EDEDEC]">{label}</dt>
                                            <dd>{values.join(', ') || '—'}</dd>
                                        </div>
                                    ))}
                                </dl>
                            ) : (
                                emptyState
                            )}
                        </div>

                        <div>
                            <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                {t('runtimeTokens.title', 'Runtime token scopes')}
                            </h3>
                            {runtimeTokens.length === 0 ? (
                                emptyState
                            ) : (
                                <div className="overflow-x-auto">
                                    <table className="w-full text-sm">
                                        <thead>
                                            <tr>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.name', 'Token')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.prefix', 'Prefix')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.status', 'Status')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.actions', 'Actions')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.proxies', 'Proxies')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.triggers', 'Triggers')}
                                                </th>
                                                <th scope="col" className={thClass}>
                                                    {t('runtimeToken.connections', 'Connections')}
                                                </th>
                                            </tr>
                                        </thead>
                                        <tbody>
                                            {runtimeTokens.map((token) => (
                                                <tr key={token.id}>
                                                    <td className={tdClass}>{token.name}</td>
                                                    <td className={tdClass}>
                                                        <code>{token.tokenPrefix}…</code>
                                                    </td>
                                                    <td className={tdClass}>
                                                        {token.revoked
                                                            ? t('runtimeToken.revoked', 'revoked')
                                                            : t('runtimeToken.active', 'active')}
                                                    </td>
                                                    <td className={tdClass}>
                                                        {token.allowedActions.join(', ') || '—'}
                                                    </td>
                                                    <td className={tdClass}>
                                                        {token.allowedProxies.join(', ') || '—'}
                                                    </td>
                                                    <td className={tdClass}>
                                                        {token.allowedTriggers.join(', ') || '—'}
                                                    </td>
                                                    <td className={tdClass}>
                                                        {token.allowedConnections.join(', ') || '—'}
                                                    </td>
                                                </tr>
                                            ))}
                                        </tbody>
                                    </table>
                                </div>
                            )}
                        </div>
                    </section>
                );
            }
            case 'resources': {
                const files = (data.files ?? []) as ResourceFile[];
                return (
                    <section>
                        <h2 className="mb-3 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('resources.title', 'Resources')}
                        </h2>
                        {files.length === 0 ? (
                            emptyState
                        ) : (
                            <div className="overflow-x-auto">
                                <table className="w-full text-sm">
                                    <thead>
                                        <tr>
                                            <th scope="col" className={thClass}>
                                                Filename
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Path
                                            </th>
                                            <th scope="col" className={thClass}>
                                                MIME
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Size
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Status
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {files.map((file) => (
                                            <tr key={file.id}>
                                                <td className={tdClass}>{file.filename}</td>
                                                <td className={tdClass}>
                                                    <code>{file.path}</code>
                                                </td>
                                                <td className={tdClass}>{file.mime ?? '—'}</td>
                                                <td className={tdClass}>{file.size}</td>
                                                <td className={tdClass}>{file.status}</td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        )}
                    </section>
                );
            }
            case 'settings': {
                const managedProjects = (data.managedProjects ?? []) as ManagedProject[];
                const oauthSources = (data.oauthSources ?? []) as OAuthSource[];
                return (
                    <section>
                        <h2 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('settings.title', 'Settings')}
                        </h2>
                        <p className="mb-4 text-xs text-[#706f6c]">
                            {t('settings.suggestion', 'Browser suggestion')}: {suggestedTimezone || '—'} /{' '}
                            {suggestedLocale || '—'}
                        </p>
                        <Form method="post" action="/console/settings" className="space-y-3">
                            {({ processing }) => (
                                <>
                                    <label className="flex flex-col gap-1 text-sm text-[#706f6c]">
                                        {t('settings.timezone', 'Timezone')}
                                        <input
                                            name="timezone"
                                            value={timezone}
                                            onChange={(event) => setTimezone(event.target.value)}
                                            className={inputClass}
                                        />
                                    </label>
                                    <input type="hidden" name="locale" value={localeValue} />
                                    <p className="text-sm text-[#706f6c]">
                                        {t('settings.locale', 'Locale')}: {localeValue}
                                    </p>
                                    <div className="flex flex-wrap items-center gap-2">
                                        <button
                                            type="button"
                                            onClick={() => {
                                                if (suggestedTimezone) setTimezone(suggestedTimezone);
                                                if (suggestedLocale) setLocaleValue(suggestedLocale);
                                            }}
                                            className={buttonClass}
                                        >
                                            {t('settings.adopt', 'Use browser settings')}
                                        </button>
                                        <button type="submit" disabled={processing} className={buttonClass}>
                                            {t('common.save', 'Save')}
                                        </button>
                                    </div>
                                    <p className="text-xs text-[#706f6c]">
                                        You can keep your existing settings; adopting the browser suggestion is
                                        optional.
                                    </p>
                                </>
                            )}
                        </Form>

                        {managedProjects.length > 0 ? (
                            <div className="mt-6">
                                <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                    {t('settings.managedProjects', 'Managed projects')}
                                </h3>
                                <table className="w-full text-sm">
                                    <thead>
                                        <tr>
                                            <th scope="col" className={thClass}>
                                                ID
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Project
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Base URL
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Cleanup paused until
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {managedProjects.map((project) => (
                                            <tr key={project.id}>
                                                <td className={tdClass}>{project.managed_project_id}</td>
                                                <td className={tdClass}>{project.project_id}</td>
                                                <td className={tdClass}>{project.base_url}</td>
                                                <td className={tdClass}>
                                                    {project.cleanup_paused
                                                        ? new Date(project.cleanup_paused * 1000).toLocaleString(locale)
                                                        : '—'}
                                                </td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        ) : null}

                        {oauthSources.length > 0 ? (
                            <div className="mt-6">
                                <h3 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                    {t('settings.oauthSources', 'OAuth sources')}
                                </h3>
                                <table className="w-full text-sm">
                                    <thead>
                                        <tr>
                                            <th scope="col" className={thClass}>
                                                Service
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Managed project
                                            </th>
                                            <th scope="col" className={thClass}>
                                                Provider config
                                            </th>
                                        </tr>
                                    </thead>
                                    <tbody>
                                        {oauthSources.map((source) => (
                                            <tr key={source.service}>
                                                <td className={tdClass}>{source.service}</td>
                                                <td className={tdClass}>{source.managed_project_id}</td>
                                                <td className={tdClass}>{source.provider_config_id}</td>
                                            </tr>
                                        ))}
                                    </tbody>
                                </table>
                            </div>
                        ) : null}
                    </section>
                );
            }
            case 'deployment': {
                const instanceIdentity = data.instanceIdentity as InstanceIdentity | undefined;
                return (
                    <section>
                        <h2 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('deployment.title', 'Deployment')}
                        </h2>
                        <p className="mb-4 text-xs text-[#706f6c]">
                            {t(
                                'deployment.description',
                                'Deployment-level data shared by every Workspace; shown only to platform SuperAdmins.',
                            )}
                        </p>
                        {instanceIdentity ? (
                            <div className="rounded-md border border-black/10 px-4 py-3">
                                <h3 className="mb-1 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                    {t('deployment.instanceIdentity', 'Deployment identity')}
                                </h3>
                                <p className="mt-1 text-sm">
                                    Instance ID: <code>{instanceIdentity.instance_id}</code>
                                </p>
                            </div>
                        ) : (
                            emptyState
                        )}
                    </section>
                );
            }
            default:
                return emptyState;
        }
    }

    return (
        <>
            <Head title={current?.label ?? 'Console'} />
            <div className="min-h-screen bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <div className="mx-auto w-full max-w-5xl rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <div className="flex flex-wrap items-start justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Console</h1>
                            <p className="mt-1 text-sm text-[#706f6c]">
                                {workspace ? (
                                    <>
                                        {workspace.name} · {workspace.timezone}
                                    </>
                                ) : (
                                    t('workspace.none', 'No workspace selected')
                                )}
                            </p>
                        </div>
                        <Link href="/dashboard" className="text-sm underline">
                            Dashboard
                        </Link>
                    </div>

                    {status ? (
                        <p role="status" className="mt-4 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                            {status}
                        </p>
                    ) : null}

                    {workspaces.length > 1 ? (
                        <div className="mt-4 flex flex-wrap gap-2">
                            {workspaces.map((w) => (
                                <Form key={w.id} method="post" action={`/workspaces/${w.id}/switch`}>
                                    {({ processing }) => (
                                        <button
                                            type="submit"
                                            disabled={processing || workspace?.id === w.id}
                                            className={buttonClass}
                                        >
                                            {w.name}
                                            {workspace?.id === w.id ? ' (current)' : ''}
                                        </button>
                                    )}
                                </Form>
                            ))}
                        </div>
                    ) : null}

                    <nav
                        aria-label="Console sections"
                        className="mt-6 flex flex-wrap gap-x-4 gap-y-2 border-b border-black/10 pb-3"
                    >
                        {sections.map((item) => (
                            <Link
                                key={item.key}
                                href={`/console/${item.key}?locale=${locale}`}
                                className={section === item.key ? 'text-sm font-semibold underline' : 'text-sm'}
                                aria-current={section === item.key ? 'page' : undefined}
                            >
                                {item.label}
                            </Link>
                        ))}
                    </nav>

                    <main className="mt-6">{renderSection()}</main>
                </div>
            </div>
        </>
    );
}
