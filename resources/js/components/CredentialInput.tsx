export type CredentialField = {
    key: string;
    label: string;
    inputType?: string;
    required?: boolean;
    secret?: boolean;
    placeholder?: string;
    description?: string;
    defaultValue?: string;
};

type CredentialInputProps = {
    field: CredentialField;
    value: string;
    name: string;
    onChange: (value: string) => void;
};

const inputClass =
    'w-full rounded-md border border-[#1b1b18]/15 bg-transparent px-2 py-1.5 text-sm text-[#1b1b18] dark:border-white/20 dark:bg-black/20 dark:text-[#EDEDEC] disabled:opacity-50';

export default function CredentialInput({ field, value, name, onChange }: CredentialInputProps) {
    const label = field.label || field.key;
    const multiline = field.inputType === 'textarea' || field.inputType === 'json';

    return (
        <label className="block space-y-1">
            <span className="block text-sm font-medium text-[#1b1b18] dark:text-[#EDEDEC]">
                {label}
                {field.required ? ' *' : ''}
            </span>
            {multiline ? (
                <textarea
                    name={name}
                    className={`${inputClass} min-h-24 resize-y font-mono text-xs leading-relaxed`}
                    value={value}
                    placeholder={field.placeholder}
                    onChange={(event) => onChange(event.target.value)}
                    required={field.required}
                    spellCheck={false}
                />
            ) : (
                <input
                    name={name}
                    type={field.secret || field.inputType === 'password' ? 'password' : 'text'}
                    className={inputClass}
                    value={value}
                    placeholder={field.placeholder}
                    onChange={(event) => onChange(event.target.value)}
                    required={field.required}
                />
            )}
            {field.description ? <small className="block text-xs text-[#706f6c]">{field.description}</small> : null}
        </label>
    );
}
