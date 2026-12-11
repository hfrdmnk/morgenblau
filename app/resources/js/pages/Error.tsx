import type { LayoutCallback } from '@inertiajs/react';

import { EmptyState, ErrorState } from '@/components/status-state';
import { Button } from '@/components/ui/button';
import { Link } from '@/components/ui/link';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppProfile } from '@/hooks/use-app-profile';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { AppRoot } from '@/layouts/app-root';
import { AppShell } from '@/layouts/app-shell';
import { PATHS } from '@/lib/paths';

type ErrorProps = {
    error: {
        status: number;
        message: string;
    };
};

export default function Error({ error }: ErrorProps) {
    const signedIn = useAppProfile() !== null;
    if (error.status !== 404) return <Broken />;
    return signedIn ? (
        <NotFound />
    ) : (
        <Frame align="center">
            <NotFound />
        </Frame>
    );
}

const layout: LayoutCallback = (props) => (props.auth.user ? [AppRoot, AppShell] : [AppRoot]);
Error.layout = layout;

function NotFound() {
    useDocumentTitle('Page not found');
    return (
        <Frame as="main" id="main" maxWidth="3xl" paddingX={{ base: 'xl', sm: '3xl' }} width="full">
            <Text as="h1" visuallyHidden>
                Page not found
            </Text>
            <EmptyState
                symbol="loop"
                title="Page not found"
                description="This address doesn’t lead to anything in Morgenblau."
                action={
                    <Button
                        render={<Link href={PATHS.digest} variant="plain" />}
                        nativeButton={false}
                        variant="secondary"
                    >
                        Go to the digest
                    </Button>
                }
            />
        </Frame>
    );
}

function Broken() {
    useDocumentTitle('Page couldn’t be shown');
    return (
        <Frame align="center" as="main" id="main" justify="center" minHeight="screen">
            <ErrorState
                title="This page couldn’t be shown"
                description="Something on this page broke while loading. Reloading usually fixes it."
                action={
                    <Button variant="secondary" onClick={() => window.location.reload()}>
                        Reload page
                    </Button>
                }
            />
        </Frame>
    );
}
