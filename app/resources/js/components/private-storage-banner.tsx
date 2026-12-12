import { usePage } from '@inertiajs/react';
import { useState } from 'react';
import { toast } from 'sonner';

import { LockIcon } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { Link } from '@/components/ui/link';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { PATHS } from '@/lib/paths';
import { BANNER_DISMISSED_KEY, OPEN_SWITCH_PARAM, SWITCH_TIME } from '@/lib/private-storage';

export function PrivateStorageBanner({ shown }: { shown: boolean }) {
    const { storage } = usePage().props;
    const [dismissed, setDismissed] = useState(() => localStorage.getItem(BANNER_DISMISSED_KEY) !== null);
    if (!shown || storage !== 'switchable' || dismissed) return null;
    const dismiss = () => {
        localStorage.setItem(BANNER_DISMISSED_KEY, new Date().toISOString());
        setDismissed(true);
        toast('You can make them private later in General settings.');
    };
    return (
        <Frame as="aside" aria-label="Private sources" background="muted" gap="l" padding="xl" radius="xl">
            <Frame align="start" direction="row" gap="m">
                <Frame paddingTop="3xs">
                    <LockIcon size="lg" tone="muted" />
                </Frame>
                <Frame gap="2xs">
                    <Text weight="medium" wrap="pretty">
                        Your sources and saved articles can be stored privately in your account now
                    </Text>
                    <Text size="sm" tone="muted" wrap="pretty">
                        {SWITCH_TIME}
                    </Text>
                </Frame>
            </Frame>
            <Frame direction="row" gap="s" paddingStart={{ base: 'none', sm: '3xl' }} wrap>
                <Button
                    nativeButton={false}
                    render={<Link href={`${PATHS.general}?${OPEN_SWITCH_PARAM}`} variant="plain" />}
                    variant="secondary"
                >
                    Let’s do it
                </Button>
                <Button onClick={dismiss} variant="ghost">
                    Not now
                </Button>
            </Frame>
        </Frame>
    );
}
