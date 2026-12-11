import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import { animateWithoutWebAnimations } from '../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { AddSourceDialog, EditSourceSheet } = await import('./add-source-dialog');
const { renderPage, visits, answerVisits } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
const realFetch = globalThis.fetch;
let unmount = () => {};

afterEach(() => {
    act(() => unmount());
    globalThis.fetch = realFetch;
});

afterAll(() => GlobalRegistrator.unregister());

function respond(handler: (path: string, body: string) => Response) {
    globalThis.fetch = Object.assign(
        async (url: Parameters<typeof fetch>[0], init?: RequestInit) => {
            const { pathname, searchParams } = new URL(String(url), window.location.href);
            return handler(pathname, String(init?.body ?? JSON.stringify(Object.fromEntries(searchParams))));
        },
        { preconnect: realFetch.preconnect },
    );
}

function subscribed(rkey: string) {
    answerVisits((page) => ({ ...page, flash: { subscribed: { rkey } } }));
}

function mutations() {
    return visits.filter(({ method }) => method !== 'get').map(({ method, url, data }) => ({ method, url, data }));
}

async function settle() {
    await act(async () => {
        await new Promise((resolve) => setTimeout(resolve, 0));
    });
}

async function waitFor(text: string) {
    for (let tries = 0; tries < 100 && !document.body.textContent?.includes(text); tries++) {
        await act(async () => {
            await new Promise((resolve) => setTimeout(resolve, 20));
        });
    }
    expect(document.body.textContent).toContain(text);
}

async function findFeeds(site: string) {
    const page = await renderPage(() => <AddSourceDialog />);
    const container = page.container;
    unmount = () => {
        page.unmount();
        unmount = () => {};
    };
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="Add a source"]')!.click());
    await settle();
    const input = document.querySelector<HTMLInputElement>('#source-url')!;
    await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
        setter.call(input, site);
        input.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await act(async () => input.form!.requestSubmit());
}

function announced() {
    return [...document.querySelectorAll('[role="status"]')].map((node) => node.textContent?.trim()).filter(Boolean);
}

test('the generate offer is not read out wholesale by a surrounding live region', async () => {
    respond(() => Response.json({ candidates: [], existingSubscriptions: [] }));
    await findFeeds('news.example.com');
    await waitFor('Morgenblau found no feed');
    const offer = [...document.querySelectorAll('p')].find((node) =>
        node.textContent?.startsWith('Morgenblau found no feed'),
    );
    expect(offer).toBeDefined();
    expect(offer!.closest('[aria-live]')).toBeNull();
});

test('a page without a feed is announced along with the offer to generate one', async () => {
    respond(() => Response.json({ candidates: [], existingSubscriptions: [] }));
    await findFeeds('news.example.com');
    await waitFor('Morgenblau found no feed');
    expect(announced()).toEqual(['Morgenblau found no feed on this page.']);
});

test('found feeds are announced in one short line', async () => {
    respond(() =>
        Response.json({
            candidates: [
                { feedUrl: 'https://news.example.com/rss.xml', title: 'Example Publication' },
                { feedUrl: 'https://news.example.com/atom.xml', title: 'Example Publication (Atom)' },
            ],
            existingSubscriptions: [],
        }),
    );
    await findFeeds('news.example.com');
    await waitFor('Available feeds');
    expect(document.querySelector('ul[aria-labelledby]')!.closest('[aria-live]')).toBeNull();
    expect(announced()).toEqual(['Morgenblau found 2 feeds.']);
});

function screen() {
    return [...document.querySelectorAll<HTMLElement>('.overscroll-contain > [tabindex="-1"]')].find(
        (node) => !node.hidden,
    )!;
}

async function press(text: string) {
    await waitFor(text);
    const button = [...screen().querySelectorAll('button')].find((node) => node.textContent?.includes(text));
    expect(button).toBeDefined();
    await act(async () => button!.click());
    await settle();
}

async function back() {
    await act(async () => document.querySelector<HTMLButtonElement>('[aria-label="Back"]')!.click());
    await settle();
}

