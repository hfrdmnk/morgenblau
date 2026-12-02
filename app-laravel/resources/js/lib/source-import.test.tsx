import { GlobalRegistrator } from '@happy-dom/global-registrator';
import type { Page } from '@inertiajs/core';
import { afterAll, afterEach, beforeEach, expect, test } from 'bun:test';

import type { ImportBatch, ImportSource } from './source-import';

GlobalRegistrator.register({ url: 'http://app.example.com/settings/import' });
const { act } = await import('react');
const { renderPage, visits, answerVisits } = await import('../test/inertia');
const { importSources, prepareImport } = await import('./source-import');
const { subscriptionChanges } = await import('./add-source');
Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });

let unmount = () => {};
beforeEach(async () => {
    const page = await renderPage(() => null, { url: '/settings/import' });
    unmount = page.unmount;
});
afterEach(() => unmount());
afterAll(() => GlobalRegistrator.unregister());

const sources = Array.from({ length: 12 }, (_, i) => ({ feedUrl: `https://example.com/feed/${i}` }));

function answerBatches(reply: (batch: ImportSource[], call: number) => ImportBatch | Error) {
    let calls = 0;
    answerVisits((page: Page, visit) => {
        const result = reply((visit.data as { sources: ImportSource[] }).sources, ++calls);
        if (result instanceof Error) throw result;
        return { ...page, flash: { imported: result } };
    });
}

async function run(list: ImportSource[], onProgress: (done: number) => void = () => {}) {
    let outcome!: Awaited<ReturnType<typeof importSources>>;
    await act(async () => {
        outcome = await importSources(list, new AbortController().signal, onProgress);
    });
    return outcome;
}

test('preparing posts the provider and its file, and reads the flashed plan', async () => {
    answerVisits((page) => ({
        ...page,
        flash: { importPlan: { sources: sources.slice(0, 1), warnings: ['Skipped'] } },
    }));
    let plan!: Awaited<ReturnType<typeof prepareImport>>;
    await act(async () => {
        plan = await prepareImport({ provider: 'opml', opml: '<opml/>' });
    });
    expect(plan).toEqual({ sources: sources.slice(0, 1), warnings: ['Skipped'] });
    expect(visits.map(({ method, url, data }) => [method, url, data])).toEqual([
        ['post', '/sources/import/prepare', { provider: 'opml', opml: '<opml/>' }],
    ]);
});

test('confirmed added, updated and unchanged imports notify; failed imports do not', async () => {
    let notifications = 0;
    const listener = () => notifications++;
    subscriptionChanges.addEventListener('change', listener);
    try {
        for (const status of ['added', 'updated', 'unchanged']) {
            answerBatches(() => ({ added: 0, updated: 0, unchanged: 0, [status]: 1, failures: [] }));
            await run(sources.slice(0, 1));
        }
        expect(notifications).toBe(3);
        answerBatches(() => ({
            added: 0,
            updated: 0,
            unchanged: 0,
            failures: [{ feedUrl: sources[0].feedUrl, message: 'Unavailable' }],
        }));
        await run(sources.slice(0, 1));
        expect(notifications).toBe(3);
    } finally {
        subscriptionChanges.removeEventListener('change', listener);
    }
});

test('imports sequential five-source batches and aggregates distinct outcomes', async () => {
    const progress: number[] = [];
    answerBatches((batch) => ({ added: batch.length - 2, updated: 1, unchanged: 1, failures: [] }));
    const result = await run(sources, (done) => progress.push(done));
    expect(visits.map(({ url, data }) => [url, (data as { sources: unknown[] }).sources.length])).toEqual([
        ['/sources/import', 5],
        ['/sources/import', 5],
        ['/sources/import', 2],
    ]);
    expect(progress).toEqual([5, 10, 12]);
    expect(result).toEqual({ added: 6, updated: 3, unchanged: 3, failures: [], remaining: [], imported: sources });
});

test('partial failure retries only failed and unattempted sources', async () => {
    answerBatches(() => ({
        added: 3,
        updated: 1,
        unchanged: 0,
        failures: [{ feedUrl: sources[2].feedUrl, message: 'Unavailable' }],
    }));
    const result = await run(sources);
    expect(visits).toHaveLength(1);
    expect(result.remaining).toEqual([sources[2], ...sources.slice(5)]);
    expect(result.imported).toEqual([sources[0], sources[1], sources[3], sources[4]]);
    expect(result.added).toBe(3);
    expect(result.updated).toBe(1);
});

test('a lost batch response keeps every uncertain source without losing earlier success', async () => {
    answerBatches((batch, call) =>
        call === 2 ? new TypeError('Network error') : { added: batch.length, updated: 0, unchanged: 0, failures: [] },
    );
    const result = await run(sources);
    expect(visits).toHaveLength(2);
    expect(result.added).toBe(5);
    expect(result.remaining).toEqual(sources.slice(5));
    expect(result.imported).toEqual(sources.slice(0, 5));
    expect(result.error).toContain('retry safely');
});
