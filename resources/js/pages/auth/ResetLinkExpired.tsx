import { Head, Link } from '@inertiajs/react';

export default function ResetLinkExpired() {
    return (
        <>
            <Head title="Link expired" />
            <div className="flex min-h-screen items-center justify-center bg-[#FDFDFC] p-6 dark:bg-[#0a0a0a]">
                <main className="w-full max-w-sm rounded-lg bg-white p-6 text-center shadow-[0px_12px_32px_-12px_rgba(0,0,0,0.1)] dark:bg-[#161615]">
                    <h1 className="mb-2 text-lg font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                        This reset link has expired
                    </h1>
                    <p className="mb-4 text-sm text-[#706f6c]">
                        Reset links are single-use and valid for 60 minutes. Request a new one to continue.
                    </p>
                    <Link href="/forgot-password" className="text-sm underline">
                        Request a new reset link
                    </Link>
                </main>
            </div>
        </>
    );
}
