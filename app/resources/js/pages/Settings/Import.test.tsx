import { GlobalRegistrator } from '@happy-dom/global-registrator';
import type { Page } from '@inertiajs/core';
import { afterAll, afterEach, expect, test } from 'bun:test';
import { isValidElement, type ReactNode } from 'react';
import { createRoot } from 'react-dom/client';
import { toast } from 'sonner';

import type { FeedSource } from '@/hooks/use-sources';
import type { ImportPlan, ImportSource } from '@/lib/source-import';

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
    toast.dismiss();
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
    const confirmation = document.querySelector('[role="dialog"]');
    await click('Import sources');
    await settle();
    expect(document.querySelector('[role="dialog"]') === confirmation).toBe(true);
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

async function renderImport(flash: Page['flash'] = {}) {
    const page = await renderPage((props) => <ImportSources {...(props as ImportProps)} />, {
        url: '/settings/import',
        props: { pendingFetches: 0 },
        flash,
    });
    cleanup = page.unmount;
    return page;
}

function toasts() {
    return toast.getToasts().map((shown) => ({
        type: 'type' in shown ? shown.type : undefined,
        icon: 'icon' in shown ? shown.icon : undefined,
        title: 'title' in shown ? shown.title : undefined,
        description: 'description' in shown ? shown.description : undefined,
        action:
            'action' in shown && isValidElement<{ children: ReactNode }>(shown.action)
                ? shown.action.props.children
                : undefined,
    }));
}

async function clickToastAction() {
    const [shown] = toast.getToasts();
    const host = document.createElement('div');
    document.body.append(host);
    const root = createRoot(host);
    await act(async () => root.render('action' in shown ? (shown.action as ReactNode) : null));
    await act(async () => host.querySelector('button')!.click());
    await settle();
    act(() => root.unmount());
    host.remove();
}

function answerPrepare(plan: ImportPlan) {
    answerVisits((current, visit) =>
        visit.url === '/sources/import/prepare' ? { ...current, flash: { importPlan: plan } } : current,
    );
}

test('a private list is asked for in a dialog, and only Continue sends the reader to their account', async () => {
    await renderImport();
    answerPrepare({ sources: [], warnings: [], provider: 'skyreader', privateList: 'ask' });
    await click('Import from Skyreader');
    await settle();
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.querySelector('h2')?.textContent).toBe('Your Skyreader data is private');
    expect(dialog.textContent).toContain('Your account asks you first');
    expect(visits.some((visit) => visit.url === '/sources/import/private')).toBe(false);

    await click('Cancel');
    await settle();
    expect(document.querySelector('[role="dialog"]')).toBeNull();

    await click('Import from Skyreader');
    await settle();
    await click('Continue to your account');
    await settle();
    expect(visits.filter((visit) => visit.url === '/sources/import/private').map((visit) => visit.data)).toEqual([
        { provider: 'skyreader' },
    ]);
});

test('when the account refuses to ask, Continue lands on the public list with its notice', async () => {
    await renderImport();
    answerVisits((current, visit) => {
        switch (visit.url) {
            case '/sources/import/prepare':
                return {
                    ...current,
                    flash: { importPlan: { sources: [], warnings: [], provider: 'skyreader', privateList: 'ask' } },
                };
            case '/sources/import/private':
                return {
                    ...current,
                    flash: {
                        importPlan: {
                            sources: [healthy],
                            warnings: [],
                            provider: 'skyreader',
                            privateList: 'unreadable',
                        },
                    },
                };
            default:
                return current;
        }
    });
    await click('Import from Skyreader');
    await settle();
    await click('Continue to your account');
    await settle();
    const dialogs = document.querySelectorAll('[role="dialog"]');
    expect(dialogs).toHaveLength(1);
    expect(dialogs[0].textContent!.startsWith('Import 1 source?')).toBe(true);
    expect(dialogs[0].textContent).toContain('couldn’t read your private Skyreader list');
    expect([...dialogs[0].querySelectorAll('button')].every((button) => !button.disabled)).toBe(true);
});

test('returning from the account opens only the confirm dialog, with a toast that the list is readable', async () => {
    await renderImport({
        importPlan: { sources: [healthy], warnings: [], provider: 'skyreader', privateList: 'read' },
    });
    const dialogs = document.querySelectorAll('[role="dialog"]');
    expect(dialogs).toHaveLength(1);
    expect(dialogs[0].textContent!.startsWith('Import 1 source?')).toBe(true);
    expect(dialogs[0].textContent).not.toContain('Morgenblau can read');
    expect(toasts()).toEqual([
        {
            type: 'success',
            icon: undefined,
            title: 'Morgenblau can read your Skyreader list',
            description: undefined,
            action: undefined,
        },
    ]);
});

