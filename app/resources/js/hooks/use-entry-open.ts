import { useEffect } from 'react';

import { api } from '@/lib/api';
import { PATHS } from '@/lib/paths';
import type { ReaderEntry } from '@/lib/reader';

const OPEN_AFTER_MS = 10_000;

function markOpened(entry: ReaderEntry): Promise<unknown> {
    const url = entry.newsletter
        ? `${PATHS.newsletterMessages}/${encodeURIComponent(entry.newsletter.messageId)}/open`
        : `${PATHS.entry}/${encodeURIComponent(entry.entrySlug)}/open`;
    return api(url, { method: 'POST' });
}

export function useEntryOpen(entry: ReaderEntry, live: boolean) {
    useEffect(() => {
        if (!live) return;
        const timer = setTimeout(() => {
            void markOpened(entry).catch(() => {});
        }, OPEN_AFTER_MS);
        return () => clearTimeout(timer);
    }, [entry, live]);
}
