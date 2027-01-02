import { submit } from '@/lib/inertia-submit';
import { entryHref, PATHS } from '@/lib/paths';

export type ReaderEntry = {
    entrySlug: string;
    title: string | null;
    url?: string | null;
    contentType: string;
    publishedAt: string;
    body: string | null;
    metadata?: string | null;
    source: {
        kind?: string;
        id?: string;
        rkey?: string;
        title: string | null;
        siteUrl: string | null;
        feedUrl?: string;
    };
    newsletter?: {
        messageId: string;
        senderName: string | null;
        senderAddress: string;
        sentAt: string | null;
        hasBlockedRemoteImages: boolean;
        remoteImagesAllowed: boolean;
    };
    savedState?: { kind?: string; id?: string; rkey?: string; tags?: string[]; savedAt?: string } | null;
    article?: { body: string | null; preferred: boolean; check: boolean };
    links?: Record<string, string>;
};

export async function allowRemoteImages(newsletter: NonNullable<ReaderEntry['newsletter']>): Promise<ReaderEntry> {
    const page = await submit(
        'post',
        `${PATHS.newsletterMessages}/${encodeURIComponent(newsletter.messageId)}/images`,
        {
            only: ['entry'],
        },
    );
    const entry = page.props.entry as ReaderEntry | undefined;
    if (!entry?.newsletter?.remoteImagesAllowed) throw new Error('The reader page did not return the allowed message');
    return entry;
}

export function hasNewReaderContent(current: string | null, updated?: string | null): boolean {
    return Boolean(updated?.trim()) && updated?.trim() !== current?.trim();
}

async function extractArticle(slug: string): Promise<ReaderEntry> {
    const page = await submit('post', `${PATHS.entry}/${encodeURIComponent(slug)}/extract`, { only: ['entry'] });
    const entry = page.props.entry as ReaderEntry | null | undefined;
    if (!entry) throw new Error('The reader page did not return the entry');
    return entry;
}

const ARTICLE_FAILED = 'Morgenblau couldn’t load the full article. Try again or open the original.';
const ARTICLE_NOT_FULLER = 'Morgenblau couldn’t find more of this article. Read the original or try again.';

export async function loadFullArticle(entry: ReaderEntry): Promise<{ entry: ReaderEntry } | { notice: string }> {
    try {
        const updated = await extractArticle(entry.entrySlug);
        return hasNewReaderContent(entry.body, updated.article?.body)
            ? { entry: updated }
            : { notice: ARTICLE_NOT_FULLER };
    } catch {
        return { notice: ARTICLE_FAILED };
    }
}

export function shownEntry(entry: ReaderEntry, full: boolean): ReaderEntry {
    return full && entry.article?.body ? { ...entry, body: entry.article.body } : entry;
}

export function readerContentURL(value: string, base: string): string {
    if (value.trim().startsWith('#')) return value;
    try {
        return new URL(value, base).href;
    } catch {
        return value;
    }
}

type BodyEntry = Pick<ReaderEntry, 'body' | 'url' | 'contentType' | 'newsletter' | 'metadata' | 'links'> & {
    entrySlug?: string;
};

export function readerBody(entry: BodyEntry, from = ''): string {
    const template = document.createElement('template');
    template.innerHTML = entry.body || '';
    const newsletter = entry.newsletter || entry.contentType === 'newsletter';
    const base = newsletter ? null : httpURL(entry.url);
    directLinks(template.content, base, entry.links, from);
    if (!newsletter && (base || entry.entrySlug)) directMedia(template.content, entry, base);
    return template.innerHTML;
}

function directMedia(content: DocumentFragment, entry: BodyEntry, base: string | null) {
    if (entry.entrySlug && entry.contentType !== 'video') addMetadataImages(content, entry.metadata);
    lazyLoadLaterImages(content);
    for (const attribute of ['src', 'cite']) {
        for (const element of content.querySelectorAll(`[${attribute}]`)) {
            const value = element.getAttribute(attribute)!;
            if (entry.entrySlug && attribute === 'src' && element.localName === 'img') {
                element.setAttribute(
                    'src',
                    `${PATHS.entryImages}/${encodeURIComponent(entry.entrySlug)}/images?src=${encodeURIComponent(value)}`,
                );
            } else if (base) {
                element.setAttribute(attribute, readerContentURL(value, base));
            }
        }
    }
}

