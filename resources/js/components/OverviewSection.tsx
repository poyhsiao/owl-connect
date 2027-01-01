import { Link, router } from '@inertiajs/react';

import type { ReactNode } from 'react';

type Translations = Record<string, string>;

type OverviewData = {
    providerCount: number;
    locallyExecutableActionCount: number;
    connectedCount: number;
    failedRunCount: number;
    providerIcons: { service: string; displayName: string; iconUrl?: string }[];
    recentCalls: { service: string; name: string; count: number }[];
    callTrend: {
        days: { dateKey: string; tick: string; [seriesKey: string]: string | number }[];
        series: { service: string; dataKey: string; name: string; total: number }[];
    };
};

type OverviewSectionProps = {
    data: OverviewData;
    locale: string;
    translations: Translations;
};

const seriesColors = ['#2563eb', '#059669', '#d97706', '#7c3aed'];
const cardClass =
    'rounded-lg border border-black/10 bg-white p-4 text-[#1b1b18] dark:border-white/15 dark:bg-[#1f1f1e] dark:text-[#EDEDEC]';
const linkButtonClass =
    'inline-flex items-center gap-1 rounded-md border border-black/15 px-2.5 py-1.5 text-xs text-[#1b1b18] dark:border-white/20 dark:text-[#EDEDEC]';

