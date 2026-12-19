import { parseDigestDate, toDateKey } from '@/lib/digest-dates';
import { librarySort, libraryView, type LibrarySave, type LibrarySort, type LibraryView } from '@/lib/library';

export const PATHS = {
    login: '/login',
    digest: '/',
    catchup: '/catchup',
    library: '/library',
    sources: '/sources',
    settings: '/settings',
    general: '/settings/general',
    import: '/settings/import',
    export: '/settings/export',
    entry: '/entry',
    admin: '/admin',
    oauthLogin: '/oauth/login',
    oauthLogout: '/oauth/logout',
    devLogin: '/__dev/login',
    sourceFeeds: '/sources/feeds',
    sourceTags: '/sources/tags',
    sourceCandidates: '/sources/candidates',
    sourcePreviews: '/sources/previews',
    articlePreview: '/sources/previews/article',
    siteProfile: '/sources/profile',
    sourceImport: '/sources/import',
    importPrepare: '/sources/import/prepare',
    importPrivate: '/sources/import/private',
    newsletterSources: '/sources/newsletters',
    recommendations: '/sources/recommendations',
    webSources: '/web-sources',
    saves: '/saves',
    saveTags: '/saves/tags',
    newsletterMessages: '/newsletters/messages',
    entryImages: '/api/entries',
    digestRefresh: '/digest/refresh',
    feedback: '/feedback',
    publicFollowing: '/settings/public-following',
    privateStorage: '/settings/private-storage',
    opmlExport: '/settings/export.opml',
} as const;

export const APP_MODES = [
    { label: 'Digest', href: PATHS.digest, shortcut: 'Shift+D' },
    { label: 'Sources', href: PATHS.sources, shortcut: 'Shift+S' },
    { label: 'Library', href: PATHS.library, shortcut: 'Shift+L' },
] as const;

export const SETTINGS_PAGES = [
    { label: 'General', href: PATHS.general, shortcut: ',' },
    { label: 'Import', href: PATHS.import, shortcut: 'Shift+I' },
    { label: 'Export', href: PATHS.export, shortcut: 'Shift+E' },
] as const;

const PAGES: Array<[RegExp, string]> = [
    [/^\/$/, 'Digest/Index'],
    [/^\/catchup$/, 'Digest/Catchup'],
    [/^\/library$/, 'Library/Index'],
    [/^\/sources$/, 'Sources/Index'],
    [/^\/sources\/newsletters\/(?<id>[^/]+)$/, 'Sources/Newsletter'],
    [/^\/sources\/(?<rkey>[^/]+)$/, 'Sources/Show'],
    [/^\/entry\/(?<slug>[^/]+)$/, 'Entries/Show'],
    [/^\/settings(?:\/general)?$/, 'Settings/General'],
    [/^\/settings\/import$/, 'Settings/Import'],
    [/^\/settings\/export$/, 'Settings/Export'],
    [/^\/admin$/, 'Admin/Index'],
    [/^\/user\/(?<did>did:[^/]+)\/recommendations$/, 'Recommendations/Show'],
];

export function recommendationsHref(did: string): string {
    return `/user/${did}/recommendations`;
}

export function loginHref(landing: string): string {
    return `${PATHS.login}?${new URLSearchParams({ return: landing })}`;
}

export function pageAt(path: string): { component: string; params: Record<string, string> } | null {
    for (const [pattern, component] of PAGES) {
        const match = pattern.exec(path);
        if (!match) continue;
        const params = Object.entries(match.groups ?? {}).map(([key, value]) => [key, decodeURIComponent(value)]);
        return { component, params: Object.fromEntries(params) };
    }
    return null;
}

export function appMode(path: string) {
    return APP_MODES.find(({ href }) =>
        href === PATHS.digest ? path === href || path === PATHS.catchup : path === href || path.startsWith(`${href}/`),
    );
}

export function isSettingsPath(path: string): boolean {
    return path === PATHS.settings || path.startsWith(`${PATHS.settings}/`);
}

