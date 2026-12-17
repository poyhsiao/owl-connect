import { Form, Head } from '@inertiajs/react';

import { AuthField, inputClass } from './fields';

interface ResetProps {
    token: string;
    email: string;
}

export default function ResetPassword({ token, email }: ResetProps) {
    return (
        <>
            <Head title="Reset password" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Reset password</h1>
                    <p className="mb-5 text-sm text-[#706f6c]">Choose a new password for {email}.</p>
                    <Form method="post" action="/reset-password" className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <input type="hidden" name="token" value={token} />
                                <AuthField id="email" label="Email" error={errors.email}>
                                    <input
                                        id="email"
                                        name="email"
                                        type="email"
                                        value={email}
                                        readOnly
                                        autoComplete="username"
                                        className={inputClass}
                                    />
                                </AuthField>
                                <AuthField id="password" label="New password" error={errors.password}>
                                    <input
                                        id="password"
                                        name="password"
                                        type="password"
                                        autoComplete="new-password"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
                                <AuthField
                                    id="password_confirmation"
                                    label="Confirm new password"
                                    error={errors.password_confirmation}
                                >
                                    <input
                                        id="password_confirmation"
                                        name="password_confirmation"
                                        type="password"
                                        autoComplete="new-password"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
                                <button
                                    type="submit"
                                    disabled={processing}
                                    className="w-full rounded-md bg-[#1b1b18] px-4 py-2 text-sm font-medium text-white disabled:opacity-50 dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                                >
                                    Reset password
                                </button>
                            </>
                        )}
                    </Form>
                </main>
            </div>
        </>
    );
}
