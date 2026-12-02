import { toast } from 'sonner';

import { api, describeMutationError } from '@/lib/api';
import { submit } from '@/lib/inertia-submit';
import { newsletterSavePath, saveNewsletter } from '@/lib/library';
import type { ReaderEntry } from '@/lib/reader';

type SaveState = { saved: boolean; tags: string[]; savedAt: string | null };
export type EntrySave = NonNullable<ReturnType<typeof createEntrySave>>;

type SaveRoutes = {
    create: () => Promise<string | null>;
    setTags: (id: string, tags: string[]) => Promise<string[]>;
    remove: (id: string) => Promise<unknown>;
};

function saveRoutes(entry: ReaderEntry): SaveRoutes | null {
    if (entry.newsletter) {
        const { messageId } = entry.newsletter;
        return {
            create: () => saveNewsletter(messageId),
            setTags: async (id, tags) => {
                await submit('patch', newsletterSavePath(id), { data: { tags } });
                return tags;
            },
            remove: (id) => submit('delete', newsletterSavePath(id)),
        };
    }
    if (!entry.url) return null;
    const body = { itemUrl: entry.url, feedUrl: entry.source.feedUrl };
    const path = (rkey: string) => `/api/saves/${encodeURIComponent(rkey)}`;
    return {
        create: async () => (await api<{ rkey?: string }>('/api/saves', { method: 'POST', body })).rkey ?? null,
        setTags: async (rkey, tags) =>
            (await api<{ tags?: string[] }>(path(rkey), { method: 'PATCH', body: { tags } })).tags ?? [],
        remove: (rkey) => api(path(rkey), { method: 'DELETE' }),
    };
}

export function createEntrySave(entry: ReaderEntry) {
    const found = saveRoutes(entry);
    if (!found) return null;
    const routes = found;
    let id = entry.savedState?.id ?? entry.savedState?.rkey ?? null;
    let confirmed: SaveState = {
        saved: Boolean(id),
        tags: entry.savedState?.tags ?? [],
        savedAt: entry.savedState?.savedAt ?? null,
    };
    let state = confirmed;
    let queue = Promise.resolve();
    const listeners = new Set<() => void>();

    function set(next: SaveState) {
        state = next;
        listeners.forEach((listener) => listener());
    }

    let generation = 0;

    function enqueue(request: () => Promise<void>, failure: string): Promise<boolean> {
        const queuedIn = generation;
        const done = queue
            .then(async () => {
                if (queuedIn !== generation) return false;
                await request();
                return true;
            })
            .catch((error: unknown) => {
                generation += 1;
                set(confirmed);
                toast.error(describeMutationError(error, failure));
                return false;
            });
        queue = done.then(() => undefined);
        return done;
    }

    async function save() {
        if (state.saved) return true;
        const savedAt = new Date().toISOString();
        set({ saved: true, tags: [], savedAt });
        return enqueue(async () => {
            if (id) return;
            id = await routes.create();
            confirmed = { saved: true, tags: [], savedAt };
        }, 'Couldn’t save this. Try again.');
    }

    async function setTags(tags: string[]) {
        if (!state.saved) void save();
        set({ ...state, tags });
        return enqueue(async () => {
            if (!id) return;
            confirmed = { ...confirmed, saved: true, tags: await routes.setTags(id, tags) };
        }, 'Couldn’t save these tags. Try again.');
    }

    async function remove() {
        if (!state.saved) return true;
        set({ saved: false, tags: [], savedAt: null });
        return enqueue(async () => {
            if (!id) return;
            await routes.remove(id);
            id = null;
            confirmed = { saved: false, tags: [], savedAt: null };
        }, 'Couldn’t remove this save. Try again.');
    }

    return {
        get: () => state,
        subscribe(listener: () => void) {
            listeners.add(listener);
            return () => {
                listeners.delete(listener);
            };
        },
        save,
        setTags,
        remove,
    };
}
