import { usePage } from '@inertiajs/react';
import type { ReactNode } from 'react';

import { Link } from '@/components/ui/link';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { useAppProfile } from '@/hooks/use-app-profile';
import { storedPrivately } from '@/lib/private-storage';

function Hint({ centered = false, children }: { centered?: boolean; children: ReactNode }) {
    const hint = (
        <Text align={centered ? 'center' : undefined} size="xs" tone="subtle" wrap={centered ? 'balance' : 'pretty'}>
            {children}
        </Text>
    );
    return centered ? <Frame paddingTop="2xs">{hint}</Frame> : hint;
}

function AccountLink({ privately }: { privately: boolean }) {
    const profile = useAppProfile();
    const href = privately || !profile ? 'https://pds.ls/spaces' : `https://pds.ls/at://${profile.did}`;
    return (
        <Link href={href} rel="noopener noreferrer" target="_blank">
            account
            <Text as="span" visuallyHidden>
                {' '}
                (opens in a new tab)
            </Text>
        </Link>
    );
}

export function SourcesHint({
    centered = false,
    standardfeed = false,
}: {
    centered?: boolean;
    standardfeed?: boolean;
}) {
    const privately = storedPrivately(usePage().props.storage);
    if (standardfeed)
        return (
            <Hint centered={centered}>
                Anyone can see that you follow this publication, because standard.site has no private follows.
            </Hint>
        );
    if (privately === null) return null;
    return (
        <Hint centered={centered}>
            {privately ? (
                <>
                    Morgenblau stores your sources privately in your <AccountLink privately />. Nobody else can look
                    them up.
                </>
            ) : (
                <>
                    Morgenblau stores your sources publicly in your <AccountLink privately={false} /> for now, so anyone
                    can look them up.
                </>
            )}
        </Hint>
    );
}

export function ImportHint() {
    const privately = storedPrivately(usePage().props.storage);
    return (
        <Hint>
            {privately === true
                ? 'Imported sources are stored privately in your account, like any source you add. '
                : null}
            {privately === false
                ? 'Imported sources are stored publicly in your account for now, like any source you add. '
                : null}
            This doesn’t import newsletters or native standard.site subscriptions.
        </Hint>
    );
}

export function NewsletterHint() {
    const privately = storedPrivately(usePage().props.storage);
    return (
        <Hint>
            {privately
                ? 'Morgenblau keeps newsletters on its own server, not in your account.'
                : 'Newsletters are private. Morgenblau keeps them on its own server, not in your account.'}{' '}
            A newsletter shows up in Sources when its first issue arrives.
        </Hint>
    );
}