export default function OverviewSection({ data, locale, translations }: OverviewSectionProps): ReactNode {
    const t = (key: string, fallback: string): string => translations[key] ?? fallback;
    const callCount = (count: number): string =>
        t(count === 1 ? 'overview.callCountOne' : 'overview.callCountMany', `${count} calls`).replace(
            '{count}',
            String(count),
        );
    const href = (path: string): string => `${path}?locale=${locale}`;

    const capabilities = [
        {
            key: 'providers',
            to: '/console/providers',
            icon: '◇',
            label: t('overview.metrics.providers', 'Providers'),
            value: data.providerCount,
            meta: t('overview.availableServices', 'Available services'),
            ready: data.providerCount > 0,
            providerIcons: data.providerIcons,
        },
        {
            key: 'executable',
            to: '/console/actions',
            icon: '⌘',
            label: t('overview.metrics.executable', 'Executable'),
            value: data.locallyExecutableActionCount,
            meta: t('overview.localActions', 'Local actions'),
            ready: data.locallyExecutableActionCount > 0,
            providerIcons: [],
        },
        {
            key: 'runHealth',
            to: '/console/runs',
            icon: '◉',
            label: t('overview.metrics.runHealth', 'Run Health'),
            value: data.failedRunCount,
            meta: t('overview.recentFailuresMeta', 'Recent failures'),
            ready: data.failedRunCount === 0,
            providerIcons: [],
        },
    ];

    return (
        <div className="space-y-5">
            <div className={`${cardClass} flex flex-wrap items-center justify-between gap-3`}>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-sm">
                    <strong className="text-[#1b1b18] dark:text-[#EDEDEC]">
                        {t('overview.runtimeReady', 'Runtime ready')}
                    </strong>
                    <span className="text-[#706f6c] dark:text-[#a1a1a0]">
                        {t('overview.connectedProviders', '{count} connected providers').replace(
                            '{count}',
                            String(data.connectedCount),
                        )}
                    </span>
                </div>
                <button type="button" onClick={() => router.reload({ only: ['data'] })} className={linkButtonClass}>
                    ↻ {t('common.refresh', 'Refresh')}
                </button>
            </div>

            <section aria-labelledby="overview-capability-title">
                <h3
                    id="overview-capability-title"
                    className="mb-2 text-base font-medium text-[#1b1b18] dark:text-[#EDEDEC]"
                >
                    {t('overview.capabilityStatus', 'Capability Status')}
                </h3>
                <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
                    {capabilities.map((cell) => (
                        <Link
                            key={cell.key}
                            href={href(cell.to)}
                            className={`${cardClass} block transition-colors hover:border-black/30 dark:hover:border-white/35`}
                        >
                            <div className="flex items-center justify-between gap-2">
                                <span className="flex items-center gap-2" aria-hidden="true">
                                    <span className="inline-flex h-8 w-8 items-center justify-center rounded-md bg-black/5 text-base dark:bg-white/10">
                                        {cell.icon}
                                    </span>
                                    {cell.providerIcons.length > 0 ? (
                                        <span className="flex -space-x-1">
                                            {cell.providerIcons.map((provider) => (
                                                <span
                                                    key={provider.service}
                                                    title={provider.displayName}
                                                    className="inline-flex h-6 w-6 items-center justify-center overflow-hidden rounded-full border border-white bg-[#f4f4f2] text-[10px] dark:border-[#161615]"
                                                >
                                                    {provider.iconUrl ? (
                                                        <img
                                                            src={provider.iconUrl}
                                                            alt=""
                                                            className="h-full w-full object-cover"
                                                        />
                                                    ) : (
                                                        provider.displayName.slice(0, 1)
                                                    )}
                                                </span>
                                            ))}
                                        </span>
                                    ) : null}
                                </span>
                                <span
                                    className={`rounded-full px-2 py-0.5 text-xs ${
                                        cell.ready
                                            ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-900/40 dark:text-emerald-200'
                                            : 'bg-amber-100 text-amber-800 dark:bg-amber-900/40 dark:text-amber-200'
                                    }`}
                                >
                                    {cell.ready
                                        ? t('overview.ready', 'Ready')
                                        : cell.key === 'runHealth'
                                          ? t('overview.needsAttention', 'Needs attention')
                                          : t('overview.unavailable', 'Unavailable')}
                                </span>
                            </div>
                            <div className="mt-3 flex flex-col">
                                <span className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">{cell.label}</span>
                                <strong className="text-2xl font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                    {cell.value}
                                </strong>
                                <span className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">{cell.meta}</span>
                            </div>
                        </Link>
                    ))}
                </div>
            </section>

            <div className="grid gap-4 lg:grid-cols-2">
                <section className={cardClass} aria-labelledby="overview-trend-title">
                    <div className="mb-3 flex items-center justify-between gap-2">
                        <h3 id="overview-trend-title" className="text-base font-medium">
                            {t('overview.callTrend', 'Tool Call Trend')}
                        </h3>
                        <Link href={href('/console/runs')} className={linkButtonClass}>
                            {t('overview.viewRuns', 'View')} ↗
                        </Link>
                    </div>
                    {data.callTrend.series.length === 0 ? (
                        <EmptyState
                            title={t('overview.noCallTrendTitle', 'No call trend yet')}
                            description={t(
                                'overview.noCallTrendDescription',
                                'Run an action to see daily service call volume.',
                            )}
                        />
                    ) : (
                        <>
                            <CallTrendChart data={data.callTrend} callCount={callCount} />
                            <div
                                className="mt-3 flex flex-wrap gap-x-4 gap-y-1 text-xs"
                                aria-label={t('overview.callTrendLegend', 'Services')}
                            >
                                {data.callTrend.series.map((series, index) => (
                                    <div key={series.service} className="flex items-center gap-1.5">
                                        <span
                                            className="inline-block h-2.5 w-2.5 rounded-sm"
                                            style={{ backgroundColor: seriesColors[index] ?? seriesColors[0] }}
                                        />
                                        <span>{series.name}</span>
                                        <strong>{callCount(series.total)}</strong>
                                    </div>
                                ))}
                            </div>
                        </>
                    )}
                </section>

                <section className={cardClass} aria-labelledby="overview-recent-title">
                    <div className="mb-3 flex items-center justify-between gap-2">
                        <h3 id="overview-recent-title" className="text-base font-medium">
                            {t('overview.recentCalls', 'Recent Calls')}
                        </h3>
                        <Link href={href('/console/runs')} className={linkButtonClass}>
                            {t('overview.viewRuns', 'View')} ↗
                        </Link>
                    </div>
                    {data.recentCalls.length === 0 ? (
                        <EmptyState
                            title={t('overview.noRecentCallsTitle', 'No recent calls')}
                            description={t(
                                'overview.noRecentCallsDescription',
                                'Run an action to see provider call counts.',
                            )}
                        />
                    ) : (
                        <ul className="divide-y divide-black/5 dark:divide-white/10">
                            {data.recentCalls.map((call) => (
                                <li key={call.service}>
                                    <Link
                                        href={`${href('/console/runs')}&service=${encodeURIComponent(call.service)}`}
                                        className="flex items-center justify-between gap-2 py-2 text-sm hover:underline"
                                    >
                                        <span className="flex min-w-0 items-center gap-2">
                                            <span
                                                aria-hidden="true"
                                                className="inline-flex h-7 w-7 shrink-0 items-center justify-center rounded-md bg-black/5 text-xs dark:bg-white/10"
                                            >
                                                ◉
                                            </span>
                                            <span className="flex min-w-0 flex-col">
                                                <strong className="truncate font-medium">{call.name}</strong>
                                                <span className="text-xs text-[#706f6c] dark:text-[#a1a1a0]">
                                                    {callCount(call.count)}
                                                </span>
                                            </span>
                                        </span>
                                        <span className="flex items-center gap-2 text-[#706f6c] dark:text-[#a1a1a0]">
                                            {call.count} <span aria-hidden="true">→</span>
                                        </span>
                                    </Link>
                                </li>
                            ))}
                        </ul>
                    )}
                </section>
            </div>
        </div>
    );
}