export function isAdminPath(path: string): boolean {
    return path === PATHS.admin || path.startsWith(`${PATHS.admin}/`);
}

export function isAccountMenuPath(path: string): boolean {
    return isSettingsPath(path) || isAdminPath(path);
}

export const SOURCES_VIEWS = [
    { label: 'Feeds', view: 'feeds' },
    { label: 'Newsletters', view: 'newsletters' },
    { label: 'Recommendations', view: 'recommendations' },
] as const;

export type SourcesView = (typeof SOURCES_VIEWS)[number]['view'];

export function sourcesView(search: string): SourcesView {
    const view = new URLSearchParams(search).get('view');
    return SOURCES_VIEWS.find((choice) => choice.view === view)?.view ?? 'feeds';
}

export function sourcesHref(view: SourcesView = 'feeds'): string {
    return view === 'feeds' ? PATHS.sources : `${PATHS.sources}?view=${view}`;
}

export function sourceHref(rkey: string): string {
    return `${PATHS.sources}/${encodeURIComponent(rkey)}`;
}

export function newsletterSourceHref(id: string): string {
    return `${PATHS.newsletterSources}/${encodeURIComponent(id)}`;
}

export function entryHref(slug: string, from: string): string {
    return `${PATHS.entry}/${slug}?from=${encodeURIComponent(from)}`;
}

export function readerSourceHref(source: { kind?: string; id?: string; rkey?: string }): string | null {
    if (source.kind === 'newsletter') return source.id ? newsletterSourceHref(source.id) : null;
    return source.rkey ? sourceHref(source.rkey) : null;
}

const SOURCE_PAGE = /^\/sources\/(?:newsletters\/)?[^/?#\\]+$/;

export function sourceOrigin(from: string | null): string | null {
    return from && SOURCE_PAGE.test(from) ? from : null;
}

export function libraryHref(
    view: LibraryView = 'recent',
    { sort = 'title', query = '' }: { sort?: LibrarySort; query?: string } = {},
): string {
    if (view === 'recent') return PATHS.library;
    const params = new URLSearchParams({ view });
    if (sort !== 'title') params.set('sort', sort);
    if (query.trim()) params.set('q', query);
    return `${PATHS.library}?${params}`;
}

const LIBRARY_PARAMS = new Set(['view', 'sort', 'q']);

function libraryOrigin(from: string | null): string | null {
    if (!from?.startsWith(`${PATHS.library}?`) && from !== PATHS.library) return null;
    const url = new URL(from, 'https://app.invalid');
    if (url.pathname !== PATHS.library || [...url.searchParams.keys()].some((key) => !LIBRARY_PARAMS.has(key)))
        return null;
    return libraryHref(libraryView(url.search), {
        sort: librarySort(url.search),
        query: url.searchParams.get('q') ?? '',
    });
}

export function saveHref(save: LibrarySave, from: string): string {
    if (save.entrySlug) return entryHref(save.entrySlug, from);
    return save.kind === 'newsletter' ? from : save.itemUrl;
}

export function readerBack(from: string | null): { href: string; label: string } {
    const source = sourceOrigin(from);
    if (source) return { href: source, label: 'Back to source' };
    const library = libraryOrigin(from);
    if (library) return { href: library, label: 'Back to Library' };
    if (from === PATHS.catchup) return { href: PATHS.catchup, label: 'Back to the past week' };
    const date = parseDigestDate(from);
    return { href: digestHref(date ? toDateKey(date) : undefined), label: 'Back to digest' };
}

export function digestHref(date?: string): string {
    return date ? `${PATHS.digest}?date=${encodeURIComponent(date)}` : PATHS.digest;
}

export function entryListPath(from: string | null, timezone: string): string | null {
    const known = sourceOrigin(from) ?? (from === PATHS.catchup || parseDigestDate(from) ? from : null);
    return known ? `/entries?${new URLSearchParams({ from: known, timezone })}` : null;
}
