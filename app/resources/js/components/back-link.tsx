import type { MouseEvent } from 'react';

import { ArrowRightIcon } from '@/components/icons';
import { Link } from '@/components/ui/link';
import { Text } from '@/design/text';

export function BackLink({
    href,
    label,
    title,
    keyShortcut,
    onClick,
}: {
    href: string;
    label: string;
    title?: string;
    keyShortcut?: string;
    onClick?: (event: MouseEvent) => void;
}) {
    return (
        <Link aria-keyshortcuts={keyShortcut} aria-label={title && label} href={href} onClick={onClick} variant="back">
            <ArrowRightIcon rotate={180} size="md" />
            <Text as="span" truncate>
                {title ?? label}
            </Text>
        </Link>
    );
}
