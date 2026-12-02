import type { Errors, Page, RequestPayload } from '@inertiajs/core';
import { router } from '@inertiajs/react';

import { api, ApiError } from './api';
import { sourceHref, PATHS } from './paths';

export const subscriptionChanges = new EventTarget();

export type SourceCandidate = {
    title?: string;
    siteUrl?: string;
    subscribedVia?: { kind: string; title?: string };
} & (
    | { kind?: '' | 'rss'; feedUrl: string; publication?: never }
    | { kind: 'standardfeed'; publication: string; feedUrl?: never }
);

export type SourceDiscovery = {
    candidates: SourceCandidate[];
    existingSubscriptions: { feedUrl: string; rkey: string; title: string | null }[];
};

export function sourceKey(candidate: SourceCandidate) {
    return candidate.publication ?? candidate.feedUrl;
}

export function sourceTitle(candidate: SourceCandidate) {
    return candidate.title || candidate.siteUrl || sourceKey(candidate);
}

export function sourceLocation(candidate: SourceCandidate) {
    return candidate.feedUrl || candidate.siteUrl || sourceKey(candidate);
}

const YOUTUBE_FEED = 'https://www.youtube.com/feeds/videos.xml';

export function youtubeFeeds(feedUrl: string) {
    let url: URL;
    try {
        url = new URL(feedUrl);
    } catch {
        return undefined;
    }
    if (!['youtube.com', 'www.youtube.com'].includes(url.hostname) || url.pathname !== '/feeds/videos.xml')
        return undefined;
    const id =
        /^UC([\w-]{22})$/.exec(url.searchParams.get('channel_id') ?? '')?.[1] ??
        /^UULF([\w-]{22})$/.exec(url.searchParams.get('playlist_id') ?? '')?.[1];
    if (!id) return undefined;
    return { all: `${YOUTUBE_FEED}?channel_id=UC${id}`, longForm: `${YOUTUBE_FEED}?playlist_id=UULF${id}` };
}

export function discoveryError(error: unknown) {
    return error instanceof Error && !(error instanceof TypeError)
        ? error.message
        : 'Couldn’t look for feeds. Try again.';
}

function webURL(input: string) {
    const trimmed = input.trim();
    let url: URL;
    try {
        url = new URL(/^[a-z][a-z\d+.-]*:/i.test(trimmed) ? trimmed : `https://${trimmed}`);
    } catch {
        return undefined;
    }
    return ['https:', 'http:'].includes(url.protocol) && !url.username && !url.password ? url.href : undefined;
}

function lookup(path: string, query: Record<string, string>) {
    return `${path}?${new URLSearchParams(query)}`;
}

export function discoverSources(input: string, signal: AbortSignal) {
    const url = webURL(input);
    if (!url) return Promise.reject(new Error('Enter a website or feed URL.'));
    return api<SourceDiscovery>(lookup('/sources/candidates', { url }), { signal });
}

export type GeneratedHealth = 'ok' | 'needs_attention' | 'blocked_by_site' | 'broken';

export type AnchorRejection = 'not_on_page' | 'not_confirmed' | 'no_better';

export type GeneratedSource = {
    id: string;
    feedUrl: string;
    title: string;
    siteUrl: string;
    health: GeneratedHealth;
    healthReason: string;
    needsAnchor: boolean;
    items: { url: string; title: string; date: string | null }[];
    itemCount: number;
    anchorRejected?: AnchorRejection;
};

export function generateSource(input: string, anchor: string | undefined, signal: AbortSignal) {
    const url = webURL(input);
    if (!url) return Promise.reject(new Error('Enter a website URL.'));
    const anchorUrl = anchor === undefined ? undefined : webURL(anchor);
    if (anchor !== undefined && !anchorUrl)
        return Promise.reject(new Error('Enter the address of one post on that page.'));
    return new Promise<GeneratedSource>((resolve, reject) => {
        router.post('/web-sources', anchorUrl ? { url, anchorUrl } : { url }, {
            async: true,
            preserveState: true,
            preserveScroll: true,
            only: ['errors'],
            errorBag: GENERATION_BAG,
            onCancelToken: ({ cancel }) => signal.addEventListener('abort', cancel, { once: true }),
            onFlash: ({ generated }) => {
                if (generated) resolve(generated);
            },
            onError: (errors) => reject(generationFailure(errors)),
            onHttpException: (response) => {
                if (response.headers['x-inertia']) return;
                reject(new ApiError(response.status, undefined, `Request failed (${response.status})`));
                return false;
            },
            onNetworkError: (error) => {
                reject(new TypeError(error.message));
                return false;
            },
            onCancel: () => reject(new DOMException('The generation was cancelled.', 'AbortError')),
            onFinish: () => reject(new ApiError(500, undefined, 'internal error')),
        });
    });
}