function EmptyState({ title, description }: { title: string; description: string }): ReactNode {
    return (
        <div className="rounded-md border border-dashed border-black/15 px-4 py-8 text-center dark:border-white/20">
            <p className="text-sm font-medium">{title}</p>
            <p className="mt-1 text-xs text-[#706f6c] dark:text-[#a1a1a0]">{description}</p>
        </div>
    );
}

function CallTrendChart({
    data,
    callCount,
}: {
    data: OverviewData['callTrend'];
    callCount: (count: number) => string;
}): ReactNode {
    const totals = data.days.map((day) => data.series.reduce((sum, item) => sum + Number(day[item.dataKey] ?? 0), 0));
    const max = Math.max(1, ...totals);

    return (
        <div role="img" aria-label="Daily calls by service" className="space-y-2">
            <div className="flex gap-2">
                <div className="flex w-6 flex-col justify-between text-right text-[10px] text-[#706f6c] dark:text-[#a1a1a0]">
                    <span>{max}</span>
                    <span>0</span>
                </div>
                <div className="relative flex h-36 flex-1 items-end gap-[2px] border-b border-black/15 dark:border-white/20">
                    {[0.25, 0.5, 0.75].map((ratio) => (
                        <span
                            key={ratio}
                            aria-hidden="true"
                            className="pointer-events-none absolute inset-x-0 border-t border-black/5 dark:border-white/10"
                            style={{ bottom: `${ratio * 100}%` }}
                        />
                    ))}
                    {data.days.map((day, index) => (
                        <div key={day.dateKey} className="flex h-full flex-1 flex-col justify-end" title={day.dateKey}>
                            {data.series.map((series, seriesIndex) => {
                                const count = Number(day[series.dataKey] ?? 0);
                                if (count === 0) return null;
                                return (
                                    <div
                                        key={series.service}
                                        title={`${day.dateKey} · ${series.name}: ${callCount(count)}`}
                                        className="w-full"
                                        style={{
                                            height: `${(count / max) * 100}%`,
                                            backgroundColor: seriesColors[seriesIndex] ?? seriesColors[0],
                                        }}
                                    />
                                );
                            })}
                            {totals[index] === 0 ? (
                                <span aria-hidden="true" className="h-[1px] w-full bg-black/10" />
                            ) : null}
                        </div>
                    ))}
                </div>
            </div>
            <div className="flex gap-2">
                <span className="w-6" />
                <div className="flex flex-1 justify-between text-[10px] text-[#706f6c] dark:text-[#a1a1a0]">
                    {data.days.map((day, index) => (
                        <span key={day.dateKey}>
                            {index % 5 === 0 || index === data.days.length - 1 ? day.tick : ''}
                        </span>
                    ))}
                </div>
            </div>
        </div>
    );
}
