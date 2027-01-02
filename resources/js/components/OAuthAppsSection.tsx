import { Form } from '@inertiajs/react';
import { useEffect, useState, type ReactNode } from 'react';

type Translations = Record<string, string>;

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

export type OAuthProvider = {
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
    storedSecretFields?: string[];
    auth: OAuth2AuthDefinition;
};

type OAuthAppsSectionProps = {
    providers: OAuthProvider[];
    translations: Translations;
    canManage: boolean;
};

const inputClass =
    'w-full rounded-md border border-black/15 bg-transparent px-2 py-1.5 text-sm text-[#1b1b18] disabled:opacity-50 dark:border-white/20 dark:text-[#EDEDEC]';
const buttonClass =
    'rounded-md border border-black/15 px-3 py-1.5 text-sm text-[#1b1b18] disabled:opacity-50 dark:border-white/20 dark:text-[#EDEDEC]';
const labelClass = 'flex flex-col gap-1 text-sm text-[#706f6c] dark:text-[#a1a1a0]';

export default function OAuthAppsSection({ providers, translations, canManage }: OAuthAppsSectionProps): ReactNode {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const [query, setQuery] = useState('');
    const [selected, setSelected] = useState<OAuthProvider | null>(null);

    const normalized = query.trim().toLowerCase();
    const visibleProviders = normalized
        ? providers.filter((provider) =>
              `${provider.displayName} ${provider.service}`.toLowerCase().includes(normalized),
          )
        : providers;

    return (
        <section className="space-y-4">
            <header className="flex flex-wrap items-start justify-between gap-3">
                <div>
                    <h2 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                        {t('oauthApps.title', 'OAuth apps')}
                    </h2>
                    <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                        {t('oauthApps.description', 'Manage the OAuth app used by default for each provider.')}
                    </p>
                </div>
                <label className="w-full sm:w-64">
                    <span className="sr-only">{t('oauthApps.searchPlaceholder', 'Search providers')}</span>
                    <input
                        type="search"
                        value={query}
                        onChange={(event) => setQuery(event.target.value)}
                        placeholder={t('oauthApps.searchPlaceholder', 'Search providers')}
                        className={inputClass}
                    />
                </label>
            </header>

            {visibleProviders.length === 0 ? (
                <p className="text-sm text-[#706f6c] dark:text-[#a1a1a0]">
                    {t(
                        query ? 'oauthApps.noResultsDescription' : 'oauthApps.emptyDescription',
                        query ? 'Try a different search.' : 'Nothing to show',
                    )}
                </p>
            ) : (
                <ul className="divide-y divide-black/5 dark:divide-white/10">
                    {visibleProviders.map((provider) => (
                        <li
                            key={`${provider.service}:${provider.appId ?? 0}`}
                            className="flex flex-wrap items-center justify-between gap-3 py-3"
                        >
                            <div className="min-w-0">
                                <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                    {provider.displayName}{' '}
                                    <span className="font-normal text-[#706f6c] dark:text-[#a1a1a0]">
                                        {provider.service}
                                    </span>
                                </p>
                                <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                    <span
                                        className={
                                            provider.configured
                                                ? 'text-emerald-700 dark:text-emerald-300'
                                                : 'text-amber-700 dark:text-amber-300'
                                        }
                                    >
                                        {t(
                                            provider.configured ? 'oauthApps.configured' : 'oauthApps.notConfigured',
                                            provider.configured ? 'Configured' : 'Not configured',
                                        )}
                                    </span>
                                    {provider.clientId ? (
                                        <>
                                            {' · '}
                                            <code>{provider.clientId}</code>
                                        </>
                                    ) : null}
                                    {provider.configured && provider.secretConfigured
                                        ? t('oauthApps.secretStored', ' · secret stored')
                                        : ''}
                                </p>
                                {provider.missingFields.length > 0 ? (
                                    <p className="mt-1 text-xs text-amber-700 dark:text-amber-300">
                                        {t('oauthApps.missingFields', 'Missing fields')}:{' '}
                                        {provider.missingFields.join(', ')}
                                    </p>
                                ) : null}
                                <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                    {t('oauthApps.callbackUrl', 'Callback URL')}:{' '}
                                    <code>{provider.expectedRedirectUri}</code>
                                </p>
                            </div>
                            <div className="flex flex-wrap items-center gap-2">
                                <button
                                    type="button"
                                    disabled={!canManage}
                                    onClick={() => setSelected(provider)}
                                    className={buttonClass}
                                >
                                    {t(
                                        provider.configured ? 'oauthApps.edit' : 'oauthApps.configure',
                                        provider.configured ? 'Edit' : 'Configure',
                                    )}
                                </button>
                                {provider.configured && provider.appId ? (
                                    <Form method="post" action={`/console/oauth-apps/${provider.appId}/delete`}>
                                        {({ processing }) => (
                                            <button
                                                type="submit"
                                                disabled={processing || !canManage}
                                                className={buttonClass}
                                            >
                                                {t('oauthApps.delete', 'Delete')}
                                            </button>
                                        )}
                                    </Form>
                                ) : null}
                            </div>
                        </li>
                    ))}
                </ul>
            )}

            {!canManage ? (
                <p className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">Requires oauth_apps.write.</p>
            ) : null}

            {selected ? (
                <OAuthAppDialog provider={selected} translations={translations} onClose={() => setSelected(null)} />
            ) : null}
        </section>
    );
}

