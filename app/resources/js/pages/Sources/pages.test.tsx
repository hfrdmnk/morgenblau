import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, spyOn, test } from 'bun:test';
import { toast } from 'sonner';

import { animateWithoutWebAnimations } from '../../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { reader, renderPage, settle, visits } = await import('../../test/inertia');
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
    visits.length = 0;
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
    const page = await renderPage(() => <Sources sources={[feed]} pendingFetches={0} />, { url: '/sources' });
    unmount = page.unmount;

    expect(page.container.textContent).toContain('Example Publication');
    expect(requested.filter((url) => url.startsWith('/api/'))).toEqual([]);
});

test('the sources page with no feeds offers an import', async () => {
    const page = await renderPage(() => <Sources sources={[]} pendingFetches={0} />, { url: '/sources' });
    unmount = page.unmount;

    expect(page.container.textContent).toContain('No feeds yet.');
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

test('each sources tab shows only its own list', async () => {
    const feeds = await renderPage(() => <Sources sources={[feed]} pendingFetches={0} />, { url: '/sources' });
    unmount = feeds.unmount;
    expect(feeds.container.textContent).toContain('Example Publication');
    expect(feeds.container.textContent).not.toContain('Newsletters');
    act(() => unmount());

    const letters = await renderPage(() => <Sources newsletters={{ active: [], stopped: [] }} />, {
        url: '/sources?view=newsletters',
    });
    unmount = letters.unmount;
    expect(letters.container.textContent).toContain('No newsletters yet.');
    expect(letters.container.textContent).not.toContain('Example Publication');
});

test('a save the reader’s sign-in no longer covers offers to sign in again', async () => {
    const errors = spyOn(toast, 'error').mockImplementation(() => 0);
    const container = await renderEditor({ selected: [feed.feedUrl], published: true }, (page, visit) =>
        visit.method === 'put'
            ? {
                  ...page,
                  props: Object.assign({}, page.props, {
                      errors: { reauth_required: 'Sign in again to publish your Recommendations.' },
                  }),
              }
            : page,
    );

    await click(
        [...container.querySelectorAll('[role="checkbox"]')].find((box) => box.textContent?.includes('Another')),
    );
    await click(button('Save'));

    const [message, options] = errors.mock.calls.at(-1) ?? [];
    errors.mockRestore();
    expect(message).toBe('Sign in again to publish your Recommendations.');
    expect(options?.action).toBeDefined();
});

async function renderEditor(
    draft: { selected: string[]; published: boolean },
    answer?: NonNullable<Parameters<typeof renderPage>[1]>['answer'],
) {
    const page = await renderPage(
        () => <Sources recommendations={draft} sources={[feed, other]} pendingFetches={0} />,
        { url: '/sources?view=recommendations', user: reader, answer },
    );
    unmount = page.unmount;
    return page.container;
}

const other = {
    ...feed,
    rkey: '3other',
    title: 'Another Example Journal',
    feedUrl: 'https://journal.example.com/feed.xml',
};

function button(name: string) {
    return [...document.querySelectorAll('button')].find((element) => element.textContent === name);
}

async function click(element: Element | null | undefined) {
    await act(async () => (element as HTMLElement).click());
    await settle();
}

async function type(input: HTMLInputElement, value: string) {
    await act(async () => {
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(input, value);
        input.dispatchEvent(new Event('input', { bubbles: true }));
    });
}

test('a curator confirms before their first selection goes public, and saves the list it shows', async () => {
    const saved = spyOn(toast, 'success').mockImplementation(() => 0);
    const container = await renderEditor({ selected: [], published: false });
    expect(button('Save and publish')?.disabled).toBe(true);

    await click(button(' Edit'));
    await type(
        document.querySelector<HTMLInputElement>('input[placeholder="@reader.example’s Recommendations"]')!,
        ' Slow Web Picks ',
    );
    await click(button('Done'));
    expect(container.querySelector('header h2')?.textContent).toBe('Slow Web Picks');

    await click(
        [...container.querySelectorAll('[role="checkbox"]')].find((box) => box.textContent?.includes('Another')),
    );
    await click(button('Save and publish'));
    expect(document.body.textContent).toContain('Publish your Recommendations?');
    expect(visits.filter(({ method }) => method === 'put')).toEqual([]);

    await click(button('Publish'));
    expect(visits.filter(({ method }) => method === 'put')).toEqual([
        {
            method: 'put',
            url: '/sources/recommendations',
            data: { name: 'Slow Web Picks', description: '', sources: ['https://journal.example.com/feed.xml'] },
        },
    ]);
    const [message] = saved.mock.calls.at(-1) ?? [];
    saved.mockRestore();
    expect(message).toBe('Recommendations published');
});

test('a published list goes offline when the curator clears it, without asking again', async () => {
    const saved = spyOn(toast, 'success').mockImplementation(() => 0);
    const container = await renderEditor({ selected: [feed.feedUrl], published: true });

    await click(
        [...container.querySelectorAll('[role="checkbox"]')].find((box) =>
            box.textContent?.includes('Example Publication'),
        ),
    );
    await click(button('Save'));

    expect(document.body.textContent).not.toContain('Publish your Recommendations?');
    expect(visits.filter(({ method }) => method === 'put')).toEqual([
        { method: 'put', url: '/sources/recommendations', data: { name: '', description: '', sources: [] } },
    ]);
    const [message] = saved.mock.calls.at(-1) ?? [];
    saved.mockRestore();
    expect(message).toBe('Recommendations saved');
});
