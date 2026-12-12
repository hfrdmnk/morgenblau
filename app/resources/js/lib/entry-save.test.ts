import { GlobalRegistrator } from '@happy-dom/global-registrator';
import type { ErrorBag, Errors } from '@inertiajs/core';
import { afterAll, afterEach, beforeEach, expect, test } from 'bun:test';
import type { ReactElement } from 'react';
import { toast } from 'sonner';

GlobalRegistrator.register({ url: 'http://app.example.com/entry/abc' });
const { act } = await import('react');
const { renderPage, visits, answerVisits } = await import('../test/inertia');
const { createEntrySave } = await import('./entry-save');
type ReaderEntry = import('./reader').ReaderEntry;

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

beforeEach(async () => {
    const page = await renderPage(() => null, { url: '/entry/abc' });
    unmount = page.unmount;
});

afterEach(() => unmount());

afterAll(() => GlobalRegistrator.unregister());

const entry: ReaderEntry = {
    entrySlug: 'abc',
    title: 'Example',
    url: 'https://example.com/post',
    contentType: 'blogpost',
    publishedAt: '2026-10-30T00:00:00Z',
    body: null,
    source: { title: 'Example Publication', siteUrl: null, feedUrl: 'https://example.com/feed.xml' },
};

function failing(errors: Record<string, string>) {
    return { errors: errors as Errors & ErrorBag };
}

async function settled<T>(promise: Promise<T>) {
    let result!: T;
    await act(async () => {
        result = await promise;
    });
    return result;
}

const sent = () => visits.map((visit) => `${visit.method.toUpperCase()} ${visit.url} ${JSON.stringify(visit.data)}`);

test('a tag added while the save is in flight patches the record that save creates', async () => {
    answerVisits((page, visit) => {
        const tags = (visit.data as { tags?: string[] }).tags ?? [];
        return { ...page, flash: { saved: { rkey: '3new', tags } } };
    });

    const save = createEntrySave(entry)!;
    const saving = save.save();
    const tagging = save.setTags(['read-later']);
    expect(save.get()).toEqual({ saved: true, tags: ['read-later'], savedAt: expect.any(String) });
    expect(await settled(Promise.all([saving, tagging]))).toEqual([true, true]);

    expect(sent()).toEqual([
        'POST /saves {"itemUrl":"https://example.com/post","feedUrl":"https://example.com/feed.xml"}',
        'PATCH /saves/3new {"tags":["read-later"]}',
    ]);
    expect(save.get().tags).toEqual(['read-later']);
});

test('removing a save deletes its record', async () => {
    const save = createEntrySave({
        ...entry,
        savedState: { rkey: '3old', tags: [], savedAt: '2026-11-20T08:00:00Z' },
    })!;
    expect(await settled(save.remove())).toBe(true);

    expect(sent()).toEqual(['DELETE /saves/3old {}']);
    expect(save.get()).toEqual({ saved: false, tags: [], savedAt: null });
});

test('a failed tag change falls back to what the server confirmed', async () => {
    answerVisits((page) => ({
        ...page,
        props: { ...page.props, ...failing({ upstream_error: 'upstream PDS error' }) },
    }));
    const save = createEntrySave({
        ...entry,
        savedState: { rkey: '3old', tags: ['design'], savedAt: '2026-11-20T08:00:00Z' },
    })!;
    expect(await settled(save.setTags(['design', 'weekend']))).toBe(false);
    expect(save.get()).toEqual({ saved: true, tags: ['design'], savedAt: '2026-11-20T08:00:00Z' });
});

test('a failure drops the changes queued behind it, so the server keeps what the reader sees', async () => {
    answerVisits((page) => ({
        ...page,
        props: { ...page.props, ...failing({ conflict: 'This save changed elsewhere. Try again.' }) },
    }));
    const save = createEntrySave({
        ...entry,
        savedState: { rkey: '3old', tags: ['design'], savedAt: '2026-11-20T08:00:00Z' },
    })!;
    const changes = [save.setTags(['design', 'weekend']), save.setTags(['design', 'weekend', 'later'])];
    expect(await settled(Promise.all(changes))).toEqual([false, false]);

    expect(sent()).toEqual(['PATCH /saves/3old {"tags":["design","weekend"]}']);
    expect(save.get()).toEqual({ saved: true, tags: ['design'], savedAt: '2026-11-20T08:00:00Z' });
});

test('a save the reader’s host could not place offers Try again, which sends it again', async () => {
    const unsettled = 'Morgenblau couldn’t reach the service that hosts your account.';
    answerVisits((page) => ({
        ...page,
        props: { ...page.props, ...failing({ storage_check_failed: unsettled }) },
    }));
    const save = createEntrySave(entry)!;
    expect(await settled(save.save())).toBe(false);
    expect(save.get().saved).toBe(false);

    const shown = toast.getToasts().find((item) => 'title' in item && item.title === unsettled);
    const action =
        shown && 'action' in shown
            ? (shown.action as ReactElement<{ onClick: () => void; children: string }>)
            : undefined;
    expect(action?.props.children).toBe('Try again');

    answerVisits((page) => ({ ...page, flash: { saved: { rkey: '3new', tags: [] } } }));
    await act(async () => {
        action?.props.onClick();
        await new Promise((resolve) => setTimeout(resolve));
    });

    expect(sent()).toEqual([
        'POST /saves {"itemUrl":"https://example.com/post","feedUrl":"https://example.com/feed.xml"}',
        'POST /saves {"itemUrl":"https://example.com/post","feedUrl":"https://example.com/feed.xml"}',
    ]);
    expect(save.get().saved).toBe(true);
});
