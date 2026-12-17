import { Form, Head, Link, usePage } from '@inertiajs/react';

interface PendingUser {
    id: number;
    name: string;
    email: string;
    created_at: string;
}
interface ApprovalsProps {
    pendingUsers: PendingUser[];
}

export default function Approvals({ pendingUsers }: ApprovalsProps) {
    const page = usePage();
    const status = (page.props as { status?: string }).status;
    return (
        <>
            <Head title="Registration approvals" />
            <div className="min-h-screen bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="mx-auto w-full max-w-3xl rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                        Registration approvals
                    </h1>
                    <p className="mb-4 text-sm text-[#706f6c]">
                        Platform administrators only. Approving activates the account and creates its personal workspace
                        with an Owner membership.
                    </p>
                    {status ? (
                        <p role="status" className="mb-4 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                            {status}
                        </p>
                    ) : null}
                    {pendingUsers.length === 0 ? (
                        <p className="text-sm text-[#706f6c]">No accounts are waiting for approval.</p>
                    ) : (
                        <ul className="divide-y divide-black/5">
                            {pendingUsers.map((u) => (
                                <li key={u.id} className="flex items-center justify-between gap-4 py-3">
                                    <div>
                                        <p className="text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                                            {u.name}{' '}
                                            <span className="font-normal text-[#706f6c]">&lt;{u.email}&gt;</span>
                                        </p>
                                        <p className="text-xs text-[#706f6c]">Registered {u.created_at}</p>
                                    </div>
                                    <div className="flex gap-2">
                                        <Form method="post" action={`/admin/approvals/${u.id}/decide`}>
                                            {({ processing }) => (
                                                <>
                                                    <input type="hidden" name="decision" value="approve" />
                                                    <button
                                                        type="submit"
                                                        disabled={processing}
                                                        className="rounded-md bg-[#1b1b18] px-3 py-1.5 text-sm text-white disabled:opacity-50 dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                                                    >
                                                        Approve
                                                    </button>
                                                </>
                                            )}
                                        </Form>
                                        <Form method="post" action={`/admin/approvals/${u.id}/decide`}>
                                            {({ processing }) => (
                                                <>
                                                    <input type="hidden" name="decision" value="reject" />
                                                    <button
                                                        type="submit"
                                                        disabled={processing}
                                                        className="rounded-md border border-[#1b1b18]/15 px-3 py-1.5 text-sm disabled:opacity-50"
                                                    >
                                                        Reject
                                                    </button>
                                                </>
                                            )}
                                        </Form>
                                    </div>
                                </li>
                            ))}
                        </ul>
                    )}
                    <p className="mt-4 text-sm text-[#706f6c]">
                        <Link href="/dashboard" className="underline">
                            Back to dashboard
                        </Link>
                    </p>
                </main>
            </div>
        </>
    );
}
