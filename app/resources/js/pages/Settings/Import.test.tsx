import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import type { FeedSource } from '@/hooks/use-sources';
import type { ImportSource } from '@/lib/source-import';

GlobalRegistrator.register({ url: 'http://app.example.com/settings/import' });
const { act } = await import('react');
type ImportProps = import('react').ComponentProps<typeof import('./Import').default>;
const { default: ImportSources } = await import('./Import');
const { renderPage, settle, visits, answerVisits } = await import('../../test/inertia');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

let cleanup = () => {};
afterEach(() => {
    cleanup();
    cleanup = () => {};
});
afterAll(() => GlobalRegistrator.unregister());

const [healthy, firstUnavailable, secondUnavailable, waiting, failed, unattempted, unrelated] = [
    { feedUrl: 'https://healthy.example.com/feed.xml', title: 'Healthy Example Publication' },
    { feedUrl: 'https://first.example.com/feed.xml', title: 'First Unavailable Example Publication' },
    { feedUrl: 'https://second.example.com/feed.xml', title: 'Second Unavailable Example Publication' },
    { feedUrl: 'https://waiting.example.com/feed.xml', title: 'Unchecked Example Publication' },
    { feedUrl: 'https://failed.example.com/feed.xml', title: 'Failed Example Import' },
    { feedUrl: 'https://unattempted.example.com/feed.xml', title: 'Unattempted Example Import' },
    { feedUrl: 'https://unrelated.example.com/feed.xml', title: 'Unrelated Example Publication' },
];

function feed(source: ImportSource, fetchStatus: FeedSource['fetchStatus']): FeedSource {
    return { ...source, rkey: source.feedUrl, primary: false, fetchStatus };
}

async function click(name: string) {
    const control = [...document.querySelectorAll<HTMLElement>('button, [role="button"]')].find(
        (element) => element.textContent?.trim() === name,
    );
    expect(control).toBeDefined();
    await act(async () => control!.click());
}

async function importReceipt(
    sources: ImportSource[],
    feeds: FeedSource[],
    failedSources: ImportSource[] = [],
    pendingFetches: () => number = () => 0,
) {
    const page = await renderPage((props) => <ImportSources {...(props as ImportProps)} />, {
        url: '/settings/import',
        props: { pendingFetches: 0 },
    });
    const container = page.container;
    cleanup = page.unmount;
    answerVisits((current, visit) => {
        switch (visit.url) {
            case '/sources/import/prepare':
                return { ...current, url: '/settings/import', flash: { importPlan: { sources, warnings: [] } } };
            case '/sources/import': {
                const batch = (visit.data as { sources: ImportSource[] }).sources;
                return {
                    ...current,
                    url: '/settings/import',
                    flash: {
                        imported: {
                            added: batch.length - failedSources.length,
                            updated: 0,
                            unchanged: 0,
                            failures: failedSources.map((source) => ({
                                feedUrl: source.feedUrl,
                                message: 'Subscription could not be saved.',
                            })),
                        },
                    },
                };
            }
            case '/settings/import':
                return { ...current, props: { ...current.props, feeds, pendingFetches: pendingFetches() } };
            default:
                return current;
        }
    });
    await click('Import from Skyreader');
    await click('Import sources');
    await settle();
    expect(document.querySelector('[role="dialog"]')).not.toBeNull();
    const batches = visits
        .filter((visit) => visit.url === '/sources/import')
        .map((visit) => (visit.data as { sources: ImportSource[] }).sources);
    return { container, batches };
}

test('the rendered receipt lists only unavailable confirmed imports, in import order', async () => {
    const { batches } = await importReceipt(
        [healthy, firstUnavailable, secondUnavailable, waiting, failed, unattempted],
        [
            feed(failed, 'unavailable'),
            feed(secondUnavailable, 'unavailable'),
            feed(unrelated, 'unavailable'),
            feed(healthy, 'ready'),
            feed(waiting, 'waiting'),
            feed(firstUnavailable, 'unavailable'),
            feed(unattempted, 'unavailable'),
        ],
        [failed],
    );
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('Import paused');
    expect(dialog.textContent).toContain('4 added, 0 updated, 0 already up to date.');
    expect(batches).toEqual([[healthy, firstUnavailable, secondUnavailable, waiting, failed]]);
    await click('Morgenblau can’t fetch posts from 2 sources');
    const panel = dialog.querySelector('[data-slot="accordion-content"]')!;
    expect([...panel.querySelectorAll('li')].map((item) => item.textContent)).toEqual([
        'First Unavailable Example Publication',
        'Second Unavailable Example Publication',
    ]);
    expect(dialog.textContent).toContain('Retry remaining sources');
});

test('a single unavailable import has singular wording, and View sources closes and navigates', async () => {
    const { container } = await importReceipt(
        [firstUnavailable],
        [feed(unrelated, 'unavailable'), feed(firstUnavailable, 'unavailable')],
    );
    expect(document.querySelector('[role="dialog"]')!.textContent).toContain('Subscriptions saved');
    await click('Morgenblau can’t fetch posts from 1 source');
    expect(
        [...document.querySelectorAll('[data-slot="accordion-content"] li')].map((item) => item.textContent),
    ).toEqual(['First Unavailable Example Publication']);
    await click('View sources');
    await settle();
    expect(visits.at(-1)?.url).toBe('/sources');
    expect(window.location.pathname).toBe('/sources');
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(container.querySelector('h1')?.textContent).toBe('Import sources');
});

test('a healthy-only receipt has no warning even when other subscriptions are unavailable', async () => {
    await importReceipt([healthy], [feed(unrelated, 'unavailable'), feed(healthy, 'ready')]);
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('Subscriptions saved');
    expect(dialog.textContent).toContain('1 added, 0 updated, 0 already up to date.');
    expect(dialog.querySelector('[data-slot="accordion-trigger"]')).toBeNull();
    expect(dialog.textContent).not.toContain('Checking posts');
    await click('Done');
    expect(document.querySelector('[role="dialog"]')).toBeNull();
});

test('the receipt polls feed health only while the imported feeds are still being fetched', async () => {
    let fetching = 1;
    await importReceipt([healthy], [feed(healthy, 'waiting')], [], () => (fetching > 0 ? fetching-- : 0));
    const reloads = () => visits.filter((visit) => visit.url === '/settings/import').length;
    expect(reloads()).toBe(1);
    await act(() => Bun.sleep(2_200));
    expect(reloads()).toBe(2);
    await act(() => Bun.sleep(2_200));
    expect(reloads()).toBe(2);
});