test('a reader whose list Morgenblau reads without asking gets the dialog and no toast', async () => {
    await renderImport();
    answerPrepare({ sources: [healthy], warnings: [], provider: 'skyreader', privateList: 'read' });
    await click('Import from Skyreader');
    await settle();
    expect(document.querySelector('[role="dialog"] h2')?.textContent).toBe('Import 1 source?');
    expect(toasts()).toEqual([]);
});

test('a declined list with public sources says inside the confirm dialog, below its body, that only those are listed', async () => {
    await renderImport({
        importPlan: { sources: [healthy], warnings: [], provider: 'glean', privateList: 'declined' },
    });
    const dialog = document.querySelector('[role="dialog"]')!;
    const text = dialog.textContent!;
    const notice =
        'Morgenblau didn’t get permission to read your private Glean list, so only the sources Glean shares publicly are here. Try again';
    expect(text.startsWith('Import 1 source?')).toBe(true);
    expect(text.indexOf(notice)).toBeGreaterThan(text.indexOf('Morgenblau adds the new sources.'));
    expect(text.indexOf(notice)).toBeLessThan(text.indexOf('Cancel'));
    expect(toasts()).toEqual([]);
});

test('the notice’s Try again starts the consent trip and holds the confirm dialog until the browser leaves', async () => {
    await renderImport({
        importPlan: { sources: [healthy], warnings: [], provider: 'skyreader', privateList: 'unreadable' },
    });
    await click('Try again');
    await settle();
    expect(visits.at(-1)).toMatchObject({ url: '/sources/import/private', data: { provider: 'skyreader' } });
    const dialogs = document.querySelectorAll('[role="dialog"]');
    expect(dialogs).toHaveLength(1);
    expect(dialogs[0].textContent!.startsWith('Import 1 source?')).toBe(true);
    const buttons = [...dialogs[0].querySelectorAll('button')].map((button) => [button.textContent, button.disabled]);
    expect(buttons).toEqual([
        ['Try again', true],
        ['Cancel', true],
        ['Import sources', true],
    ]);
});

test('a host without private lists has nothing to retry, so its notice has no Try again', async () => {
    await renderImport({
        importPlan: { sources: [healthy], warnings: [], provider: 'skyreader', privateList: 'unsupported' },
    });
    const dialog = document.querySelector('[role="dialog"]')!;
    expect(dialog.textContent).toContain('can’t keep private lists yet, so only the sources Skyreader shares publicly');
    expect([...dialog.querySelectorAll('button')].map((button) => button.textContent)).toEqual([
        'Cancel',
        'Import sources',
    ]);
});

test('a declined list without public sources is a one-line error toast whose Try again starts the consent trip again', async () => {
    const { container } = await renderImport({
        importPlan: { sources: [], warnings: [], provider: 'glean', privateList: 'declined' },
    });
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(toasts()).toEqual([
        {
            type: 'error',
            icon: undefined,
            title: 'Glean import declined',
            description: undefined,
            action: 'Try again',
        },
    ]);
    await clickToastAction();
    expect(visits.at(-1)).toMatchObject({ url: '/sources/import/private', data: { provider: 'glean' } });
    expect(toasts()).toEqual([]);
});

test('an unreadable list without public sources is an error toast with Try again', async () => {
    await renderImport({
        importPlan: { sources: [], warnings: [], provider: 'skyreader', privateList: 'unreadable' },
    });
    expect(toasts()).toEqual([
        {
            type: 'error',
            icon: undefined,
            title: 'Couldn’t read Skyreader list',
            description: undefined,
            action: 'Try again',
        },
    ]);
});

test('a host without private lists points to an OPML export in an error toast without a retry', async () => {
    await renderImport({
        importPlan: { sources: [], warnings: [], provider: 'skyreader', privateList: 'unsupported' },
    });
    expect(document.querySelector('[role="dialog"]')).toBeNull();
    expect(toasts()).toEqual([
        {
            type: 'error',
            icon: undefined,
            title: 'Nothing to import from Skyreader',
            description:
                'Your account’s host can’t keep private lists yet. Export an OPML file from Skyreader and import it above.',
            action: undefined,
        },
    ]);
});
