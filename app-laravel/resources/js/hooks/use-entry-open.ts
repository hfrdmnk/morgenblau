import { useEffect } from 'react';

import { api } from '@/lib/api';
import type { ReaderEntry } from '@/lib/reader';

const OPEN_AFTER_MS = 10_000;

function openPath(entry: ReaderEntry): string {
    return entry.newsletter
        ? `/api/newsletters/messages/${encodeURIComponent(entry.newsletter.messageId)}/open`
        : `/api/entries/${encodeURIComponent(entry.entrySlug)}/open`;
}

export function useEntryOpen(entry: ReaderEntry, live: boolean) {
    useEffect(() => {
        if (!live) return;
        const timer = setTimeout(() => {
            void api(openPath(entry), { method: 'POST' }).catch(() => {});
        }, OPEN_AFTER_MS);
        return () => clearTimeout(timer);
    }, [entry, live]);
}
