import { usePage } from '@inertiajs/react';
import { useEffect, type ReactNode } from 'react';
import { toast } from 'sonner';

import { CommandMenu } from '@/components/command-menu';
import { Toaster } from '@/components/ui/sonner';

export function AppRoot({ children }: { children: ReactNode }) {
    const { flash } = usePage();

    useEffect(() => {
        if (typeof flash.toast === 'string') toast.success(flash.toast);
    }, [flash]);

    return (
        <>
            {children}
            <CommandMenu />
            <Toaster />
        </>
    );
}