const GENERATION_BAG = 'generateFeed';

const FAILURE_STATUS: Record<string, number> = {
    url: 400,
    rate_limited: 429,
    setup_in_flight: 429,
    browser_built: 422,
    upstream_error: 502,
    unavailable: 503,
};

function generationFailure(errors: Record<string, string>) {
    const [code, message] = Object.entries(errors)[0] ?? ['internal_error', 'internal error'];
    return new ApiError(FAILURE_STATUS[code] ?? 500, code === 'url' ? 'invalid_request' : code, message);
}

const RATE_LIMITED = 'You’ve generated a lot of feeds recently. Try again later.';
const SETUP_IN_FLIGHT = 'Your last feed is still being generated. Try again in a moment.';

function setupInFlight(error: ApiError) {
    return error.code === 'setup_in_flight';
}

function limitMessage(error: ApiError) {
    return setupInFlight(error) ? SETUP_IN_FLIGHT : RATE_LIMITED;
}

const CODE_MESSAGES: Record<string, string> = {
    browser_built: 'This site builds its post list in the browser, so Morgenblau can’t follow it yet.',
};

const STATUS_MESSAGES: Record<number, string> = {
    400: 'Enter a website URL.',
    502: 'Couldn’t read that page.',
    503: 'Feed generation isn’t available right now.',
};

function apiGenerationError(error: ApiError) {
    if (error.status === 429 || error.code === 'rate_limited') return limitMessage(error);
    const known = CODE_MESSAGES[error.code ?? ''] ?? STATUS_MESSAGES[error.status];
    if (known) return known;
    return error.status < 500 ? error.message : undefined;
}

export function generationError(error: unknown) {
    const api = error instanceof ApiError ? apiGenerationError(error) : undefined;
    if (api) return api;
    return error instanceof Error && !(error instanceof TypeError) && !(error instanceof ApiError)
        ? error.message
        : 'Couldn’t generate a feed. Try again.';
}

export function anchorError(error: unknown) {
    const invalid = error instanceof ApiError ? error.status === 400 : !(error instanceof TypeError);
    return {
        message:
            error instanceof ApiError && invalid
                ? 'Enter the address of one post on that page.'
                : generationError(error),
        invalid,
    };
}

export function anchorRejection(why: AnchorRejection) {
    return why === 'not_on_page'
        ? 'That post isn’t linked on this page. The feed stays as it was.'
        : 'That post didn’t help. The feed stays as it was.';
}

export function canRetryGeneration(error: unknown) {
    if (error instanceof ApiError)
        return error.status === 429 ? setupInFlight(error) : error.status >= 500 && error.status !== 503;
    return error instanceof TypeError;
}

export function generatedVerdict(source: GeneratedSource) {
    const blocked = source.health === 'blocked_by_site';
    const found = source.itemCount > 0;
    return {
        subscribable: !blocked && found,
        askAnchor: !blocked && (!found || source.needsAnchor || source.health !== 'ok'),
        blocked,
    };
}

export function generatedCandidate(source: GeneratedSource): SourceCandidate {
    return {
        feedUrl: source.feedUrl,
        title: source.title,
        siteUrl: source.siteUrl,
    };
}

export const SOURCE_PROPS = ['sources', 'source', 'entries', 'pendingFetches'];

const FAILURES: Record<string, { status: number; code: string }> = {
    reauth_required: { status: 403, code: 'reauth_required' },
    not_found: { status: 404, code: 'not_found' },
    subscription: { status: 409, code: 'conflict' },
    invalid_record: { status: 500, code: 'invalid_record' },
    upstream_error: { status: 502, code: 'upstream_error' },
};

