import { GlobalRegistrator } from '@happy-dom/global-registrator';
import { afterAll, afterEach, expect, test } from 'bun:test';

import type { ReaderEntry } from '@/lib/reader';

GlobalRegistrator.register({ url: 'http://app.example.com/entry/example-issue' });
const { act } = await import('react');
const { NewsletterImages } = await import('./newsletter-images');
const { reader, renderPage, settle, visits } = await import('../test/inertia');

Object.assign(globalThis, { IS_REACT_ACT_ENVIRONMENT: true });
let unmount = () => {};

afterEach(() => {
    unmount();
    unmount = () => {};
});

afterAll(() => GlobalRegistrator.unregister());

function newsletterEntry(newsletter: Partial<NonNullable<ReaderEntry['newsletter']>>): ReaderEntry {
    return {
        entrySlug: 'example-issue',
        title: 'Example issue',
        contentType: 'newsletter',
        publishedAt: '2026-09-30T09:00:00Z',
        body: '<p>Example body</p>',
        source: { title: 'Example Letters', siteUrl: null },
        newsletter: {
            messageId: 'message-1',
            senderName: 'Example Letters',
            senderAddress: 'hello@letters.example.com',
            sentAt: null,
            hasBlockedRemoteImages: true,
            remoteImagesAllowed: false,
            ...newsletter,
        },
    };
}

const allowed = {
    ...newsletterEntry({ remoteImagesAllowed: true }),
    body: '<img src="https://images.example.com/cover.png">',
};

async function render(entry: ReaderEntry, onChange: (entry: ReaderEntry) => void = () => {}) {
    const page = await renderPage(() => <NewsletterImages newsletter={entry.newsletter!} onChange={onChange} />, {
        user: reader,
        props: { entry: allowed },
    });
    unmount = page.unmount;
    return page.container;
}

test('blocked newsletter images load only after the reader clicks', async () => {
    let changed: ReaderEntry | undefined;
    const container = await render(newsletterEntry({}), (entry) => {
        changed = entry;
    });

    expect(container.textContent).toContain('Remote images are blocked');
    expect(visits).toEqual([]);

    await act(async () => container.querySelector('button')!.click());
    await settle();

    expect(visits.map(({ method, url }) => `${method} ${url}`)).toEqual([
        'post /newsletters/messages/message-1/images',
    ]);
    expect(changed?.newsletter?.remoteImagesAllowed).toBe(true);
    expect(changed?.body).toBe(allowed.body);
});

test('no banner or request when nothing is blocked or images are already allowed', async () => {
    for (const newsletter of [{ hasBlockedRemoteImages: false }, { remoteImagesAllowed: true }]) {
        const container = await render(newsletterEntry(newsletter));
        expect(container.textContent).not.toContain('Remote images are blocked');
        expect(visits).toEqual([]);
        unmount();
        unmount = () => {};
    }
});
