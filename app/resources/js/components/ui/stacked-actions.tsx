import type { ReactNode } from 'react';

function StackedActions({ children }: { children: ReactNode }) {
    return (
        <div data-slot="stacked-actions" className="-ms-2.5 sm:ms-0">
            {children}
        </div>
    );
}

export { StackedActions };
