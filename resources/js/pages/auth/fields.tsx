import type { FormEventHandler } from 'react';

// Small shared field renderer keeps auth pages consistent without a UI kit.
export function AuthField({
    id,
    label,
    error,
    children,
}: {
    id: string;
    label: string;
    error?: string;
    children: React.ReactNode;
}) {
    return (
        <div>
            <label htmlFor={id} className="mb-1 block text-sm font-medium text-[#1b1b18]">
                {label}
            </label>
            {children}
            {error ? <p className="mt-1 text-sm text-red-600">{error}</p> : null}
        </div>
    );
}

export const inputClass =
    'w-full rounded-md border border-[#1b1b18]/15 bg-white px-3 py-2 text-sm text-[#1b1b18] outline-none focus:border-[#F53003]';

export function handleSubmit(handler: FormEventHandler<HTMLFormElement>): FormEventHandler<HTMLFormElement> {
    return handler;
}
