import { submit } from '@/lib/inertia-submit';

export type LibraryView = 'recent' | 'everything';

export const RECENT_SIZE = 10;

export function libraryView(search: string): LibraryView {
    return new URLSearchParams(search).get('view') === 'everything' ? 'everything' : 'recent';
}

export type LibrarySort = 'title' | 'site' | 'time';

export function librarySort(search: string): LibrarySort {
    const sort = new URLSearchParams(search).get('sort');
    return sort === 'site' || sort === 'time' ? sort : 'title';
}

export type LibrarySource = {
    kind?: string;
    id?: string;
    rkey?: string;
    title: string | null;
    siteUrl?: string | null;
    feedUrl?: string;
    faviconUrl?: string | null;
};

type SaveFields = {
    createdAt: string;
    title?: string;
    entrySlug?: string;
    tags?: string[];
    minutes?: number;
};

export type LibrarySave =
    | (SaveFields & {
          kind?: undefined;
          rkey: string;
          itemUrl: string;
          targetUrl?: string;
          feedUrl?: string;
          contentType?: string;
          source?: LibrarySource;
      })
    | (SaveFields & { kind: 'newsletter'; id: string; messageId: string; source: LibrarySource });

export function saveKey(save: LibrarySave): string {
    return save.kind === 'newsletter' ? `newsletter:${save.id}` : `url:${save.rkey}`;
}

export const LIBRARY_PROPS = ['saves'];

export function deleteSave(save: LibrarySave): Promise<unknown> {
    if (save.kind === 'newsletter') return submit('delete', newsletterSavePath(save.id), { only: LIBRARY_PROPS });
    return submit('delete', savePath(save.rkey), { only: LIBRARY_PROPS });
}

export async function saveAgain(save: LibrarySave): Promise<void> {
    if (save.kind === 'newsletter') {
        const id = await saveNewsletter(save.messageId, LIBRARY_PROPS);
        if (id && save.tags?.length)
            await submit('patch', newsletterSavePath(id), { data: { tags: save.tags }, only: LIBRARY_PROPS });
        return;
    }
    const rkey = await saveURL(save.itemUrl, save.feedUrl, LIBRARY_PROPS);
    if (rkey && save.tags?.length)
        await submit('patch', savePath(rkey), { data: { tags: save.tags }, only: LIBRARY_PROPS });
}

export function savePath(rkey: string): string {
    return `/saves/${encodeURIComponent(rkey)}`;
}

export async function saveURL(itemUrl: string, feedUrl: string | undefined, only?: string[]): Promise<string | null> {
    const page = await submit('post', '/saves', { data: { itemUrl, feedUrl }, only });
    return page.flash.saved?.rkey ?? null;
}

export function newsletterSavePath(id: string): string {
    return `/newsletter-saves/${encodeURIComponent(id)}`;
}

export async function saveNewsletter(messageId: string, only?: string[]): Promise<string | null> {
    const page = await submit('post', '/newsletter-saves', { data: { messageId }, only });
    return page.flash.newsletterSaveId ?? null;
}

export function saveTitle(save: LibrarySave): string {
    return save.title || 'Untitled';
}

export function saveHost(save: LibrarySave): string | null {
    if (save.kind === 'newsletter') return null;
    try {
        return new URL(save.itemUrl).hostname.replace(/^www\./, '');
    } catch {
        return save.itemUrl;
    }
}

export function saveSourceLabel(save: LibrarySave): string {
    return save.source?.title || saveHost(save) || 'Newsletter';
}

export const fold = (text: string) => text.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase();

const tagKey = (tag: string) => fold(tag).trim().replace(/\s+/gu, ' ');

type ParsedQuery = { tags: string[]; words: string[] };

function parseQuery(query: string, vocabulary: Set<string>): ParsedQuery {
    const tokens = fold(query).split(/\s+/u).filter(Boolean);
    const parsed: ParsedQuery = { tags: [], words: [] };
    for (let start = 0; start < tokens.length; start++) {
        if (!tokens[start].startsWith('#')) {
            parsed.words.push(tokens[start]);
            continue;
        }
        const tagUntil = (end: number) =>
            tokens
                .slice(start, end + 1)
                .join(' ')
                .slice(1);
        let end = start;
        for (let next = start + 1; next < tokens.length; next++) if (vocabulary.has(tagUntil(next))) end = next;
        const tag = tagUntil(end);
        if (tag) parsed.tags.push(tag);
        start = end;
    }
    return parsed;
}

