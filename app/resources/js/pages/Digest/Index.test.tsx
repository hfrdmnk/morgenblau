import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import { animateWithoutWebAnimations } from '../../test/web-animations';

GlobalRegistrator.register({ url: 'http://app.example.com/' });
animateWithoutWebAnimations();
const { act } = await import('react');
const { usePage } = await import('@inertiajs/react');
const { default: Digest } = await import('./Index');
const { default: Catchup } = await import('./Catchup');
const { answerVisits, renderPage, visits } = await import('../../test/inertia');
const { toDateKey } = await import('@/lib/digest-dates');
const { subscriptionChanges } = await import('@/lib/add-source');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

let cleanup = () => {};
afterEach(() => {
    cleanup();
    cleanup = () => {};
});
afterAll(() => GlobalRegistrator.unregister());

type DigestProps = Parameters<typeof Digest>[0];

function DigestPage() {
    return <Digest {...(usePage().props as DigestProps)} />;
}

function CatchupPage() {
    return <Catchup {...(usePage().props as Parameters<typeof Catchup>[0])} />;
}

const today = () => toDateKey(new Date());

function day(entries: unknown[], { hasActiveJob = false, date = today() } = {}) {
    return { date, entries, hasActiveJob };
}

async function renderDigest(props: Record<string, unknown>) {
    const { container, unmount } = await renderPage(() => <DigestPage />, { props });
    cleanup = unmount;
    await wait(20);
    return container;
}

const wait = (ms: number) => act(async () => new Promise((resolve) => setTimeout(resolve, ms)));

function feedEntry(slug: string, title: string, primary: boolean, extra: Record<string, unknown> = {}) {
    return {
        id: slug,
        entrySlug: slug,
        title,
        url: `https://publication.example.com/posts/${slug}`,
        contentType: 'blogpost',
        publishedAt: '2026-10-29T08:00:00Z',
        body: null,
        source: { title: `${title} source`, siteUrl: 'https://publication.example.com', faviconUrl: null, primary },
        ...extra,
    };
}

test('primary sources lead the digest with an excerpt, and an image only when the server offers one', async () => {
    const container = await renderDigest({
        hasSources: true,
        digest: day([
            feedEntry('newer', 'Newer ordinary post', false),
            feedEntry('pictured', 'Primary post with image', true, {
                body: '<p>First   paragraph.</p><p>Second <em>paragraph</em>.</p>',
                image: '/api/entries/pictured/image',
            }),
            feedEntry('plain', 'Primary post without image', true),
        ]),
    });
    const titles = [...container.querySelectorAll('h2, li a[href*="newer"]')].map((node) => node.textContent);
    expect(titles).toEqual(['Primary post with image', 'Primary post without image', 'Newer ordinary post']);
    expect(container.textContent).toContain('First paragraph. Second paragraph.');
    const images = [...container.querySelectorAll('img')].map((img) => img.getAttribute('src'));
    expect(images).toEqual(['/api/entries/pictured/image']);
});

test('a source with several posts keeps its latest in place and folds the rest beneath it', async () => {
    const linkblog = {
        title: 'Example Linkblog',
        siteUrl: 'https://links.example.com',
        feedUrl: 'https://links.example.com/rss',
        faviconUrl: null,
    };
    const post = (slug: string, source: Record<string, unknown>) => ({ ...feedEntry(slug, slug, false), source });
    const container = await renderDigest({
        hasSources: true,
        digest: day([
            post('links-latest', linkblog),
            post('weekly', {
                title: 'Example Weekly',
                siteUrl: 'https://links.example.com',
                feedUrl: 'https://weekly.example.com/feed',
                faviconUrl: null,
            }),
            post('links-older', linkblog),
            post('letter', { kind: 'newsletter', id: 'letters', title: 'Example Letters', siteUrl: null }),
            post('links-oldest', linkblog),
        ]),
    });
    const visible = () => [...container.querySelectorAll('a[href*="?from="]')].map((link) => link.textContent);
    expect(visible()).toEqual(['links-latest', 'weekly', 'letter']);

    const toggle = container.querySelector<HTMLButtonElement>('button[aria-expanded]');
    expect(toggle?.textContent).toBe('+2 more');
    await act(async () => toggle?.click());
    expect(visible()).toEqual(['links-latest', 'links-older', 'links-oldest', 'weekly', 'letter']);
});

const notes = {
    title: 'Example Notes',
    siteUrl: 'https://notes.example.com',
    feedUrl: 'https://notes.example.com/feed',
    faviconUrl: null,
};
const note = (slug: string) => ({ ...feedEntry(slug, slug, false), source: notes });

test('the digest polls while a sync collects, and an open group stays open when the newer post arrives', async () => {
    let container = await renderDigest({
        hasSources: true,
        digest: day([note('notes-a'), note('notes-b')], { hasActiveJob: true }),
    });
    const visible = () => [...container.querySelectorAll('a[href*="?from="]')].map((link) => link.textContent);
    await act(async () => container.querySelector<HTMLButtonElement>('button[aria-expanded]')?.click());
    answerVisits((page) => ({
        ...page,
        props: { ...page.props, digest: day([note('notes-new'), note('notes-a'), note('notes-b')]) },
    }));

    await wait(1200);
    expect(visits.some(({ method, url }) => method === 'get' && url === '/')).toBe(true);
    expect(visible()).toEqual(['notes-new', 'notes-a', 'notes-b']);

    act(() => cleanup());
    container = await renderDigest({
        hasSources: true,
        digest: day([note('notes-new'), note('notes-a'), note('notes-b')]),
    });
    expect(visible()).toEqual(['notes-new', 'notes-a', 'notes-b']);
});

