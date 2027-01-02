import { Form, Head, Link, router, usePage } from '@inertiajs/react';
import { useEffect, useRef, useState, type ReactNode } from 'react';

import ActionsSection, { type ActionPage } from '@/components/ActionsSection';
import OAuthAppsSection, { type OAuthProvider } from '@/components/OAuthAppsSection';
import OverviewSection from '@/components/OverviewSection';
import { AccessPolicyTools } from '@/components/PolicyPanels';
import ProvidersSection from '@/components/ProvidersSection';
import ResourcesSection from '@/components/ResourcesSection';
import RunsPage, { type RunFilters, type RunLogView, type ServiceOption } from '@/components/RunsPage';
import { publishOAuthCompletion, subscribeToOAuthCompletions } from '@/lib/oauth-completion';
import { normalizePolicyRules } from '@/lib/policy';
import { useThemeMode, type ThemeMode } from '@/lib/theme';
import type { ConnectionOption, PolicyProvider, PolicyRules, PolicyToken } from '@/types/policy';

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
    const status = typeof page.props.status === 'string' ? page.props.status : undefined;
    const flashStatus = typeof page.flash?.status === 'string' ? page.flash.status : status;
    const flashError = typeof page.flash?.error === 'string' ? page.flash.error : '';
    const oauthCompletedService =
        typeof page.flash?.oauth_completed_service === 'string' ? page.flash.oauth_completed_service : '';
    const runtimeReady = typeof page.props.runtimeReady === 'boolean' ? page.props.runtimeReady : true;
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;

    const { theme, setTheme } = useThemeMode();
    const [settingsOpen, setSettingsOpen] = useState(false);
    const [toast, setToast] = useState<{ message: string; error: boolean } | null>(null);
    const lastNotice = useRef('');
    const [timezone, setTimezone] = useState<string>(workspace?.timezone ?? '');
    const [localeValue, setLocaleValue] = useState<string>(locale);
    const [suggestedTimezone, setSuggestedTimezone] = useState<string>('');
    const [suggestedLocale, setSuggestedLocale] = useState<string>('');

    useEffect(() => {
        setSuggestedTimezone(Intl.DateTimeFormat().resolvedOptions().timeZone ?? '');
        setSuggestedLocale(navigator.language ?? '');
    }, []);

    useEffect(() => {
        document.documentElement.lang = locale;
    }, [locale]);

    useEffect(() => {
        const message = flashError || flashStatus;
        if (!message || message === lastNotice.current) {
            return;
        }
        lastNotice.current = message;
        setToast({ message, error: Boolean(flashError) });
    }, [flashError, flashStatus]);

    useEffect(() => {
        if (oauthCompletedService) {
            publishOAuthCompletion(oauthCompletedService);
        }
    }, [oauthCompletedService]);

    useEffect(() => {
        if (!toast) {
            return;
        }
        const timer = window.setTimeout(() => setToast(null), 6000);
        return () => window.clearTimeout(timer);
    }, [toast]);

    useEffect(
        () =>
            subscribeToOAuthCompletions((message) => {
                setToast({
                    message: (translations['shell.oauthCompleted'] ?? 'Connected {service}.').replace(
                        '{service}',
                        message.service,
                    ),
                    error: false,
                });
                router.reload();
            }),
        [translations],
    );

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
                return data.overview ? (
                    <OverviewSection data={data.overview} locale={locale} translations={translations} />
                ) : (
                    <section>{emptyState}</section>
                );
            }
            case 'providers':
            case 'provider-detail': {
                return (
                    <ProvidersSection
                        section={section}
                        locale={locale}
                        translations={translations}
                        permissions={permissions}
                        providers={data.providers}
                        connections={data.connections}
                        oauthProviders={data.oauthProviders}
                        oauthProvider={data.oauthProvider}
                        detail={data.detail}
                    />
                );
            }
            case 'oauth-apps': {
                return (
                    <OAuthAppsSection
                        providers={(data.oauthProviders ?? []) as OAuthProvider[]}
                        translations={translations}
                        canManage={permissions.includes('oauth_apps.write')}
                    />
                );
            }
            case 'actions': {
                const actionsData = data as Partial<ActionPage>;
                return (
                    <ActionsSection
                        key={`${workspace?.id ?? 0}:${JSON.stringify(actionsData.filters ?? {})}`}
                        initialPage={{
                            actions: actionsData.actions ?? [],
                            serviceOptions: actionsData.serviceOptions ?? [],
                            connections: actionsData.connections ?? [],
                            filters: actionsData.filters ?? { q: '', service: '', page: 1, limit: 120 },
                            total: actionsData.total ?? 0,
                            hasMore: actionsData.hasMore ?? false,
                        }}
                        translations={translations}
                        permissions={permissions}
                        workspaceId={workspace?.id ?? null}
                    />
                );
            }
            case 'runs': {
                return (
                    <RunsPage
                        key={`${workspace?.id ?? 0}:${JSON.stringify(data.filters ?? {})}`}
                        initialRuns={(data.runs ?? []) as RunLogView[]}
                        nextCursor={typeof data.nextCursor === 'string' ? data.nextCursor : undefined}
                        filters={(data.filters ?? {}) as RunFilters}
                        serviceOptions={(data.serviceOptions ?? []) as ServiceOption[]}
                        translations={translations}
                    />
                );
            }
            case 'access': {
                const members = (data.members ?? []) as Member[];
                const roles = (data.roles ?? []) as Role[];
                const allPermissions = (data.allPermissions ?? []) as Permission[];
                const runtimePolicy = data.runtimePolicy as Partial<PolicyRules> | undefined;
                const deploymentPolicy = normalizePolicyRules(
                    data.deploymentPolicy as Partial<PolicyRules> | undefined,
                );
                const runtimeTokens = (data.runtimeTokens ?? []) as PolicyToken[];
                const policyProviders = (data.policyProviders ?? []) as PolicyProvider[];
                const policyConnections = (data.policyConnections ?? []) as ConnectionOption[];
                const canManageTokens = permissions.includes('tokens.manage');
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

                        {/* Remount on workspace switch so an in-flight policy save for the
                            previous workspace cannot commit into the newly selected one. */}
                        <AccessPolicyTools
                            key={workspace?.id ?? 'none'}
                            workspaceId={workspace?.id ?? null}
                            runtimePolicy={runtimePolicy}
                            deploymentPolicy={deploymentPolicy}
                            providers={policyProviders}
                            connections={policyConnections}
                            tokens={runtimeTokens}
                            canManage={canManageTokens}
                        />
                    </section>
                );
            }
            case 'resources': {
                return <ResourcesSection files={data.files ?? []} locale={locale} translations={translations} />;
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
            <div className="flex min-h-screen bg-[#FDFDFC] text-[#1b1b18] dark:bg-[#0a0a0a] dark:text-[#EDEDEC]">
                <aside className="w-60 shrink-0 border-r border-black/10 bg-white p-4 dark:border-white/15 dark:bg-[#161615]">
                    <h1 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Console</h1>
                    <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                        {workspace ? (
                            <>
                                {workspace.name} · {workspace.timezone}
                            </>
                        ) : (
                            t('workspace.none', 'No workspace selected')
                        )}
                    </p>

                    {workspaces.length > 1 ? (
                        <div className="mt-4 flex flex-col gap-1.5">
                            {workspaces.map((w) => (
                                <Form key={w.id} method="post" action={`/workspaces/${w.id}/switch`}>
                                    {({ processing }) => (
                                        <button
                                            type="submit"
                                            disabled={processing || workspace?.id === w.id}
                                            className={buttonClass + ' text-left text-xs'}
                                        >
                                            {w.name}
                                            {workspace?.id === w.id ? ' (current)' : ''}
                                        </button>
                                    )}
                                </Form>
                            ))}
                        </div>
                    ) : null}

                    <nav aria-label={t('shell.primaryNav', 'Console sections')} className="mt-6 flex flex-col gap-1">
                        {sections.map((item) => {
                            const active = (section === 'provider-detail' ? 'providers' : section) === item.key;
                            return (
                                <Link
                                    key={item.key}
                                    href={`/console/${item.key}?locale=${locale}`}
                                    className={
                                        active
                                            ? 'rounded-md bg-black/5 px-3 py-1.5 text-sm font-semibold text-[#1b1b18] dark:bg-white/10 dark:text-[#EDEDEC]'
                                            : 'rounded-md px-3 py-1.5 text-sm text-[#706f6c] hover:bg-black/5 dark:text-[#a1a1a0] dark:hover:bg-white/5'
                                    }
                                    aria-current={active ? 'page' : undefined}
                                >
                                    {item.label}
                                </Link>
                            );
                        })}
                    </nav>

                    <Link href="/dashboard" className="mt-6 inline-block text-xs underline">
                        Dashboard
                    </Link>
                </aside>

                <div className="min-w-0 flex-1 p-6">
                    <header className="flex flex-wrap items-center justify-between gap-3 border-b border-black/10 pb-4 dark:border-white/15">
                        <h2 className="text-base font-medium">{current?.label ?? 'Console'}</h2>
                        <div className="flex flex-wrap items-center gap-3">
                            <span className="inline-flex items-center gap-1.5 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                <span
                                    aria-hidden="true"
                                    className={
                                        runtimeReady
                                            ? 'inline-block h-2 w-2 rounded-full bg-emerald-600'
                                            : 'inline-block h-2 w-2 rounded-full bg-red-600'
                                    }
                                />
                                {t(
                                    runtimeReady ? 'shell.runtimeReady' : 'shell.apiUnavailable',
                                    runtimeReady ? 'Runtime ready' : 'Runtime unavailable',
                                )}
                            </span>
                            <button type="button" onClick={() => router.reload()} className={buttonClass + ' text-xs'}>
                                {t('common.refresh', 'Refresh')}
                            </button>
                            <button
                                type="button"
                                onClick={() => setSettingsOpen(true)}
                                aria-label={t('shell.settings', 'Settings')}
                                aria-haspopup="dialog"
                                aria-expanded={settingsOpen}
                                title={t('shell.settings', 'Settings')}
                                className={buttonClass + ' text-xs'}
                            >
                                ⚙ {t('shell.settings', 'Settings')}
                            </button>
                        </div>
                    </header>

                    {toast ? (
                        <div
                            role={toast.error ? 'alert' : 'status'}
                            className={
                                'fixed right-4 top-4 z-50 flex max-w-sm items-start gap-3 rounded-md border px-3 py-2 text-sm shadow-md ' +
                                (toast.error
                                    ? 'border-red-600/30 bg-red-50 text-red-800 dark:bg-red-950 dark:text-red-200'
                                    : 'border-emerald-600/30 bg-emerald-50 text-emerald-800 dark:bg-emerald-950 dark:text-emerald-200')
                            }
                        >
                            <span>{toast.message}</span>
                            <button
                                type="button"
                                onClick={() => setToast(null)}
                                aria-label={t('shell.close', 'Close')}
                                className="text-xs underline"
                            >
                                ×
                            </button>
                        </div>
                    ) : null}

                    <main className="mt-6">{renderSection()}</main>
                </div>
            </div>

            {settingsOpen ? (
                <SettingsDialog
                    locale={locale}
                    translations={translations}
                    theme={theme}
                    onThemeChange={setTheme}
                    runtimeReady={runtimeReady}
                    onClose={() => setSettingsOpen(false)}
                />
            ) : null}
        </>
    );
}

