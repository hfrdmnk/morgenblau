import { Input as InputPrimitive } from '@base-ui/react/input';
import type { ComponentProps } from 'react';

import { cn } from 'cn';

function Input({ className, type, ...props }: ComponentProps<'input'>) {
    return (
        <InputPrimitive
            type={type}
            data-slot="input"
            className={cn(
                'h-10 w-full min-w-0 rounded-md bg-input px-3 py-2 text-base placeholder:text-subtle-foreground disabled:pointer-events-none disabled:cursor-not-allowed disabled:opacity-45 aria-invalid:shadow-hairline-destructive md:pointer-fine:text-sm',
                className,
            )}
            {...props}
        />
    );
}

export { Input };
