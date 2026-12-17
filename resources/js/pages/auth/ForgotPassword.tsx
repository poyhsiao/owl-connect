import { Form, Head, Link } from '@inertiajs/react';

import { AuthField, inputClass } from './fields';

export default function ForgotPassword() {
    return (
        <>
            <Head title="Forgot password" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Forgot password</h1>
                    <p className="mb-5 text-sm text-[#706f6c]">
                        Enter your email and we will send you a reset link if the account exists.
                    </p>
                    <Form method="post" action="/forgot-password" className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <AuthField id="email" label="Email" error={errors.email}>
                                    <input
                                        id="email"
                                        name="email"
                                        type="email"
                                        autoComplete="email"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
                                <button
                                    type="submit"
                                    disabled={processing}
                                    className="w-full rounded-md bg-[#1b1b18] px-4 py-2 text-sm font-medium text-white disabled:opacity-50 dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                                >
                                    Send reset link
                                </button>
                            </>
                        )}
                    </Form>
                    <p className="mt-4 text-sm text-[#706f6c]">
                        <Link href="/login" className="underline">
                            Back to log in
                        </Link>
                    </p>
                </main>
            </div>
        </>
    );
}
