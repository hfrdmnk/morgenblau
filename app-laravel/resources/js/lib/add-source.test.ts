import { afterEach, expect, test } from 'bun:test';

import { ApiError } from './api';
import {
    anchorError,
    anchorRejection,
    canRetryGeneration,
    discoverSources,
    generatedVerdict,
    generationError,
    newsletterAddress,
    sourceKey,
    sourceLocation,
    sourceTitle,
} from './add-source';

const realFetch = globalThis.fetch;
afterEach(() => {
    globalThis.fetch = realFetch;
});

function respond(handler: (url: string, init?: RequestInit) => Response) {
    globalThis.fetch = Object.assign(
        async (url: Parameters<typeof fetch>[0], init?: RequestInit) => handler(String(url), init),
        {
            preconnect: realFetch.preconnect,
        },
    );
}

test('discovery trims input, accepts bare domains, and passes cancellation', async () => {
    const signal = new AbortController().signal;
    respond((url, init) => {
        expect(url).toBe('/sources/candidates?url=https%3A%2F%2Fexample.com%2Fposts');
        expect(init?.method).toBe('GET');
        expect(init?.signal).toBe(signal);
        return Response.json({ candidates: [], existingSubscriptions: [] });
    });
    await discoverSources('  example.com/posts  ', signal);
});

test('discovery rejects non-web schemes without sending a request', async () => {
    respond(() => {
        throw new Error('must not request');
    });
    await expect(discoverSources('javascript:alert(1)', new AbortController().signal)).rejects.toThrow(
        'Enter a website or feed URL.',
    );
});

test('untitled sources prefer the site for their title but the feed for their location', () => {
    const feed = {
        feedUrl: 'https://feeds.example.com/rss.xml',
        siteUrl: 'https://example.org',
    };
    expect(sourceKey(feed)).toBe('https://feeds.example.com/rss.xml');
    expect(sourceTitle(feed)).toBe('https://example.org');
    expect(sourceLocation(feed)).toBe('https://feeds.example.com/rss.xml');

    const native = {
        kind: 'standardfeed' as const,
        publication: 'at://did:plc:reader/site.standard.publication/journal',
    };
    expect(sourceKey(native)).toBe(native.publication);
    expect(sourceTitle(native)).toBe(native.publication);
    expect(sourceLocation(native)).toBe(native.publication);
    expect(sourceTitle({ ...native, title: 'Journal' })).toBe('Journal');
});

test('newsletter address reuses an existing address without a mutation', async () => {
    respond((_url, init) => {
        expect(init?.method).toBe('GET');
        return Response.json({ address: 'reader@news.example.com' });
    });
    expect(await newsletterAddress(new AbortController().signal)).toBe('reader@news.example.com');
});

test('a missing address does not make the dialog provision an account', async () => {
    const methods: unknown[] = [];
    respond((_url, init) => {
        methods.push(init?.method);
        return Response.json(init?.method === 'POST' ? { address: 'new@news.example.com' } : {});
    });
    expect(await newsletterAddress(new AbortController().signal)).toBeUndefined();
    expect(methods).toEqual(['GET']);
});

test('newsletter address lookup passes cancellation', async () => {
    const signal = new AbortController().signal;
    respond((url, init) => {
        expect(url).toBe('/api/newsletters/address');
        expect(init?.signal).toBe(signal);
        return Response.json({ address: 'new@news.example.com' });
    });
    expect(await newsletterAddress(signal)).toBe('new@news.example.com');
});

test('newsletter read failure does not attempt to create an address', async () => {
    const methods: unknown[] = [];
    respond((_url, init) => {
        methods.push(init?.method);
        return Response.json({ message: 'Unavailable' }, { status: 503 });
    });
    await expect(newsletterAddress(new AbortController().signal)).rejects.toThrow('Unavailable');
    expect(methods).toEqual(['GET']);
});

const generated = {
    id: 'abc',
    feedUrl: 'https://app.example.com/feed/abc',
    title: 'Example Publication',
    siteUrl: 'https://news.example.com/',
    health: 'ok' as const,
    healthReason: '',
    needsAnchor: false,
    items: [{ url: 'https://news.example.com/posts/first', title: 'First post', date: '2026-10-09T08:00:00Z' }],
    itemCount: 12,
};

