import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import { animateWithoutWebAnimations } from '../../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { renderPage } = await import('../../test/inertia');
const { default: Sources } = await import('./Index');
const { default: Source } = await import('./Show');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const realFetch = globalThis.fetch;
const requested: string[] = [];
let unmount = () => {};

globalThis.fetch = Object.assign(
    async (url: Parameters<typeof fetch>[0]) => {
        requested.push(String(url));
        return Response.json({ tags: [] });
    },
    { preconnect: realFetch.preconnect },
);

afterEach(() => {
    act(() => unmount());
    requested.length = 0;
});

afterAll(() => {
    globalThis.fetch = realFetch;
    GlobalRegistrator.unregister();
});

const feed = {
    rkey: '3feed',
    title: 'Example Publication',
    feedUrl: 'https://news.example.com/feed.xml',
    siteUrl: 'https://news.example.com',
    primary: false,
    fetchStatus: 'ready' as const,
};

test('the sources page lists the feeds it was given and reads no API', async () => {
    const page = await renderPage(
        () => <Sources sources={[feed]} newsletters={{ active: [], stopped: [] }} pendingFetches={0} />,
        { url: '/sources' },
    );
    unmount = page.unmount;

    expect(page.container.textContent).toContain('Example Publication');
    expect(page.container.textContent).toContain('No newsletters yet.');
    expect(requested.filter((url) => url.startsWith('/api/'))).toEqual([]);
});

test('the sources page with nothing in it offers an import', async () => {
    const page = await renderPage(
        () => <Sources sources={[]} newsletters={{ active: [], stopped: [] }} pendingFetches={0} />,
        { url: '/sources' },
    );
    unmount = page.unmount;

    expect(page.container.textContent).toContain('No sources yet.');
    expect(page.container.textContent).toContain('Import sources');
});

test('a source page shows its posts once the deferred entries arrive', async () => {
    const entries = [
        {
            id: 1,
            entrySlug: 'first-post',
            title: 'First post',
            contentType: 'article',
            publishedAt: '2026-10-09T08:00:00Z',
        },
    ];
    const page = await renderPage(
        () => <Source rkey="3feed" source={{ ...feed, totalEntries: 1 }} entries={entries} pendingFetches={0} />,
        { url: '/sources/3feed' },
    );
    unmount = page.unmount;

    expect(page.container.textContent).toContain('Example Publication');
    expect(page.container.textContent).toContain('First post');
});

test('a source the reader no longer follows reads as unavailable', async () => {
    const page = await renderPage(() => <Source rkey="3gone" source={null} pendingFetches={0} />, {
        url: '/sources/3gone',
    });
    unmount = page.unmount;

    expect(page.container.textContent).toContain('Source unavailable');
});
