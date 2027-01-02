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

test('a link to a post of the same feed visits it in the reader, unless the click asks for a new tab', async () => {
    const container = await show({
        ...post,
        links: { '/posts/second': 'second' },
        body: '<p><a href="/posts/second"><em>The second post</em></a></p>',
    });
    const click = (init: MouseEventInit) => {
        const event = new MouseEvent('click', { bubbles: true, cancelable: true, ...init });
        container.querySelector('article em')!.dispatchEvent(event);
        return event.defaultPrevented;
    };

    window.addEventListener('click', (event) => event.preventDefault(), { once: true });
    await act(async () => void click({ metaKey: true }));
    expect(visits).toEqual([]);

    let handled = false;
    await act(async () => {
        handled = click({});
    });
    await settle();
    expect(handled).toBe(true);
    expect(visits.map(({ url }) => url)).toEqual(['/entry/second?from=2026-10-14']);
});

test('followed posts go back one at a time, and the first, loaded on its own, to the digest', async () => {
    const linking = (slug: string, next: string) => ({
        slug,
        entry: {
            ...post,
            entrySlug: slug,
            title: slug,
            links: { '/next': next },
            body: '<p><a href="/next">Next</a></p>',
        },
    });
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: linking('first', 'second'),
        answer: (current, { url }) => ({
            ...current,
            props: {
                ...current.props,
                ...(url.includes('second') ? linking('second', 'third') : linking('third', 'fourth')),
            },
        }),
    });
    cleanup = page.unmount;
    const back = () => page.container.querySelector<HTMLAnchorElement>('a[aria-keyshortcuts="Escape"]')!;
    const shown = () => [
        page.container.querySelector('h1')?.textContent,
        back().textContent,
        back().getAttribute('aria-label'),
        back().getAttribute('href'),
    ];
    const after = async (step: () => void) => {
        await act(async () => step());
        await settle();
        return shown();
    };
    const follow = () => page.container.querySelector<HTMLAnchorElement>('[data-slot="reader-body"] a')!.click();
    const escape = () => void document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }));
    const first = ['first', 'Back to digest', null, '/?date=2026-10-14'];
    const second = ['second', 'first', 'Back to first', '/entry/first?from=2026-10-14'];
    const third = ['third', 'second', 'Back to second', '/entry/second?from=2026-10-14'];

    expect(shown()).toEqual(first);
    expect(await after(follow)).toEqual(second);
    expect(await after(follow)).toEqual(third);
    expect(await after(escape)).toEqual(second);
    expect(await after(() => back().click())).toEqual(first);
    expect(visits.map(({ url }) => url)).toEqual(['/entry/second?from=2026-10-14', '/entry/third?from=2026-10-14']);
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
    expect(pressed(container)).toEqual(['Feed']);
});

test('the reader switches between the feed text and the stored article without asking the server', async () => {
    const container = await show(fullArticle(true));
    expect(container.textContent).toContain('The whole article.');

    await click(container, 'Feed');
    expect(container.textContent).toContain('The summary.');
    expect(pressed(container)).toEqual(['Feed']);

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
    expect(pressed(container)).toEqual(['Feed']);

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

test('a YouTube video shows its embed and asks the server for nothing more', async () => {
    const video = { ...post, url: 'https://www.youtube.com/watch?v=dQw4w9WgXcQ', contentType: 'video', body: null };
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: { slug: 'first', entry: video },
    });
    cleanup = page.unmount;
    await settle();

    expect(visits).toEqual([]);
    expect(page.container.querySelector('iframe')?.getAttribute('src')).toBe(
        'https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ?playsinline=1',
    );
});

const withFootnote = {
    ...post,
    body: '<p>A claim<sup id="fnref-1"><a href="https://publication.example.com/posts/first#fn-1">1</a></sup>.</p><hr><ol><li id="fn-1"><p>The evidence.</p><a href="#fnref-1">↩</a></li></ol>',
};

const openNotes = (container: HTMLElement) =>
    [...container.querySelectorAll('[role="note"]')].map((note) => note.textContent);

async function press(target: EventTarget, key: string) {
    await act(async () => target.dispatchEvent(new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })));
    await settle();
}

test('a footnote opens under its number and stays open while the page scrolls', async () => {
    const container = await show(withFootnote);
    const number = container.querySelector<HTMLElement>('[aria-label="Footnote 1"]')!;
    expect(container.textContent).not.toContain('The evidence.');

    await act(async () => number.click());
    expect(openNotes(container)).toEqual(['The evidence.']);
    expect(number.getAttribute('aria-expanded')).toBe('true');
    expect(container.querySelector('[data-slot="reader-body"] p')?.textContent).toBe('A claim1.The evidence.');

    for (const y of [400, 100]) {
        await act(async () => {
            window.scrollTo(0, y);
            window.dispatchEvent(new Event('scroll'));
        });
    }
    expect(openNotes(container)).toEqual(['The evidence.']);

    await act(async () => number.click());
    await settle();
    expect(openNotes(container)).toEqual([]);
});

test('Escape closes the footnote in focus before it leaves the reader', async () => {
    const container = await show(withFootnote);
    const number = container.querySelector<HTMLElement>('[aria-label="Footnote 1"]')!;

    await press(number, 'Enter');
    expect(openNotes(container)).toEqual(['The evidence.']);
    await press(number, 'Escape');
    expect(openNotes(container)).toEqual([]);
    expect(visits).toEqual([]);

    await press(number, 'Escape');
    expect(visits.map(({ url }) => url)).toEqual(['/?date=2026-10-14']);
});

test('a feed link inside an open footnote opens in the reader, and Escape comes back to the post', async () => {
    const citing = {
        ...withFootnote,
        links: { '/posts/second': 'second' },
        body: withFootnote.body.replace('The evidence.', '<a href="/posts/second">The evidence</a>'),
    };
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: { slug: 'first', entry: citing },
        answer: (current) => ({
            ...current,
            props: { ...current.props, slug: 'second', entry: { ...post, entrySlug: 'second', title: 'Second post' } },
        }),
    });
    cleanup = page.unmount;
    const heading = () => page.container.querySelector('h1')?.textContent;

    await act(async () => page.container.querySelector<HTMLElement>('[aria-label="Footnote 1"]')!.click());
    await act(async () => page.container.querySelector<HTMLElement>('[role="note"] a')!.click());
    await settle();
    expect(heading()).toBe('Second post');

    await press(document, 'Escape');
    expect(heading()).toBe('Example post');
    expect(visits.map(({ url }) => url)).toEqual(['/entry/second?from=2026-10-14']);
});

test('a double click on a feed link still remembers the post it came from', async () => {
    const page = await renderPage((props) => <Entry {...(props as Parameters<typeof Entry>[0])} />, {
        url: '/entry/first?from=2026-10-14',
        props: {
            slug: 'first',
            entry: { ...post, links: { '/next': 'second' }, body: '<p><a href="/next">Next</a></p>' },
        },
        answer: (current) => ({
            ...current,
            props: { ...current.props, slug: 'second', entry: { ...post, entrySlug: 'second', title: 'Second post' } },
        }),
    });
    cleanup = page.unmount;
    const link = page.container.querySelector<HTMLAnchorElement>('[data-slot="reader-body"] a')!;

    await act(async () => {
        link.click();
        link.click();
    });
    await settle();

    expect(page.container.querySelector('h1')?.textContent).toBe('Second post');
    expect(page.container.querySelector('a[aria-keyshortcuts="Escape"]')?.textContent).toBe('Example post');
});