test('the publication follows its site’s second RSS feed through removal and re-adding in the sheet', async () => {
    const atom = 'https://news.example.com/atom.xml';
    respond((url) => {
        if (url.endsWith('/sources/candidates'))
            return Response.json({
                candidates: [
                    { feedUrl: 'https://news.example.com/rss.xml', title: 'Example RSS' },
                    { feedUrl: atom, title: 'Example Atom' },
                    {
                        kind: 'standardfeed',
                        publication: 'at://did:plc:example/site.standard.publication/self',
                        title: 'Example Standard',
                        subscribedVia: { kind: 'rss' },
                    },
                ],
                existingSubscriptions: [{ feedUrl: atom, rkey: 'atom-rkey', title: 'Example Atom' }],
            });
        if (url.endsWith('/sources/profile')) return Response.json({ profile: null });
        if (url.endsWith('/sources/previews')) return Response.json({ items: [] });
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    const followedNote = 'You follow this site through its RSS feed';
    await findFeeds('news.example.com');
    subscribed('atom-again');

    await press('Example Standard');
    await waitFor(followedNote);
    expect(screen().textContent).toContain(followedNote);

    await back();
    await press('Example Atom');
    await press('Remove from sources');
    await back();
    await press('Example Standard');
    expect(screen().textContent).not.toContain(followedNote);
    expect(screen().textContent).toContain('Add to sources');

    await back();
    await press('Example Atom');
    await press('Add to sources');
    await press('Example Standard');
    expect(screen().textContent).toContain(followedNote);
});

test('a feed already in the reader’s sources opens for editing and saves the change to that source', async () => {
    const atom = 'https://news.example.com/atom.xml';
    respond((url) => {
        if (url.endsWith('/sources/candidates'))
            return Response.json({
                candidates: [{ feedUrl: atom, title: 'Example Atom' }],
                existingSubscriptions: [{ feedUrl: atom, rkey: 'atom-rkey', title: 'Example Atom' }],
            });
        if (url.endsWith('/sources/feeds'))
            return Response.json([
                { rkey: 'atom-rkey', feedUrl: atom, title: 'Example Atom', primary: false, fetchStatus: 'ready' },
            ]);
        if (url.endsWith('/sources/profile')) return Response.json({ profile: null });
        if (url.endsWith('/sources/previews')) return Response.json({ items: [] });
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    await findFeeds('news.example.com');

    await press('Example Atom');
    await waitFor('Open source page');
    expect(screen().textContent).toContain('In your sources');
    expect(screen().textContent).not.toContain('Remove from sources');
    expect(screen().querySelector('a[href="/sources/atom-rkey"]')).not.toBeNull();

    await act(async () => screen().querySelector<HTMLElement>('[role="switch"]')!.click());
    await press('Save changes');
    expect(mutations()).toEqual([{ method: 'patch', url: '/sources/atom-rkey', data: { primary: true } }]);
});

test('a YouTube channel added without Shorts follows its long-form feed and reads as already followed', async () => {
    const all = 'https://www.youtube.com/feeds/videos.xml?channel_id=UCabcdefghijklmnopqrstuv';
    const longForm = 'https://www.youtube.com/feeds/videos.xml?playlist_id=UULFabcdefghijklmnopqrstuv';
    const previewed: string[] = [];
    respond((url, body) => {
        if (url.endsWith('/sources/candidates'))
            return Response.json({
                candidates: [{ feedUrl: all, title: 'Example Channel' }],
                existingSubscriptions: [],
            });
        if (url.endsWith('/sources/profile')) return Response.json({ profile: null });
        if (url.endsWith('/sources/previews')) {
            previewed.push(JSON.parse(body).feedUrl);
            return Response.json({ items: [] });
        }
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    await findFeeds('https://www.youtube.com/@example');
    subscribed('long-rkey');
    await press('Example Channel');
    await waitFor('Exclude Shorts');
    const label = [...screen().querySelectorAll('label')].find((node) => node.textContent?.includes('Exclude Shorts'))!;
    const toggle = screen().querySelector<HTMLElement>(`[role="switch"][aria-labelledby="${label.id}"]`)!;
    expect(toggle.getAttribute('aria-checked')).toBe('false');
    await act(async () => toggle.click());
    await settle();
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    expect(previewed).toEqual([all, longForm]);

    await press('Add to sources');
    expect(mutations()).toEqual([
        { method: 'post', url: '/sources', data: { feedUrl: longForm, title: 'Example Channel' } },
    ]);
    await waitFor('In your sources');
});

test('during a YouTube outage the sheet says why there is no preview and still adds the channel', async () => {
    const feed = 'https://www.youtube.com/feeds/videos.xml?channel_id=UCabcdefghijklmnopqrstuv';
    respond((url) => {
        if (url.endsWith('/sources/candidates'))
            return Response.json({
                candidates: [{ feedUrl: feed, title: 'Example Channel' }],
                existingSubscriptions: [],
            });
        if (url.endsWith('/sources/profile')) return Response.json({ profile: null });
        if (url.endsWith('/sources/previews'))
            return Response.json(
                { code: 'youtube_down', message: 'YouTube’s feeds are down right now' },
                { status: 502 },
            );
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    await findFeeds('https://www.youtube.com/@example');
    subscribed('channel-rkey');
    await press('Example Channel');
    await waitFor('YouTube’s feeds are down right now');
    expect(screen().textContent).not.toContain('Recent posts couldn’t be loaded.');

    await press('Add to sources');
    expect(mutations().map(({ data }) => (data as { feedUrl: string }).feedUrl)).toEqual([feed]);
    await waitFor('In your sources');
});

test('editing a channel followed without Shorts renames it and brings Shorts back in one change', async () => {
    const all = 'https://www.youtube.com/feeds/videos.xml?channel_id=UCabcdefghijklmnopqrstuv';
    const longForm = 'https://www.youtube.com/feeds/videos.xml?playlist_id=UULFabcdefghijklmnopqrstuv';
    const previewed: string[] = [];
    let changed = 0;
    respond((url, body) => {
        if (url.endsWith('/sources/previews')) {
            previewed.push(JSON.parse(body).feedUrl);
            return Response.json({ items: [] });
        }
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    const source = {
        rkey: 'long-rkey',
        kind: 'rss' as const,
        feedUrl: longForm,
        title: 'Example Channel',
        primary: false,
        tags: ['video'],
        fetchStatus: 'ready' as const,
    };
    const page = await renderPage(() => <EditSourceSheet onChanged={() => changed++} source={source} />);
    const container = page.container;
    unmount = () => {
        page.unmount();
        unmount = () => {};
    };
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label="Edit Example Channel"]')!.click());
    await waitFor('Exclude Shorts');
    const saveButton = () =>
        [...screen().querySelectorAll('button')].find((node) => node.textContent?.includes('Save changes'))!;
    expect(saveButton().disabled).toBe(true);
    const label = [...screen().querySelectorAll('label')].find((node) => node.textContent?.includes('Exclude Shorts'))!;
    const toggle = screen().querySelector<HTMLElement>(`[role="switch"][aria-labelledby="${label.id}"]`)!;
    expect(toggle.getAttribute('aria-checked')).toBe('true');
    await act(async () => toggle.click());
    await settle();
    expect(saveButton().disabled).toBe(false);
    await act(async () => toggle.click());
    await settle();
    expect(saveButton().disabled).toBe(true);
    await act(async () => toggle.click());
    await settle();

    const name = document.querySelector<HTMLInputElement>('input[aria-label="Name"]')!;
    expect(name.value).toBe('Example Channel');
    expect(
        name.form?.contains(saveButton()),
        'The name sits in the header, so only its form owner lets Enter in it save.',
    ).toBe(true);
    await act(async () => {
        const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!;
        setter.call(name, 'Example Videos');
        name.dispatchEvent(new Event('input', { bubbles: true }));
    });
    await press('Save changes');
    expect(previewed).toEqual([longForm, all, longForm, all]);
    expect(mutations()).toEqual([
        { method: 'patch', url: '/sources/long-rkey', data: { title: 'Example Videos', feedUrl: all } },
    ]);
    expect(changed).toBe(1);
});

test('an untitled feed with a long address can be added and edited without renaming it', async () => {
    const long = `https://news.example.com/feed.xml?${'utm_source=example&'.repeat(8)}x=1`;
    const tooLong = 'N'.repeat(129);
    respond((url) => {
        if (url.endsWith('/sources/candidates'))
            return Response.json({ candidates: [{ feedUrl: long }], existingSubscriptions: [] });
        if (url.endsWith('/sources/profile')) return Response.json({ profile: null });
        if (url.endsWith('/sources/previews')) return Response.json({ items: [] });
        if (url.endsWith('/sources/tags')) return Response.json({ tags: [] });
        throw new Error(`unexpected ${url}`);
    });
    const button = (text: string) =>
        [...screen().querySelectorAll('button')].find((node) => node.textContent?.includes(text))!;
    const name = () => document.querySelector<HTMLInputElement>('input[aria-label="Name"]')!;
    const type = async (value: string) =>
        act(async () => {
            Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')!.set!.call(name(), value);
            name().dispatchEvent(new Event('input', { bubbles: true }));
        });

    await findFeeds('news.example.com');
    subscribed('long-rkey');
    await press(long);
    await waitFor('Add to sources');
    expect(name().value).toBe(long);
    expect(name().getAttribute('aria-invalid')).toBe('false');
    expect(button('Add to sources').disabled).toBe(false);
    expect(name().getAttribute('aria-describedby')).toBeNull();
    await type(tooLong);
    expect(name().getAttribute('aria-invalid')).toBe('true');
    expect(button('Add to sources').disabled).toBe(true);
    expect(document.getElementById(name().getAttribute('aria-describedby')!)?.textContent).toContain(
        'Names can be up to 128 characters.',
    );
    await type(long);
    await press('Add to sources');
    expect(mutations()).toEqual([{ method: 'post', url: '/sources', data: { feedUrl: long } }]);
    act(() => unmount());

    const source = {
        rkey: 'long-rkey',
        kind: 'rss' as const,
        feedUrl: long,
        primary: false,
        fetchStatus: 'waiting' as const,
    };
    const page = await renderPage(() => <EditSourceSheet onChanged={() => {}} source={source} />);
    const container = page.container;
    unmount = () => {
        page.unmount();
        unmount = () => {};
    };
    await act(async () => container.querySelector<HTMLButtonElement>('[aria-label^="Edit "]')!.click());
    await waitFor('Save changes');
    expect(name().getAttribute('aria-invalid')).toBe('false');
    const primary = [...screen().querySelectorAll('label')].find((node) => node.textContent?.includes('Primary'))!;
    await act(async () =>
        screen().querySelector<HTMLElement>(`[role="switch"][aria-labelledby="${primary.id}"]`)!.click(),
    );
    await settle();
    expect(button('Save changes').disabled).toBe(false);
    await press('Save changes');
    expect(mutations()).toEqual([{ method: 'patch', url: '/sources/long-rkey', data: { primary: true } }]);
});
