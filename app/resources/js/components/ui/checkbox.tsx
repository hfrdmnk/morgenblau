import { Checkbox as CheckboxPrimitive } from '@base-ui/react/checkbox';
import type { ReactNode } from 'react';

import { CheckIcon } from '@/components/icons';

function CheckboxRow({
    children,
    ...props
}: Omit<CheckboxPrimitive.Root.Props, 'className' | 'style' | 'children'> & { children: ReactNode }) {
    return (
        <CheckboxPrimitive.Root
            data-slot="checkbox-row"
            className="group -mx-3 -my-2 flex w-bleed-3 cursor-pointer items-center gap-4 sm:gap-3 rounded-lg px-3 py-2 text-left transition-[background-color] duration-(--motion-duration-fast) hover:bg-secondary-soft focus-visible:outline-2 focus-visible:outline-ring data-disabled:cursor-not-allowed data-disabled:hover:bg-transparent"
            {...props}
        >
            <span className="min-w-0 flex-1">{children}</span>
            <span
                aria-hidden="true"
                className="flex size-6 shrink-0 items-center justify-center rounded-md bg-input sm:size-5 sm:rounded-sm text-primary-foreground shadow-hairline-ring transition-[background-color] duration-(--motion-duration-fast) group-data-checked:bg-primary group-data-checked:shadow-none group-data-disabled:opacity-45"
            >
                <CheckboxPrimitive.Indicator className="flex">
                    <CheckIcon size="md" />
                </CheckboxPrimitive.Indicator>
            </span>
        </CheckboxPrimitive.Root>
    );
}

export { CheckboxRow };
