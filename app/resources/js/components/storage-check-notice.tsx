import { useState } from 'react';
import { toast } from 'sonner';

import { AlertIcon } from '@/components/icons';
import { Button } from '@/components/ui/button';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';
import { describeMutationError } from '@/lib/api';
import type { DigestData } from '@/lib/digest';
import { submit } from '@/lib/inertia-submit';
import { PATHS } from '@/lib/paths';

export function StorageCheckNotice({ digest }: { digest: DigestData | undefined }) {
    const [pending, setPending] = useState(false);
    if (!digest?.storageCheckFailed) return null;
    const retry = () => {
        setPending(true);
        submit('post', PATHS.digestRefresh, { only: ['digest'] })
            .catch((error: unknown) => toast.error(describeMutationError(error, 'Couldn’t refresh your sources.')))
            .finally(() => setPending(false));
    };
    return (
        <Frame
            align="start"
            aria-label="Sources not refreshed"
            as="aside"
            background="muted"
            direction="row"
            gap="m"
            padding="xl"
            radius="xl"
        >
            <Frame paddingTop="3xs">
                <AlertIcon size="lg" tone="muted" />
            </Frame>
            <Frame gap="2xs">
                <Text weight="medium" wrap="pretty">
                    Your sources didn’t refresh
                </Text>
                <Text size="sm" tone="muted" wrap="pretty">
                    Morgenblau couldn’t reach the service that hosts your account.{' '}
                    <Button disabled={pending} onClick={retry} size="in-text" variant="link">
                        Try again
                    </Button>
                </Text>
            </Frame>
        </Frame>
    );
}
