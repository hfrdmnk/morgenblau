import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, expect, jest, test } from 'bun:test';

GlobalRegistrator.register({ url: 'http://app.example.com/sources' });
jest.useFakeTimers();
const { act } = await import('react');
const { router } = await import('@inertiajs/react');
const { answerVisits, renderPage, visits } = await import('../test/inertia');
const { useSourcePolling } = await import('./use-source-polling');
import type { FeedSource } from './use-sources';
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

afterAll(() => {
    jest.useRealTimers();
    GlobalRegistrator.unregister();
});

type Work = { pendingFetches: number; sources: FeedSource[] };

const feed = (fetchStatus: FeedSource['fetchStatus'], muted?: boolean): FeedSource => ({
    rkey: fetchStatus,
    feedUrl: 'https://news.example.com/feed.xml',
    primary: false,
    fetchStatus,
    muted,
});

function Probe({ pendingFetches, sources }: Work) {
    useSourcePolling(pendingFetches, sources, ['sources', 'pendingFetches']);
    return null;
}

async function reloadsWithin(ms: number, work: Work) {
    answerVisits((page) => ({ ...page, props: { ...page.props, ...work } }));
    await act(async () => router.reload());
    await act(async () => jest.advanceTimersByTime(0));
    const before = visits.length;
    await act(async () => jest.advanceTimersByTime(ms));
    return visits.length - before;
}

test('sources poll only while a fetch is pending or an unmuted feed is retrying', async () => {
    const healthy = [feed('ready')];
    const retrying = [feed('ready'), feed('unavailable')];
    const muted = [feed('ready'), feed('unavailable', true)];
    const { unmount } = await renderPage((props) => <Probe {...(props as Work)} />, {
        url: '/sources',
        props: { pendingFetches: 0, sources: healthy },
    });

    expect(await reloadsWithin(60_000, { pendingFetches: 0, sources: healthy })).toBe(0);
    expect(await reloadsWithin(60_000, { pendingFetches: 0, sources: retrying })).toBe(4);
    expect(await reloadsWithin(5_000, { pendingFetches: 1, sources: retrying })).toBe(5);
    expect(await reloadsWithin(60_000, { pendingFetches: 0, sources: muted })).toBe(0);
    expect(await reloadsWithin(60_000, { pendingFetches: 0, sources: healthy })).toBe(0);

    unmount();
});