test('the arrows and j/k walk the posts from the primary ones down, and Enter opens the one the pointer selected last', async () => {
    const container = await renderDigest({
        hasSources: true,
        digest: day([
            feedEntry('first-ordinary', 'First ordinary post', false, {
                source: {
                    title: 'Example Weekly',
                    siteUrl: 'https://weekly.example.com',
                    feedUrl: 'https://weekly.example.com/feed',
                },
            }),
            feedEntry('second-ordinary', 'Second ordinary post', false, {
                source: {
                    title: 'Example Notes',
                    siteUrl: 'https://notes.example.com',
                    feedUrl: 'https://notes.example.com/feed',
                },
            }),
            feedEntry('lead', 'Primary post', true),
        ]),
    });
    document.body.append(container);
    const opened: string[] = [];
    container.addEventListener(
        'click',
        (event) => {
            if (event.target instanceof HTMLAnchorElement) opened.push(event.target.textContent ?? '');
            event.preventDefault();
        },
        { capture: true },
    );
    const press = (key: string) =>
        act(async () => {
            (document.activeElement ?? document.body).dispatchEvent(
                new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true }),
            );
        });
    const selected = () => container.querySelector('[data-selected]')?.querySelector('[data-post-link]')?.textContent;

    await press('ArrowDown');
    expect(selected()).toBe('Primary post');
    await press('j');
    expect(selected()).toBe('First ordinary post');
    expect(document.activeElement?.textContent).toBe('First ordinary post');
    await press('k');
    await press('ArrowUp');
    expect(selected()).toBe('Primary post');

    const last = [...container.querySelectorAll('[data-post]')].at(-1)!;
    await act(async () =>
        last.dispatchEvent(
            new PointerEvent('pointermove', { bubbles: true, pointerType: 'mouse', clientX: 40, clientY: 40 }),
        ),
    );
    expect(selected()).toBe('Second ordinary post');
    await press('Enter');
    expect(opened).toEqual(['Second ordinary post']);
});

test('a reader without sources gets the first-run state, and one with sources a quiet day', async () => {
    let text = (await renderDigest({ hasSources: false, digest: day([]) })).textContent;
    expect(text).toContain('Nothing to read yet.');
    expect(text).not.toContain('A quiet day.');

    act(() => cleanup());
    text = (await renderDigest({ hasSources: true, digest: day([]) })).textContent;
    expect(text).toContain('A quiet day.');
});

test('an empty day keeps the digest skeleton while a sync is still collecting', async () => {
    const container = await renderDigest({ hasSources: true, digest: day([], { hasActiveJob: true }) });

    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(container.textContent).not.toContain('A quiet day.');
    expect(container.textContent).not.toContain('Nothing to read yet.');
});

test('adding a first source reloads the digest and never flashes the quiet-day copy', async () => {
    const container = await renderDigest({ hasSources: false, digest: day([]) });
    expect(container.textContent).toContain('Nothing to read yet.');
    answerVisits((page) => ({
        ...page,
        props: { ...page.props, hasSources: true, digest: day([], { hasActiveJob: true }) },
    }));

    await act(async () => {
        subscriptionChanges.dispatchEvent(new Event('change'));
    });
    await wait(20);

    expect(visits.some(({ url }) => url === '/')).toBe(true);
    expect(container.textContent).not.toContain('A quiet day.');
    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
});

test('only today links to the past week', async () => {
    const todays = await renderDigest({ hasSources: true, digest: day([feedEntry('today', 'Today post', false)]) });
    const link = [...todays.querySelectorAll('a')].find((a) => a.textContent === 'From the past week');
    expect(link?.getAttribute('href')).toBe('/catchup');

    act(() => cleanup());
    window.history.replaceState(null, '', '/?date=2026-10-01');
    try {
        const pastDay = await renderDigest({
            hasSources: true,
            digest: day([feedEntry('old', 'Old post', false)], { date: '2026-10-01' }),
        });
        expect(pastDay.textContent).toContain('Old post');
        expect(pastDay.textContent).not.toContain('From the past week');
    } finally {
        act(() => cleanup());
        window.history.replaceState(null, '', '/');
    }
});

test('the past week tells a reader without sources apart from a quiet week, and waits while a sync collects', async () => {
    const renderWeek = async (props: Record<string, unknown>) => {
        const { container, unmount } = await renderPage(() => <CatchupPage />, { props });
        cleanup = unmount;
        await wait(20);
        return container;
    };
    let container = await renderWeek({ hasSources: false, catchup: { entries: [], hasActiveJob: false } });
    expect(container.textContent).toContain('Nothing to catch up on yet.');
    expect(container.textContent).toContain('Add your first source');

    act(() => cleanup());
    container = await renderWeek({ hasSources: true, catchup: { entries: [], hasActiveJob: false } });
    expect(container.textContent).toContain('A quiet week.');

    act(() => cleanup());
    container = await renderWeek({ hasSources: true, catchup: { entries: [], hasActiveJob: true } });
    expect(container.querySelector('[aria-busy="true"]')).not.toBeNull();
    expect(container.textContent).not.toContain('A quiet week.');
});
