import { Form, Head, usePage } from '@inertiajs/react';

export default function VerifyEmail() {
    const page = usePage();
    const status = (page.props as { status?: string }).status;
    return (
        <>
            <Head title="Verify your email" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 text-center shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-2 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Verify your email</h1>
                    <p className="mb-4 text-sm text-[#706f6c]">
                        We sent a verification link to your email address. Open it to continue.
                    </p>
                    {status ? (
                        <p role="status" className="mb-4 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                            {status}
                        </p>
                    ) : null}
                    <Form method="post" action="/email/verification-notification">
                        {({ processing }) => (
                            <button
                                type="submit"
                                disabled={processing}
                                className="rounded-md bg-[#1b1b18] px-4 py-2 text-sm font-medium text-white disabled:opacity-50 dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                            >
                                Resend verification email
                            </button>
                        )}
                    </Form>
                </main>
            </div>
        </>
    );
}
