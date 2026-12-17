import { Form, Head, Link, usePage } from '@inertiajs/react';

interface Workspace {
    id: number;
    name: string;
    slug: string;
    timezone: string;
}
interface DashboardProps {
    user: { id: number; name: string; email: string; status: string } | null;
    workspace: Workspace | null;
    workspaces: Workspace[];
    permissions: string[];
}

export default function Dashboard({ user, workspace, workspaces, permissions }: DashboardProps) {
    const page = usePage();
    const status = (page.props as { status?: string }).status;
    return (
        <>
            <Head title="Dashboard" />
            <div className="min-h-screen bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="mx-auto w-full max-w-3xl rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <div className="flex items-start justify-between gap-4">
                        <div>
                            <h1 className="text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                Welcome{user ? `, ${user.name}` : ''}
                            </h1>
                            <p className="mt-1 text-sm text-[#706f6c]">
                                {workspace ? (
                                    <>
                                        Current workspace: <strong>{workspace.name}</strong> ({workspace.timezone})
                                    </>
                                ) : (
                                    'You do not belong to any workspace yet.'
                                )}
                            </p>
                        </div>
                        <Form method="post" action="/logout">
                            {({ processing }) => (
                                <button
                                    type="submit"
                                    disabled={processing}
                                    className="rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50"
                                >
                                    Log out
                                </button>
                            )}
                        </Form>
                    </div>

                    {status ? (
                        <p
                            role="status"
                            className="mb-4 mt-4 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800"
                        >
                            {status}
                        </p>
                    ) : null}

                    {workspaces.length > 1 ? (
                        <section className="mt-6">
                            <h2 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                Switch workspace
                            </h2>
                            <div className="flex flex-wrap gap-2">
                                {workspaces.map((w) => (
                                    <Form key={w.id} method="post" action={`/workspaces/${w.id}/switch`}>
                                        {({ processing }) => (
                                            <button
                                                type="submit"
                                                disabled={processing || workspace?.id === w.id}
                                                className="rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50"
                                            >
                                                {w.name}
                                                {workspace?.id === w.id ? ' (current)' : ''}
                                            </button>
                                        )}
                                    </Form>
                                ))}
                            </div>
                        </section>
                    ) : null}

                    {workspace ? (
                        <section className="mt-6">
                            <h2 className="mb-2 text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                Your permissions in this workspace
                            </h2>
                            <p className="text-sm text-[#706f6c]">
                                {permissions.length > 0 ? permissions.join(', ') : 'No permissions granted.'}
                            </p>
                        </section>
                    ) : null}

                    <p className="mt-6 text-sm text-[#706f6c]">
                        <Link href="/" className="underline">
                            Home
                        </Link>
                    </p>
                </main>
            </div>
        </>
    );
}