const vocabularyOf = (saves: LibrarySave[]) => new Set(saves.flatMap((save) => (save.tags ?? []).map(tagKey)));

function matchesQuery(save: LibrarySave, query: ParsedQuery): boolean {
    const tags = (save.tags ?? []).map(tagKey);
    const text = fold([saveTitle(save), saveSourceLabel(save), saveHost(save) ?? '', ...(save.tags ?? [])].join(' '));
    return query.words.every((word) => text.includes(word)) && query.tags.every((tag) => tags.includes(tag));
}

export function searchSaves(saves: LibrarySave[], query: string): LibrarySave[] {
    const parsed = parseQuery(query, vocabularyOf(saves));
    return saves.filter((save) => matchesQuery(save, parsed));
}

const collator = new Intl.Collator(undefined, { sensitivity: 'base', numeric: true });

const TAG_DRAFT = /(^|\s)#([^#]*)$/u;

export function tagSuggestions(saves: LibrarySave[], query: string): string[] {
    const draft = TAG_DRAFT.exec(query);
    if (!draft) return [];
    const before = parseQuery(query.slice(0, draft.index), vocabularyOf(saves));
    const prefix = fold(draft[2]).replace(/\s+/gu, ' ');
    const chosen = new Set(before.tags);
    const counts = new Map<string, { tag: string; count: number }>();
    for (const save of saves) {
        if (!matchesQuery(save, before)) continue;
        for (const tag of save.tags ?? []) {
            const key = tagKey(tag);
            if (!key.startsWith(prefix) || chosen.has(key)) continue;
            const seen = counts.get(key);
            counts.set(key, { tag: seen?.tag ?? tag, count: (seen?.count ?? 0) + 1 });
        }
    }
    const typed = (key: string) => Number(key === prefix);
    return [...counts]
        .sort(
            ([aKey, a], [bKey, b]) => typed(bKey) - typed(aKey) || b.count - a.count || collator.compare(a.tag, b.tag),
        )
        .map(([, { tag }]) => tag);
}

export function completeTag(query: string, tag: string): string {
    return query.replace(TAG_DRAFT, (_, space: string) => `${space}#${tag} `);
}

export function groupSaves(
    saves: LibrarySave[],
    sort: LibrarySort,
    now = new Date(),
): Array<{ title: string; saves: LibrarySave[] }> {
    const sorted =
        sort === 'title'
            ? [...saves].sort((a, b) => collator.compare(saveTitle(a), saveTitle(b)))
            : sort === 'site'
              ? [...saves].sort((a, b) => collator.compare(saveSourceLabel(a), saveSourceLabel(b)))
              : saves;
    const key = (save: LibrarySave) => {
        if (sort === 'site') return saveSourceLabel(save);
        if (sort === 'time') return monthLabel(save.createdAt, now);
        const first = saveTitle(save).normalize('NFD').charAt(0).toLocaleUpperCase();
        return /\p{L}/u.test(first) ? first : '#';
    };
    const groups = new Map<string, LibrarySave[]>();
    for (const save of sorted) groups.set(key(save), [...(groups.get(key(save)) ?? []), save]);
    return [...groups].map(([title, saves]) => ({ title, saves }));
}

const monthOnly = new Intl.DateTimeFormat(undefined, { month: 'long' });
const monthAndYear = new Intl.DateTimeFormat(undefined, { month: 'long', year: 'numeric' });

function monthLabel(createdAt: string, now: Date): string {
    const saved = new Date(createdAt);
    return (saved.getFullYear() === now.getFullYear() ? monthOnly : monthAndYear).format(saved);
}

const DAY = 24 * 60 * 60 * 1000;
const sameYear = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short' });
const otherYear = new Intl.DateTimeFormat(undefined, { day: 'numeric', month: 'short', year: 'numeric' });

export function savedLabel(createdAt: string, now = new Date()): string {
    const saved = new Date(createdAt);
    const midnight = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
    const days = Math.ceil((midnight - saved.getTime()) / DAY);
    if (days <= 0) return 'Today';
    if (days === 1) return 'Yesterday';
    if (days < 7) return `${days} days ago`;
    return (saved.getFullYear() === now.getFullYear() ? sameYear : otherYear).format(saved);
}

export function savedPhrase(savedAt: string, now = new Date()): string {
    const label = savedLabel(savedAt, now);
    if (label === 'Today' || label === 'Yesterday') return `Saved to your Library ${label.toLowerCase()}`;
    if (label.endsWith(' ago')) return `Saved to your Library ${label}`;
    return `Saved to your Library on ${label}`;
}
