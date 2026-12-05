import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

GlobalRegistrator.register({
    url: 'http://app.example.com/entry/first?from=2026-10-14',
    settings: { disableIframePageLoading: true },
});
const { act } = await import('react');
const { default: Entry } = await import('./Show');
const { answerVisits, renderPage, settle, visits } = await import('../../test/inertia');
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

test('removing a newsletter save keeps the reader on the entry it already has', async () => {
    const issue = {
        ...post,
        entrySlug: 'first',
        title: 'Example issue',
        url: undefined,
        contentType: 'newsletter',
        source: { kind: 'newsletter', id: 'nl-1', title: 'Example Newsletter', siteUrl: null },
        newsletter: {
            messageId: 'msg-1',
            senderName: 'Example Newsletter',
            senderAddress: 'news@example.com',
            sentAt: '2026-10-14T08:00:00Z',
            hasBlockedRemoteImages: false,
            remoteImagesAllowed: false,
        },
        savedState: { kind: 'newsletter', id: 'save-1', tags: [], savedAt: '2026-10-14T09:00:00Z' },
    };
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: { slug: 'first', entry: issue },
    });
    cleanup = page.unmount;
    answerVisits((current) => ({ ...current, props: { ...current.props, entry: undefined } }));

    const remove = page.container.querySelector<HTMLButtonElement>('button[aria-label="Remove from Library"]')!;
    await act(async () => remove.click());
    await settle();

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual(['delete /newsletter-saves/save-1']);
    expect(page.container.querySelector('h1')?.textContent).toBe('Example issue');
});

test('a YouTube video asks for its transcript with a partial reload and shows it', async () => {
    const video = { ...post, url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ', contentType: 'video', body: null };
    const transcript = {
        status: 'ready',
        language: 'en',
        kind: 'manual',
        cues: [{ start: 4220, duration: 1180, text: 'This is a 3.' }],
    };
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: { slug: 'first', entry: video },
        answer: (current) => ({ ...current, props: { ...current.props, transcript } }),
    });
    cleanup = page.unmount;
    await settle();

    expect(visits).toEqual([{ method: 'get', url: '/entry/first?from=2026-10-14', data: null }]);
    expect(page.container.textContent).toContain('This is a 3.');
});
