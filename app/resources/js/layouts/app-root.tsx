import { router, usePage } from '@inertiajs/react';
import { useEffect, type ReactNode } from 'react';
import { toast } from 'sonner';

import { CommandMenu } from '@/components/command-menu';
import { ExternalLinkIcon } from '@/components/icons';
import { Toaster, ToastAction } from '@/components/ui/sonner';
import { Frame } from '@/design/frame';
import { EXTERNAL_ICON_ID } from '@/lib/reader';

const UNREACHABLE = 'unreachable';

export function AppRoot({ children }: { children: ReactNode }) {
    const { flash } = usePage();

    useEffect(() => {
        if (typeof flash.toast === 'string') toast.success(flash.toast);
    }, [flash]);

    useEffect(() => {
        let latest: { method: string; url: URL } | undefined;
        const stopStarts = router.on('start', (event) => {
            latest = event.detail.visit;
        });
        const stopFailures = router.on('networkError', (event) => {
            event.preventDefault();
            const failed = latest;
            toast.error('Morgenblau couldn’t be reached. Check your connection and try again.', {
                id: UNREACHABLE,
                duration: Infinity,
                action:
                    failed?.method === 'get' ? (
                        <ToastAction
                            id={UNREACHABLE}
                            onClick={() => router.visit(failed.url.href, { preserveScroll: true })}
                        >
                            Try again
                        </ToastAction>
                    ) : undefined,
            });
        });
        const stopRecoveries = router.on('success', () => toast.dismiss(UNREACHABLE));
        return () => {
            stopStarts();
            stopFailures();
            stopRecoveries();
        };
    }, []);

    return (
        <>
            {children}
            <CommandMenu />
            <Toaster />
            <Frame hidden>
                <ExternalLinkIcon id={EXTERNAL_ICON_ID} mode="raw" />
            </Frame>
        </>
    );
}
