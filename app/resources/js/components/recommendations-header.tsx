import type { ReactNode } from 'react';

import { PersonAvatar } from '@/components/person-avatar';
import { Frame } from '@/design/frame';
import { Text } from '@/design/text';

export function RecommendationsHeader({
    level,
    title,
    description,
    did,
    handle,
    avatar,
    note,
    actions,
    identityOnPhones = true,
}: {
    level: 'h1' | 'h2';
    title: string;
    description?: string;
    did: string;
    handle: string;
    avatar: string | null;
    note?: ReactNode;
    actions: ReactNode;
    identityOnPhones?: boolean;
}) {
    return (
        <Frame as="header" gap="xl">
            <Frame gap="m">
                <Text as={level} break="words" size="3xl" tracking="tight" weight="medium" wrap="balance">
                    {title}
                </Text>
                {description?.trim() ? (
                    <Text tone="muted" wrap="pretty">
                        {description}
                    </Text>
                ) : null}
                <Frame
                    align="center"
                    direction="row"
                    display={identityOnPhones ? 'flex' : { base: 'none', sm: 'flex' }}
                    gap="s"
                    wrap
                >
                    <PersonAvatar seed={did} size="xs" src={avatar} />
                    <Text size="sm" tone="muted">
                        @{handle}
                    </Text>
                    {note}
                </Frame>
            </Frame>
            {actions}
        </Frame>
    );
}
