import type { ReactNode } from 'react';

import { AppHeader } from '@/components/app-header';
import { ErrorBoundary } from '@/components/error-boundary';
import { AppShellLayout, Banner } from '@/components/ui/app-chrome';
import { Link } from '@/components/ui/link';
import { Text } from '@/design/text';
import { useAppLocation, useNavigationScrollRestoration } from '@/hooks/use-app-location';
import { useAppProfile } from '@/hooks/use-app-profile';
import { useCommands } from '@/hooks/use-commands';
import { useOnline } from '@/hooks/use-online';
import { useModeShortcuts } from '@/hooks/use-shortcuts';
import { GO_TO, type Command } from '@/lib/commands';
import { isAdminPath, PATHS } from '@/lib/paths';
import type { AppProfile } from '@/types/inertia';

const OFFLINE = 'You’re offline. Morgenblau shows what it loaded last.';

export function AppShell({ children }: { children: ReactNode }) {
    const profile = useAppProfile();
    const [location, navigate] = useAppLocation();
    const online = useOnline();
    useNavigationScrollRestoration();
    useModeShortcuts();
    useCommands(adminCommands(profile, navigate));

    return (
        <AppShellLayout>
            <Link href="#main" variant="skip">
                Skip to content
            </Link>
            {profile?.isAdmin && isAdminPath(location) ? (
                <Banner tone="admin">Admin only</Banner>
            ) : online ? null : (
                <Banner aria-hidden tone="quiet">
                    {OFFLINE}
                </Banner>
            )}
            <Text role="status" visuallyHidden>
                {online ? '' : OFFLINE}
            </Text>
            <AppHeader />
            <ErrorBoundary key={location}>{children}</ErrorBoundary>
        </AppShellLayout>
    );
}

function adminCommands(profile: AppProfile | null, navigate: (to: string) => void): Command[] {
    if (!profile?.isAdmin) return [];
    return [{ id: 'go:admin', group: GO_TO, label: 'Admin', keywords: ['usage'], run: () => navigate(PATHS.admin) }];
}
