import { GlobalRegistrator } from '@happy-dom/global-registrator';
import type { ErrorBag, Errors } from '@inertiajs/core';
import { afterAll, afterEach, beforeEach, expect, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
const { act } = await import('react');
const { renderPage, visits, answerVisits } = await import('../test/inertia');
const { addSource, editSource, generatedCandidate, subscriptionChanges, unsubscribe } = await import('./add-source');
const { removeSource } = await import('./source-edit');
const { classifyMutationError } = await import('./api');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

beforeEach(async () => {
    const page = await renderPage(() => null, { url: '/sources' });
    unmount = page.unmount;
    answerVisits((page) => ({ ...page, flash: { subscribed: { rkey: '3example' } } }));
    counter.changes = 0;
});

afterEach(() => unmount());

afterAll(() => GlobalRegistrator.unregister());

function rejectWith(errors: Record<string, string>) {
    answerVisits((page) => ({ ...page, props: { ...page.props, errors: errors as Errors & ErrorBag } }));
}

async function settled<T>(promise: Promise<T>) {
    let result!: T;
    await act(async () => {
        result = await promise;
    });
    return result;
}

async function failure(promise: Promise<unknown>) {
    let caught: unknown;
    await act(async () => {
        await promise.catch((error: unknown) => {
            caught = error;
        });
    });
    return caught;
}

const counter = { changes: 0 };
subscriptionChanges.addEventListener('change', () => counter.changes++);

test('adding posts to /sources, keeps RSS titles and sends options only when set', async () => {
    await settled(addSource({ feedUrl: 'https://example.com/rss', title: 'Example' }));
    await settled(
        addSource({
            kind: 'standardfeed',
            publication: 'at://did:plc:example/site.standard.publication/test',
            title: 'Native',
            siteUrl: 'https://example.org',
        }),
    );
    await settled(
        addSource(
            { kind: 'standardfeed', publication: 'at://did:plc:example/site.standard.publication/tagged' },
            { tags: ['Friends'], primary: true },
        ),
    );
    await settled(addSource({ feedUrl: 'https://example.com/plain' }, { tags: [], primary: false }));

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual(Array(4).fill('post /sources'));
    expect(visits.map(({ data }) => data)).toEqual([
        { feedUrl: 'https://example.com/rss', title: 'Example' },
        { publication: 'at://did:plc:example/site.standard.publication/test', siteUrl: 'https://example.org' },
        { publication: 'at://did:plc:example/site.standard.publication/tagged', tags: ['Friends'], primary: true },
        { feedUrl: 'https://example.com/plain' },
    ]);
});

test('an addition answers with the subscription the server flashed', async () => {
    answerVisits((page) => ({ ...page, flash: { subscribed: { rkey: '3new', fetchRun: '01run' } } }));

    expect(await settled(addSource({ feedUrl: 'https://example.com/rss' }))).toEqual({
        rkey: '3new',
        fetchRun: '01run',
    });
});

test('a generated feed subscribes through the ordinary add path with its title and site', async () => {
    await settled(
        addSource(
            generatedCandidate({
                id: 'abc',
                feedUrl: 'https://app.example.com/feed/abc',
                title: 'Example Publication',
                siteUrl: 'https://news.example.com/',
                health: 'ok',
                healthReason: '',
                needsAnchor: false,
                items: [],
                itemCount: 12,
            }),
        ),
    );

    expect(visits.map(({ data }) => data)).toEqual([
        {
            feedUrl: 'https://app.example.com/feed/abc',
            title: 'Example Publication',
            siteUrl: 'https://news.example.com/',
        },
    ]);
});

test('notifies after each confirmed addition, and not after a failure', async () => {
    await settled(addSource({ feedUrl: 'https://example.com/first.xml' }));
    rejectWith({ upstream_error: 'upstream PDS error' });

    const error = await failure(addSource({ feedUrl: 'https://example.com/second.xml' }));

    expect(error).toMatchObject({ status: 502, message: 'upstream PDS error' });
    expect(counter.changes).toBe(1);
});

test('an addition the server did not confirm does not notify', async () => {
    answerVisits((page) => page);

    expect(await failure(addSource({ feedUrl: 'https://example.com/rss' }))).toBeInstanceOf(Error);
    expect(counter.changes).toBe(0);
});

test('failures keep the signals the sheets read', async () => {
    rejectWith({ reauth_required: 'sign in again to enable ATProto subscriptions' });
    expect(await failure(addSource({ feedUrl: 'https://example.com/rss' }))).toMatchObject({ isReauth: true });

    rejectWith({ storage_check_failed: 'Morgenblau couldn’t reach the service that hosts your account.' });
    const unsettled = await failure(addSource({ feedUrl: 'https://example.com/rss' }));
    expect(unsettled).toMatchObject({ status: 502, isStorageCheck: true, isReauth: false });
    expect(classifyMutationError(unsettled)).toBe('retry');

    rejectWith({ subscription: 'Pick either the RSS feed or the ATProto publication for a site, not both' });
    expect(await failure(addSource({ feedUrl: 'https://example.com/rss' }))).toMatchObject({
        status: 409,
        message: 'Pick either the RSS feed or the ATProto publication for a site, not both',
    });

    rejectWith({ not_found: 'not found' });
    expect(await failure(editSource('3gone', { title: 'Example' }))).toMatchObject({ status: 404 });

    rejectWith({ feedUrl: 'invalid feed URL' });
    expect(await failure(editSource('3la', { feedUrl: 'ftp://example.com' }))).toMatchObject({
        status: 400,
        message: 'invalid feed URL',
    });
});

test('editing patches the source and notifies once', async () => {
    await settled(editSource('rkey-1', { title: 'Example Publication' }));

    expect(visits.map(({ method, url, data }) => [method, url, data])).toEqual([
        ['patch', '/sources/rkey-1', { title: 'Example Publication' }],
    ]);
    expect(counter.changes).toBe(1);
});

test('unsubscribing and removing a feed delete it by its encoded rkey', async () => {
    await settled(unsubscribe('3kexample'));
    await settled(removeSource({ kind: 'feed', rkey: 'a/b', title: 'Example Publication', tags: [] }));

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual([
        'delete /sources/3kexample',
        'delete /sources/a%2Fb',
    ]);
});