test('generation failures read calmly by cause, in house copy', () => {
    const limited = new ApiError(429, 'rate_limited', 'You have generated a lot of feeds.');
    expect(generationError(limited)).toBe('You’ve generated a lot of feeds recently. Try again later.');
    expect(generationError(new ApiError(403, 'rate_limited', 'Daily cap reached'))).toBe(
        'You’ve generated a lot of feeds recently. Try again later.',
    );
    expect(generationError(new ApiError(502, 'upstream_error', "Couldn't read that page"))).toBe(
        'Couldn’t read that page.',
    );
    expect(generationError(new ApiError(503, 'unavailable', "Feed generation isn't available yet"))).toBe(
        'Feed generation isn’t available right now.',
    );
    expect(generationError(new ApiError(500, 'internal_error', 'internal error'))).toBe(
        'Couldn’t generate a feed. Try again.',
    );
    expect(
        generationError(
            new ApiError(400, 'invalid_request', 'Enter a web address that starts with http:// or https://'),
        ),
    ).toBe('Enter a website URL.');
    expect(generationError(new TypeError('Failed to fetch'))).toBe('Couldn’t generate a feed. Try again.');
});

test('a site that builds its posts in the browser says so and offers no retry', () => {
    const built = new ApiError(
        422,
        'browser_built',
        "This site builds its post list in the browser, so Morgenblau can't follow it yet.",
    );
    expect(generationError(built)).toBe(
        'This site builds its post list in the browser, so Morgenblau can’t follow it yet.',
    );
    expect(canRetryGeneration(built)).toBe(false);
    expect(generationError(new ApiError(502, '', "Couldn't read that page"))).toBe('Couldn’t read that page.');
});

test('only a passing fault offers to generate again', () => {
    expect(canRetryGeneration(new ApiError(502, 'upstream_error', 'x'))).toBe(true);
    expect(canRetryGeneration(new ApiError(500, 'internal_error', 'x'))).toBe(true);
    expect(canRetryGeneration(new ApiError(504, undefined, 'x'))).toBe(true);
    expect(canRetryGeneration(new TypeError('Failed to fetch'))).toBe(true);
    expect(canRetryGeneration(new ApiError(429, 'rate_limited', 'x'))).toBe(false);
    expect(canRetryGeneration(new ApiError(400, 'invalid_request', 'x'))).toBe(false);
    expect(canRetryGeneration(new ApiError(503, 'unavailable', 'x'))).toBe(false);
    expect(canRetryGeneration(new Error('Enter a website URL.'))).toBe(false);
});

test('a generated feed is offered by its health', () => {
    expect(generatedVerdict(generated)).toEqual({ subscribable: true, askAnchor: false, blocked: false });
    expect(generatedVerdict({ ...generated, needsAnchor: true })).toEqual({
        subscribable: true,
        askAnchor: true,
        blocked: false,
    });
    expect(generatedVerdict({ ...generated, health: 'needs_attention' })).toEqual({
        subscribable: true,
        askAnchor: true,
        blocked: false,
    });
    expect(generatedVerdict({ ...generated, health: 'blocked_by_site', needsAnchor: true })).toEqual({
        subscribable: false,
        askAnchor: false,
        blocked: true,
    });
    expect(generatedVerdict({ ...generated, health: 'broken', items: [], itemCount: 0 })).toEqual({
        subscribable: false,
        askAnchor: true,
        blocked: false,
    });
    expect(generatedVerdict({ ...generated, items: [], itemCount: 0 })).toEqual({
        subscribable: false,
        askAnchor: true,
        blocked: false,
    });
});

test('a shared feed that failed its last poll still offers the posts it serves', () => {
    expect(generatedVerdict({ ...generated, health: 'broken' })).toEqual({
        subscribable: true,
        askAnchor: true,
        blocked: false,
    });
});

test('only a bad post address is the reader’s to fix', () => {
    expect(anchorError(new Error('Enter the address of one post on that page.'))).toEqual({
        message: 'Enter the address of one post on that page.',
        invalid: true,
    });
    expect(anchorError(new ApiError(400, 'invalid_request', 'Enter a web address'))).toEqual({
        message: 'Enter the address of one post on that page.',
        invalid: true,
    });
    expect(anchorError(new ApiError(503, 'unavailable', "Feed generation isn't available yet"))).toEqual({
        message: 'Feed generation isn’t available right now.',
        invalid: false,
    });
    expect(anchorError(new TypeError('Failed to fetch')).invalid).toBe(false);
});

test('a post that left the feed as it was says so calmly, by cause', () => {
    expect(anchorRejection('not_on_page')).toBe('That post isn’t linked on this page. The feed stays as it was.');
    expect(anchorRejection('not_confirmed')).toBe('That post didn’t help. The feed stays as it was.');
    expect(anchorRejection('no_better')).toBe('That post didn’t help. The feed stays as it was.');
});