const themeOptions: { value: ThemeMode; labelKey: string; fallback: string }[] = [
    { value: 'auto', labelKey: 'shell.themeMode.auto', fallback: 'Auto' },
    { value: 'light', labelKey: 'shell.themeMode.light', fallback: 'Light' },
    { value: 'dark', labelKey: 'shell.themeMode.dark', fallback: 'Dark' },
];

function SettingsDialog({
    locale,
    translations,
    theme,
    onThemeChange,
    runtimeReady,
    onClose,
}: {
    locale: string;
    translations: Record<string, string>;
    theme: ThemeMode;
    onThemeChange: (theme: ThemeMode) => void;
    runtimeReady: boolean;
    onClose: () => void;
}): ReactNode {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;

    useEffect(() => {
        function onKeyDown(event: KeyboardEvent): void {
            if (event.key === 'Escape') {
                onClose();
            }
        }
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [onClose]);

    return (
        <div
            className="fixed inset-0 z-50 flex items-start justify-center overflow-y-auto bg-black/40 p-4"
            onMouseDown={(event) => {
                if (event.target === event.currentTarget) onClose();
            }}
        >
            <div
                role="dialog"
                aria-modal="true"
                aria-labelledby="console-settings-title"
                className="my-4 w-full max-w-md rounded-lg border border-black/10 bg-white p-5 shadow-lg dark:border-white/15 dark:bg-[#161615]"
            >
                <div className="flex items-start justify-between gap-3">
                    <div>
                        <h2 id="console-settings-title" className="text-base font-medium">
                            {t('shell.settings', 'Settings')}
                        </h2>
                        <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t('shell.settingsDescription', 'Manage language, appearance, and runtime.')}
                        </p>
                    </div>
                    <button
                        type="button"
                        onClick={onClose}
                        aria-label={t('shell.close', 'Close')}
                        className={buttonClass}
                    >
                        ×
                    </button>
                </div>

                <div className="mt-4 space-y-4">
                    <label className="flex flex-col gap-1 text-sm">
                        {t('shell.language', 'Language')}
                        <select
                            value={locale}
                            onChange={(event) => {
                                const params = new URLSearchParams(window.location.search);
                                params.set('locale', event.target.value);
                                router.visit(`${window.location.pathname}?${params.toString()}`, {
                                    preserveScroll: true,
                                });
                            }}
                            className={inputClass}
                        >
                            <option value="en">{t('shell.language.en', 'English')}</option>
                            <option value="zh-TW">{t('shell.language.zh-TW', '繁體中文')}</option>
                        </select>
                    </label>

                    <div className="flex items-center justify-between gap-3">
                        <span className="text-sm">{t('shell.theme', 'Theme')}</span>
                        <div role="radiogroup" aria-label={t('shell.theme', 'Theme')} className="flex gap-1">
                            {themeOptions.map((option) => (
                                <button
                                    key={option.value}
                                    type="button"
                                    role="radio"
                                    aria-checked={theme === option.value}
                                    aria-label={t(option.labelKey, option.fallback)}
                                    title={t(option.labelKey, option.fallback)}
                                    onClick={() => onThemeChange(option.value)}
                                    className={
                                        theme === option.value
                                            ? buttonClass +
                                              ' bg-[#1b1b18] text-[#EDEDEC] dark:bg-[#EDEDEC] dark:text-[#1b1b18]'
                                            : buttonClass
                                    }
                                >
                                    {t(option.labelKey, option.fallback)}
                                </button>
                            ))}
                        </div>
                    </div>

                    <div className="flex items-center justify-between gap-3 border-t border-black/10 pt-3 dark:border-white/15">
                        <span className="inline-flex items-center gap-1.5 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            <span
                                aria-hidden="true"
                                className={
                                    runtimeReady
                                        ? 'inline-block h-2 w-2 rounded-full bg-emerald-600'
                                        : 'inline-block h-2 w-2 rounded-full bg-red-600'
                                }
                            />
                            {t(
                                runtimeReady ? 'shell.runtimeReady' : 'shell.apiUnavailable',
                                runtimeReady ? 'Runtime ready' : 'Runtime unavailable',
                            )}
                        </span>
                        <button type="button" onClick={() => router.reload()} className={buttonClass + ' text-xs'}>
                            {t('common.refresh', 'Refresh')}
                        </button>
                    </div>

                    <Form method="post" action="/logout" className="border-t border-black/10 pt-3 dark:border-white/15">
                        {({ processing }) => (
                            <button type="submit" disabled={processing} className={buttonClass + ' w-full'}>
                                {t('shell.logout', 'Log out')}
                            </button>
                        )}
                    </Form>
                </div>
            </div>
        </div>
    );
}
