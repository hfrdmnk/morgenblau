import { submit } from '@/lib/inertia-submit';
import { LIBRARY_PROPS, newsletterSavePath, saveNewsletter, savePath, saveURL } from '@/lib/library';
import { toastMutationError } from '@/lib/mutation-toast';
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
            create: () => saveNewsletter(messageId, LIBRARY_PROPS),
            setTags: async (id, tags) => {
                await submit('patch', newsletterSavePath(id), { data: { tags }, only: LIBRARY_PROPS });
                return tags;
            },
            remove: (id) => submit('delete', newsletterSavePath(id), { only: LIBRARY_PROPS }),
        };
    }
    if (!entry.url) return null;
    const itemUrl = entry.url;
    const feedUrl = entry.source.feedUrl;
    return {
        create: () => saveURL(itemUrl, feedUrl, LIBRARY_PROPS),
        setTags: async (rkey, tags) =>
            (await submit('patch', savePath(rkey), { data: { tags }, only: LIBRARY_PROPS })).flash.saved?.tags ?? [],
        remove: (rkey) => submit('delete', savePath(rkey), { only: LIBRARY_PROPS }),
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

    function enqueue(request: () => Promise<void>, failure: string, retry: () => unknown): Promise<boolean> {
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
                toastMutationError(error, failure, () => void retry());
                return false;
            });
        queue = done.then(() => undefined);
        return done;
    }

    async function save(): Promise<boolean> {
        if (state.saved) return true;
        const savedAt = new Date().toISOString();
        set({ saved: true, tags: [], savedAt });
        return enqueue(
            async () => {
                if (id) return;
                id = await routes.create();
                confirmed = { saved: true, tags: [], savedAt };
            },
            'Couldn’t save this. Try again.',
            save,
        );
    }

    async function setTags(tags: string[]): Promise<boolean> {
        if (!state.saved) void save();
        set({ ...state, tags });
        return enqueue(
            async () => {
                if (!id) return;
                confirmed = { ...confirmed, saved: true, tags: await routes.setTags(id, tags) };
            },
            'Couldn’t save these tags. Try again.',
            () => setTags(tags),
        );
    }

    async function remove(): Promise<boolean> {
        if (!state.saved) return true;
        set({ saved: false, tags: [], savedAt: null });
        return enqueue(
            async () => {
                if (!id) return;
                await routes.remove(id);
                id = null;
                confirmed = { saved: false, tags: [], savedAt: null };
            },
            'Couldn’t remove this save. Try again.',
            remove,
        );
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