function failure(errors: Errors) {
    const [field = '', message = 'Request failed'] = Object.entries(errors)[0] ?? [];
    const { status, code } = FAILURES[field] ?? { status: 400, code: 'invalid_request' };
    return new ApiError(status, code, message);
}

function visit(method: 'post' | 'patch' | 'delete', url: string, data: RequestPayload = {}) {
    return new Promise<Page>((resolve, reject) => {
        router.visit(url, {
            method,
            data,
            only: SOURCE_PROPS,
            preserveScroll: true,
            preserveState: true,
            onSuccess: resolve,
            onError: (errors) => reject(failure(errors)),
            onHttpException: (response) => {
                reject(new ApiError(response.status, undefined, `Request failed (${response.status})`));
                return false;
            },
            onNetworkError: (error) => {
                reject(new TypeError(error.message));
                return false;
            },
            onCancel: () => reject(new TypeError('The request was cancelled')),
        });
    });
}

export type SourceOptions = { tags: string[]; primary: boolean; title?: string };

export async function addSource(candidate: SourceCandidate, options: SourceOptions = { tags: [], primary: false }) {
    const identity =
        candidate.kind === 'standardfeed'
            ? { publication: candidate.publication, title: options.title }
            : { feedUrl: candidate.feedUrl, title: options.title ?? candidate.title };
    const page = await visit('post', PATHS.sources, {
        ...identity,
        siteUrl: candidate.siteUrl,
        ...(options.tags.length && { tags: options.tags }),
        ...(options.primary && { primary: true }),
    });
    const subscribed = page.flash.subscribed;
    if (!subscribed) throw new Error('The subscription was not confirmed.');
    subscriptionChanges.dispatchEvent(new Event('change'));
    return subscribed;
}

export type SourceChange = { title?: string; tags?: string[]; primary?: boolean; feedUrl?: string };

export async function editSource(rkey: string, change: SourceChange) {
    await visit('patch', sourceHref(rkey), change);
    subscriptionChanges.dispatchEvent(new Event('change'));
}

export async function unsubscribe(rkey: string) {
    await visit('delete', sourceHref(rkey));
    subscriptionChanges.dispatchEvent(new Event('change'));
}

export type PreviewPost = { title: string; publishedAt?: string; url?: string; contentHtml?: string };

export async function previewSource(candidate: SourceCandidate, signal: AbortSignal) {
    const { items } = await api<{ items: PreviewPost[] }>(
        lookup(
            '/sources/previews',
            candidate.kind === 'standardfeed' ? { publication: candidate.publication } : { feedUrl: candidate.feedUrl },
        ),
        { signal },
    );
    return items;
}

export async function previewArticle(url: string, signal?: AbortSignal) {
    const { contentHtml } = await api<{ contentHtml: string }>(lookup('/sources/previews/article', { url }), {
        signal,
    });
    return contentHtml;
}

export type SiteFollow = { title: string; feedUrl: string; siteUrl?: string; rkey?: string };

export type SiteProfile = {
    name?: string;
    summary?: string;
    aboutHtml?: string;
    contact?: { kind: 'email' | 'url'; value: string; preferred?: boolean }[];
    following?: SiteFollow[];
};

export function profileSummary(profile: SiteProfile): string | undefined {
    if (profile.summary) return profile.summary;
    const template = document.createElement('template');
    template.innerHTML = profile.aboutHtml ?? '';
    return template.content.querySelector('p')?.textContent?.trim() || undefined;
}

export type SiteResult = SourceDiscovery & { url: string; profile: SiteProfile | null };

export async function findSite(input: string, signal: AbortSignal): Promise<SiteResult> {
    const url = webURL(input);
    const profile = url
        ? api<{ profile: SiteProfile | null }>(lookup('/sources/profile', { url }), { signal }).then(
              (result) => result.profile ?? null,
              () => null,
          )
        : Promise.resolve(null);
    const discovery = await discoverSources(input, signal);
    return { ...discovery, url: input, profile: await profile };
}

export async function newsletterAddress(signal: AbortSignal): Promise<string | undefined> {
    const existing = await api<{ address?: string }>('/api/newsletters/address', { signal });
    return existing.address;
}
