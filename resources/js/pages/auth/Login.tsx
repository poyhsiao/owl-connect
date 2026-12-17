import { Form, Head, Link, usePage } from '@inertiajs/react';

import { AuthField, inputClass } from './fields';

interface LoginProps {
    errors?: Partial<Record<'email' | 'password', string>>;
}

export default function Login({ errors: initialErrors }: LoginProps = {}) {
    const page = usePage();
    const status = (page.props as { status?: string }).status;
    const errors = initialErrors ?? {};

    return (
        <>
            <Head title="Log in" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-1 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                        Log in to Owl Connect
                    </h1>
                    <p className="mb-5 text-sm text-[#706f6c]">Use your account email and password.</p>
                    {status ? (
                        <p role="status" className="mb-4 rounded-md bg-emerald-50 px-3 py-2 text-sm text-emerald-800">
                            {status}
                        </p>
                    ) : null}
                    <Form method="post" action="/login" className="space-y-4">
                        {({ errors: formErrors, processing }) => (
                            <>
                                <AuthField id="email" label="Email" error={formErrors.email ?? errors.email}>
                                    <input
                                        id="email"
                                        name="email"
                                        type="email"
                                        autoComplete="username"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
                                <AuthField
                                    id="password"
                                    label="Password"
                                    error={formErrors.password ?? errors.password}
                                >
                                    <input
                                        id="password"
                                        name="password"
                                        type="password"
                                        autoComplete="current-password"
                                        required
                                        className={inputClass}
                                    />
                                </AuthField>
                                <label className="flex items-center gap-2 text-sm text-[#706f6c]">
                                    <input type="checkbox" name="remember" value="1" /> Remember me
                                </label>
                                <button
                                    type="submit"
                                    disabled={processing}
                                    className="w-full rounded-md bg-[#1b1b18] px-4 py-2 text-sm font-medium text-white disabled:opacity-50 dark:bg-[#EDEDEC] dark:text-[#1b1b18]"
                                >
                                    Log in
                                </button>
                            </>
                        )}
                    </Form>
                    <p className="mt-4 text-sm text-[#706f6c]">
                        <Link href="/forgot-password" className="underline">
                            Forgot your password?
                        </Link>
                        {' · '}
                        <Link href="/register" className="underline">
                            Create an account
                        </Link>
                    </p>
                </main>
            </div>
        </>
    );
}
