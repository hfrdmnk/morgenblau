import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/entry/first?from=2026-10-14' });
const { act } = await import('react');
const { default: Entry } = await import('./Show');
const { renderPage, visits } = await import('../../test/inertia');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

let cleanup = () => {};
afterEach(() => {
    cleanup();
    cleanup = () => {};
});
afterAll(() => GlobalRegistrator.unregister());

async function show(entry: unknown) {
    const page = await renderPage(() => <Entry entry={entry as never} slug="first" />, {
        url: '/entry/first?from=2026-10-14',
    });
    cleanup = page.unmount;
    await act(async () => new Promise((resolve) => setTimeout(resolve, 20)));
    return page.container;
}

const post = {
    entrySlug: 'first',
    title: 'Example post',
    url: 'https://publication.example.com/posts/first',
    contentType: 'blogpost',
    publishedAt: '2026-10-14T08:00:00Z',
    body: '<p>The summary.</p>',
    source: { title: 'Example Publication', siteUrl: 'https://publication.example.com', rkey: '3feed' },
};

test('a post the reader cannot see reads as unavailable', async () => {
    const container = await show(null);

    expect(container.textContent).toContain('Post unavailable');
});

test('a post with text shows it and asks for nothing more', async () => {
    const container = await show(post);

    expect(container.querySelector('h1')?.textContent).toBe('Example post');
    expect(container.textContent).toContain('The summary.');
    expect(visits.filter(({ method }) => method === 'post')).toEqual([]);
});

test('a post without text asks the server for the full article once', async () => {
    await show({ ...post, body: null });

    expect(visits.filter(({ method }) => method === 'post').map(({ url }) => url)).toEqual(['/entry/first/extract']);
});