function directLinks(content: DocumentFragment, base: string | null, links: ReaderEntry['links'], from: string) {
    for (const link of content.querySelectorAll('[href]')) {
        const value = link.getAttribute('href')!;
        const slug = links && Object.hasOwn(links, value) ? links[value] : undefined;
        const href = slug ? entryHref(slug, from) : base ? hrefFrom(content, value, base) : value;
        link.setAttribute('href', href);
        if (!slug && !href.trim().startsWith('#')) markExternal(link);
        if (!httpURL(href)) continue;
        link.setAttribute('target', '_blank');
        link.setAttribute('rel', 'noopener noreferrer');
    }
}

export const EXTERNAL_ICON_ID = 'external-link-icon';

function markExternal(link: Element) {
    const texts = document.createTreeWalker(link, NodeFilter.SHOW_TEXT);
    let last: Text | undefined;
    while (texts.nextNode()) {
        const text = texts.currentNode as Text;
        if (text.data.trim()) last = text;
    }
    const mark = document.createElement('span');
    mark.className = 'external-mark';
    mark.innerHTML = `<svg aria-hidden="true" viewBox="0 0 24 24"><use href="#${EXTERNAL_ICON_ID}"></use></svg>`;
    last?.after(mark);
}

function hrefFrom(content: DocumentFragment, value: string, base: string): string {
    const href = readerContentURL(value, base);
    const fragment = href.split('#')[1];
    return fragment && pageOf(href) === pageOf(base) && content.getElementById(fragment) ? `#${fragment}` : href;
}

function pageOf(url: string): string {
    return url.split('#')[0].replace(/\/$/, '');
}

function addMetadataImages(content: DocumentFragment, metadata: ReaderEntry['metadata']) {
    if (content.querySelector('img')) return;
    content.prepend(
        ...(readerMetadata(metadata).images ?? []).map((src) => {
            const image = document.createElement('img');
            image.setAttribute('src', src);
            image.setAttribute('alt', '');
            return image;
        }),
    );
}

function lazyLoadLaterImages(content: DocumentFragment) {
    for (const image of [...content.querySelectorAll('img')].slice(1)) {
        image.setAttribute('loading', 'lazy');
        image.setAttribute('decoding', 'async');
    }
}

export function httpURL(value?: string | null): string | null {
    if (!value) return null;
    try {
        const url = new URL(value);
        return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : null;
    } catch {
        return null;
    }
}

export function youtubeID(value?: string | null): string | null {
    const safe = httpURL(value);
    if (!safe) return null;
    const url = new URL(safe);
    const host = url.hostname;
    let id: string | null = null;
    if (host === 'youtu.be') id = url.pathname.slice(1);
    if (['youtube.com', 'www.youtube.com', 'm.youtube.com', 'www.youtube-nocookie.com'].includes(host)) {
        id =
            url.pathname === '/watch'
                ? url.searchParams.get('v')
                : (/^\/(?:shorts|embed|live)\/([^/]+)\/?$/.exec(url.pathname)?.[1] ?? null);
    }
    return id && /^[\w-]{11}$/.test(id) ? id : null;
}

export function entryExcerpt(body: string | null): string {
    const template = document.createElement('template');
    template.innerHTML = body || '';
    for (const block of template.content.querySelectorAll(
        'p, div, li, br, h1, h2, h3, h4, h5, h6, blockquote, figcaption',
    ))
        block.after(' ');
    return template.content.textContent.replace(/\s+/g, ' ').trim().slice(0, 300);
}

export function readerMetadata(raw?: string | null): {
    author?: string;
    video?: { url: string; type: string };
    images?: string[];
} {
    try {
        const data = JSON.parse(raw || '{}');
        const url = httpURL(typeof data?.enclosure?.url === 'string' ? data.enclosure.url : null);
        const type = typeof data?.enclosure?.type === 'string' ? data.enclosure.type.toLowerCase() : '';
        const images: unknown[] = Array.isArray(data?.images) ? data.images : [];
        const imageURLs = images.filter((image): image is string => typeof image === 'string');
        return {
            ...(typeof data?.author === 'string' && { author: data.author }),
            ...(imageURLs.length > 0 && { images: imageURLs }),
            ...(url &&
                type.startsWith('video/') && {
                    video: { url, type },
                }),
        };
    } catch {
        return {};
    }
}

export function sourceActionLabel(entry: ReaderEntry): string {
    const labels: Record<string, string> = {
        newsletter: 'Open web version',
        video: 'Watch at source',
        microblog: 'View original post',
    };
    const isYoutube = entry.contentType === 'video' && youtubeID(entry.url);
    return isYoutube ? 'Watch on YouTube' : (labels[entry.contentType] ?? 'Read original');
}