function OAuthAppDialog({
    provider,
    translations,
    onClose,
}: {
    provider: OAuthProvider;
    translations: Translations;
    onClose: () => void;
}): ReactNode {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const auth = provider.auth;
    const clientFields = auth.clientConfigFields ?? [];
    const storedSecrets = new Set(provider.storedSecretFields ?? []);
    const scopes = Array.from(new Set([...(auth.scopes ?? []), ...(auth.optionalScopes ?? [])]));

    const [clientId, setClientId] = useState(provider.clientId ?? '');
    const [clientSecret, setClientSecret] = useState('');
    const [requestedScopes, setRequestedScopes] = useState<string[]>(
        provider.requestedScopes && provider.requestedScopes.length > 0
            ? provider.requestedScopes
            : (auth.scopes ?? []),
    );
    const [redirectUri, setRedirectUri] = useState(provider.redirectUri ?? '');
    const [extraValues, setExtraValues] = useState<Record<string, string>>(() =>
        Object.fromEntries(
            clientFields.map((field) => [
                field.key,
                field.secret || field.location === 'secretExtra'
                    ? ''
                    : (provider.extra?.[field.key] ?? field.defaultValue ?? ''),
            ]),
        ),
    );
    const [clearedSecrets, setClearedSecrets] = useState<Record<string, boolean>>({});
    const [status, setStatus] = useState<string | null>(null);

    useEffect(() => {
        function onKeyDown(event: KeyboardEvent): void {
            if (event.key === 'Escape') {
                onClose();
            }
        }
        window.addEventListener('keydown', onKeyDown);
        return () => window.removeEventListener('keydown', onKeyDown);
    }, [onClose]);

    const stillSameClient = provider.configured && clientId === provider.clientId;
    const title = t(
        provider.configured ? 'oauthApps.editDialogTitle' : 'oauthApps.configureDialogTitle',
        provider.configured ? `Edit ${provider.displayName} OAuth App` : `Configure ${provider.displayName} OAuth App`,
    ).replace('{name}', provider.displayName);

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
                aria-labelledby="oauth-app-dialog-title"
                className="my-4 w-full max-w-xl rounded-lg border border-black/10 bg-white p-5 shadow-lg dark:border-white/15 dark:bg-[#161615]"
            >
                <div className="flex items-start justify-between gap-3">
                    <div>
                        <h3
                            id="oauth-app-dialog-title"
                            className="text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]"
                        >
                            {title}
                        </h3>
                        <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {t('oauthApps.description', 'Manage the OAuth app used by default for each provider.')}
                        </p>
                    </div>
                    <button
                        type="button"
                        onClick={onClose}
                        aria-label={t('oauthApps.close', 'Close')}
                        className={buttonClass}
                    >
                        ×
                    </button>
                </div>

                {auth.clientSetup ? (
                    <section className="mt-4 rounded-md border border-black/10 p-3 dark:border-white/15">
                        <h4 className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                            {t('oauthApps.setupTitle', 'Create the OAuth app')}
                        </h4>
                        <ol className="ml-4 mt-2 list-decimal space-y-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                            {auth.clientSetup.steps.map((step) => (
                                <li key={step}>{step}</li>
                            ))}
                        </ol>
                        {auth.clientSetup.docsUrl ? (
                            <a
                                className="mt-2 inline-block text-xs underline"
                                href={auth.clientSetup.docsUrl}
                                target="_blank"
                                rel="noreferrer noopener"
                            >
                                {t('oauthApps.setupDocsLink', 'Open {name} developer portal').replace(
                                    '{name}',
                                    provider.displayName,
                                )}
                            </a>
                        ) : null}
                    </section>
                ) : null}

                <Form
                    method="post"
                    action="/console/oauth-apps"
                    onSuccess={() => onClose()}
                    onStart={() => setStatus(t('oauthApps.saving', 'Saving OAuth app…'))}
                    onError={() => setStatus(t('oauthApps.failed', 'Could not save the OAuth app.'))}
                    className="mt-4 space-y-3"
                >
                    {({ errors }) => (
                        <>
                            {Object.keys(errors).length > 0 ? (
                                <ul role="alert" className="text-xs text-red-700 dark:text-red-300">
                                    {Object.entries(errors).map(([field, message]) => (
                                        <li key={field}>
                                            {field}: {message}
                                        </li>
                                    ))}
                                </ul>
                            ) : null}
                            <input type="hidden" name="provider" value={provider.service} />
                            <label className={labelClass}>
                                {t('oauthApps.callbackUrl', 'Callback URL')}
                                <input
                                    value={provider.expectedRedirectUri}
                                    readOnly
                                    className={inputClass + ' font-mono text-xs'}
                                />
                            </label>
                            <label className={labelClass}>
                                {t('oauthApps.clientId', 'Client ID')}
                                <input
                                    name="client_id"
                                    value={clientId}
                                    onChange={(event) => setClientId(event.target.value)}
                                    required
                                    className={inputClass}
                                />
                            </label>
                            {/* Public clients may still use client_secret as a provider-specific key (e.g. Shopee Partner Key), so keep the field available and only relax required. */}
                            <label className={labelClass}>
                                {t('oauthApps.clientSecret', 'Client secret')}
                                <input
                                    name="client_secret"
                                    type="password"
                                    value={clientSecret}
                                    onChange={(event) => setClientSecret(event.target.value)}
                                    required={
                                        auth.tokenEndpointAuthMethod !== 'none' &&
                                        (!stillSameClient || provider.missingFields.includes('clientSecret'))
                                    }
                                    placeholder={
                                        stillSameClient && provider.secretConfigured
                                            ? t('oauthApps.secretPlaceholder', 'Stored; leave blank to keep')
                                            : ''
                                    }
                                    className={inputClass}
                                />
                                {stillSameClient && provider.secretConfigured ? (
                                    <small>
                                        {t('oauthApps.storedSecretHint', 'Leave blank to keep the saved secret.')}
                                    </small>
                                ) : null}
                            </label>
                            {scopes.length > 0 ? (
                                <label className={labelClass}>
                                    {t('oauthApps.requestedScopes', 'Requested scopes')}
                                    <select
                                        name="requested_scopes[]"
                                        multiple
                                        value={requestedScopes}
                                        onChange={(event) =>
                                            setRequestedScopes(
                                                Array.from(event.target.selectedOptions, (option) => option.value),
                                            )
                                        }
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
                            <label className={labelClass}>
                                {t('oauthApps.redirectUri', 'Redirect URI override')}
                                <input
                                    name="redirect_uri"
                                    value={redirectUri}
                                    onChange={(event) => setRedirectUri(event.target.value)}
                                    placeholder={provider.expectedRedirectUri}
                                    className={inputClass}
                                />
                            </label>
                            {clientFields.map((field) => {
                                const secret = field.secret || field.location === 'secretExtra';
                                const storedSecret =
                                    stillSameClient &&
                                    (field.key === 'clientSecret'
                                        ? provider.secretConfigured
                                        : storedSecrets.has(field.key));
                                const storedValue =
                                    !secret && stillSameClient ? (provider.extra?.[field.key] ?? '') : '';
                                const clearable = secret && storedSecret && !field.required;
                                return (
                                    <div key={field.key} className="space-y-1">
                                        <label className={labelClass}>
                                            {field.label}
                                            <input
                                                name={`extra[${field.key}]`}
                                                type={secret || field.inputType === 'password' ? 'password' : 'text'}
                                                value={extraValues[field.key] ?? ''}
                                                onChange={(event) =>
                                                    setExtraValues((previous) => ({
                                                        ...previous,
                                                        [field.key]: event.target.value,
                                                    }))
                                                }
                                                required={
                                                    field.required &&
                                                    (!storedSecret || provider.missingFields.includes(field.key)) &&
                                                    (!storedValue || provider.missingFields.includes(field.key))
                                                }
                                                placeholder={
                                                    secret && storedSecret
                                                        ? t(
                                                              'oauthApps.secretPlaceholder',
                                                              'Stored; leave blank to keep',
                                                          )
                                                        : field.placeholder
                                                }
                                                className={inputClass}
                                            />
                                            {field.description ? (
                                                <span className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                                    {field.description}
                                                </span>
                                            ) : null}
                                        </label>
                                        {storedSecret ? (
                                            <small className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                                {t(
                                                    'oauthApps.storedSecretHint',
                                                    'Leave blank to keep the saved secret.',
                                                )}
                                            </small>
                                        ) : null}
                                        {clearable ? (
                                            <label className="flex items-center gap-2 text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                                <input
                                                    type="checkbox"
                                                    name="clear_secrets[]"
                                                    value={field.key}
                                                    checked={!!clearedSecrets[field.key]}
                                                    onChange={(event) =>
                                                        setClearedSecrets((previous) => ({
                                                            ...previous,
                                                            [field.key]: event.target.checked,
                                                        }))
                                                    }
                                                />
                                                {t('oauthApps.clearSecret', 'Clear saved {name} when saving').replace(
                                                    '{name}',
                                                    field.label,
                                                )}
                                            </label>
                                        ) : null}
                                    </div>
                                );
                            })}
                            <div className="flex flex-wrap items-center gap-2 pt-1">
                                <button type="submit" className={buttonClass}>
                                    {t(
                                        provider.configured ? 'oauthApps.update' : 'common.save',
                                        provider.configured ? 'Update' : 'Save',
                                    )}
                                </button>
                                <button type="button" onClick={onClose} className={buttonClass}>
                                    {t('oauthApps.cancel', 'Cancel')}
                                </button>
                            </div>
                            {status ? (
                                <p role="status" className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                    {status}
                                </p>
                            ) : null}
                        </>
                    )}
                </Form>
                {provider.configured && provider.appId ? (
                    <Form
                        method="post"
                        action={`/console/oauth-apps/${provider.appId}/delete`}
                        onSuccess={() => onClose()}
                        className="mt-3 border-t border-black/10 pt-3 dark:border-white/15"
                    >
                        {({ processing }) => (
                            <button
                                type="submit"
                                disabled={processing}
                                className={buttonClass + ' text-red-700 dark:text-red-300'}
                            >
                                {t('oauthApps.reset', 'Reset')}
                            </button>
                        )}
                    </Form>
                ) : null}
            </div>
        </div>
    );
}
