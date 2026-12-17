import { Form, Head, Link } from '@inertiajs/react';

import { AuthField, inputClass } from './fields';

export default function Register() {
    return (
        <>
            <Head title="Register" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">Create your account</h1>
                    <p className="mb-5 text-sm text-[#706f6c]">
                        New accounts are reviewed by an administrator before they can sign in. You will create your
                        first workspace after approval.
                    </p>
                    <Form method="post" action="/register" className="space-y-4">
                        {({ errors, processing }) => (
                            <>
                                <AuthField id="name" label="Name" error={errors.name}>
                                    <input
                                        id="name"
                                        name="name"
                                        type="text"
                                        autoComplete="name"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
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
                                <AuthField id="password" label="Password" error={errors.password}>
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
                                    label="Confirm password"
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
                                    Register
                                </button>
                            </>
                        )}
                    </Form>
                    <p className="mt-4 text-sm text-[#706f6c]">
                        Already have an account?{' '}
                        <Link href="/login" className="underline">
                            Log in
                        </Link>
                    </p>
                </main>
            </div>
        </>
    );
}
