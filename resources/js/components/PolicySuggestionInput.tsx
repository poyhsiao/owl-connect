import { useId, useState } from 'react';
import type { KeyboardEvent } from 'react';

type Props = {
    id?: string;
    value: string;
    suggestions: string[];
    placeholder: string;
    invalid?: boolean;
    onChange: (value: string) => void;
    onSubmit?: () => boolean;
};

const inputClass = 'w-full rounded-md border border-[#1b1b18]/15 px-2 py-1.5 font-mono text-sm disabled:opacity-50';

export default function PolicySuggestionInput({
    id,
    value,
    suggestions,
    placeholder,
    invalid = false,
    onChange,
    onSubmit,
}: Props) {
    const generatedId = useId();
    const listId = `${id ?? generatedId}-suggestions`;
    const [activeIndex, setActiveIndex] = useState(0);
    const [open, setOpen] = useState(false);
    const filtered = suggestions.filter((suggestion) => suggestion !== value);
    const listVisible = open && filtered.length > 0;

    function handleKeyDown(event: KeyboardEvent<HTMLInputElement>) {
        if (event.key === 'ArrowDown' && filtered.length > 0) {
            event.preventDefault();
            setOpen(true);
            setActiveIndex((index) => (index + 1) % filtered.length);
            return;
        }
        if (event.key === 'ArrowUp' && filtered.length > 0) {
            event.preventDefault();
            setOpen(true);
            setActiveIndex((index) => (index - 1 + filtered.length) % filtered.length);
            return;
        }
        if (event.key === 'Escape') {
            setOpen(false);
            return;
        }
        if (event.key !== 'Enter') {
            return;
        }
        if (listVisible && filtered[activeIndex]) {
            event.preventDefault();
            onChange(filtered[activeIndex]);
            setActiveIndex(0);
            setOpen(false);
            return;
        }
        if (onSubmit) {
            event.preventDefault();
            if (!onSubmit()) {
                return;
            }
            setOpen(false);
            event.currentTarget.blur();
        }
    }

    return (
        <div className="relative">
            <input
                id={id}
                className={inputClass}
                value={value}
                role="combobox"
                aria-autocomplete="list"
                aria-controls={listId}
                aria-expanded={listVisible}
                aria-activedescendant={listVisible ? `${listId}-${activeIndex}` : undefined}
                aria-invalid={invalid || undefined}
                placeholder={placeholder}
                autoComplete="off"
                spellCheck={false}
                onFocus={() => {
                    setActiveIndex(0);
                    setOpen(true);
                }}
                onBlur={() => setOpen(false)}
                onChange={(event) => {
                    onChange(event.target.value);
                    setActiveIndex(0);
                    setOpen(true);
                }}
                onKeyDown={handleKeyDown}
            />
            {listVisible ? (
                <div
                    className="absolute z-10 mt-1 max-h-60 w-full overflow-y-auto rounded-md border border-black/10 bg-white py-1 shadow-lg dark:bg-[#161615]"
                    id={listId}
                    role="listbox"
                >
                    {filtered.map((suggestion, index) => (
                        <button
                            id={`${listId}-${index}`}
                            key={suggestion}
                            type="button"
                            role="option"
                            aria-selected={index === activeIndex}
                            className={
                                index === activeIndex
                                    ? 'block w-full px-2 py-1 text-left font-mono text-xs text-[#1b1b18] underline dark:text-[#EDEDEC]'
                                    : 'block w-full px-2 py-1 text-left font-mono text-xs'
                            }
                            onPointerDown={(event) => event.preventDefault()}
                            onPointerMove={() => setActiveIndex(index)}
                            onClick={() => {
                                onChange(suggestion);
                                setActiveIndex(0);
                                setOpen(false);
                            }}
                        >
                            {suggestion}
                        </button>
                    ))}
                </div>
            ) : null}
        </div>
    );
}
