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

type Answer = NonNullable<Parameters<typeof renderPage>[1]>['answer'];

async function show(entry: unknown, answer?: Answer) {
    const page = await renderPage(() => <Entry entry={entry as never} slug="first" />, {
        url: '/entry/first?from=2026-10-14',
        answer,
    });
    cleanup = page.unmount;
    await act(async () => new Promise((resolve) => setTimeout(resolve, 200)));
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

const extractions = () => visits.filter(({ method }) => method === 'post').map(({ url }) => url);

const answering =
    (props: Record<string, unknown>): Answer =>
    (page, visit) =>
        visit.method === 'post' ? { ...page, props: { ...page.props, ...props } } : page;

const fullArticle = (preferred: boolean) => ({
    ...post,
    article: { body: '<p>The whole article.</p>', preferred, check: false },
});

const pressed = (container: HTMLElement) =>
    [...container.querySelectorAll('[aria-label="Article view"] button[aria-pressed="true"]')].map(
        (button) => button.textContent,
    );

async function click(container: HTMLElement, label: string) {
    const button = [...container.querySelectorAll('button')].find((each) => each.textContent === label)!;
    await act(async () => button.click());
    await act(async () => new Promise((resolve) => setTimeout(resolve, 200)));
}

test('a feed that looks partial is checked once and shows the full article the server prefers', async () => {
    const container = await show(
        { ...post, article: { body: null, preferred: false, check: true } },
        answering({ entry: fullArticle(true) }),
    );

    expect(extractions()).toEqual(['/entry/first/extract']);
    expect(container.textContent).toContain('The whole article.');
    expect(container.textContent).not.toContain('The summary.');
    expect(pressed(container)).toEqual(['Full article']);
});

test('a checked article the server does not prefer keeps the feed text', async () => {
    const container = await show(
        { ...post, article: { body: null, preferred: false, check: true } },
        answering({ entry: fullArticle(false) }),
    );

    expect(container.textContent).toContain('The summary.');
    expect(pressed(container)).toEqual(['Optimized']);
});

test('the reader switches between the feed text and the stored article without asking the server', async () => {
    const container = await show(fullArticle(true));
    expect(container.textContent).toContain('The whole article.');

    await click(container, 'Optimized');
    expect(container.textContent).toContain('The summary.');
    expect(pressed(container)).toEqual(['Optimized']);

    await click(container, 'Full article');
    expect(container.textContent).toContain('The whole article.');
    expect(extractions()).toEqual([]);
});

test('asking for the full article says why when there is none', async () => {
    const unchecked = { ...post, article: { body: null, preferred: false, check: false } };
    let container = await show(unchecked, answering({ errors: { article: 'upstream 500' } }));
    expect(extractions()).toEqual([]);

    await click(container, 'Full article');
    expect(extractions()).toEqual(['/entry/first/extract']);
    expect(container.textContent).toContain('Morgenblau couldn’t load the full article.');
    expect(container.textContent).toContain('The summary.');
    expect(pressed(container)).toEqual(['Optimized']);

    cleanup();
    container = await show(
        unchecked,
        answering({ entry: { ...unchecked, article: { ...unchecked.article, body: post.body } } }),
    );
    await click(container, 'Full article');
    expect(container.textContent).toContain('Morgenblau couldn’t find more of this article.');
});

test('a post without a web article has no article view', async () => {
    const container = await show({ ...post, contentType: 'video', url: null });

    expect(container.querySelector('[aria-label="Article view"]')).toBeNull();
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
