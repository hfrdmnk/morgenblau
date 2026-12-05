import type { FeedSource, NewsletterSource } from '@/hooks/use-sources';

import { unsubscribe } from './add-source';
import { ApiError } from './api';
import { submit } from './inertia-submit';
import { newsletterSourceHref } from './paths';

export type EditableSource =
    | { kind: 'feed'; rkey: string; title: string; tags: string[] }
    | {
          kind: 'newsletter';
          id: string;
          title: string;
          tags: string[];
          stopped: boolean;
          canUnsubscribe: boolean;
          latestEntrySlug?: string;
      };

export const MAX_TAGS = 10;
export const MAX_TAG_LENGTH = 64;
export const MAX_TITLE_LENGTH = 128;

export const GONE = 'This source is no longer in your sources.';

export const REMOVAL = {
    feed: {
        title: (name: string) => `Delete “${name}”?`,
        description: 'Its posts leave your digest. Posts you saved stay in your Library.',
        action: 'Delete source',
        done: 'Source deleted',
        failed: 'Couldn’t delete this source.',
    },
    newsletter: {
        title: (name: string) => `Stop “${name}”?`,
        description:
            'Morgenblau deletes its unsaved issues and discards new mail from this sender. Saved issues stay in your Library, and you can resume the newsletter later.',
        action: 'Stop newsletter',
        done: 'Newsletter stopped',
        failed: 'Couldn’t stop this newsletter.',
    },
};

export const DELETION = {
    automatic: {
        title: (name: string) => `Unsubscribe from “${name}”?`,
        description:
            'Morgenblau asks the sender to remove your address, then deletes this newsletter and its unsaved issues. Saved issues stay in your Library.',
        action: 'Unsubscribe and delete',
        done: 'Unsubscribed and deleted',
    },
    manual: {
        title: (name: string) => `Delete “${name}”?`,
        description:
            'Unsubscribe manually, usually through the link at the bottom of an issue, then delete it here. Saved issues stay in your Library. If you don’t unsubscribe, its next issue shows up again as a new newsletter.',
        action: 'Delete newsletter',
        done: 'Newsletter deleted',
    },
};

export function isGone(error: unknown): boolean {
    return error instanceof ApiError && error.status === 404;
}

export function feedEditable(source: FeedSource, title: string): EditableSource {
    return { kind: 'feed', rkey: source.rkey, title, tags: source.tags ?? [] };
}

export function newsletterEditable(
    source: NewsletterSource,
    stopped: boolean,
): Extract<EditableSource, { kind: 'newsletter' }> {
    return {
        kind: 'newsletter',
        id: source.id,
        title: source.title,
        tags: source.tags,
        stopped,
        canUnsubscribe: source.canUnsubscribe,
        latestEntrySlug: source.latestEntrySlug,
    };
}

type EditableNewsletter = Extract<EditableSource, { kind: 'newsletter' }>;

const NEWSLETTER_PROPS = ['source', 'entries'];

function newsletterPath(source: EditableNewsletter): string {
    return newsletterSourceHref(source.id);
}

export function editNewsletter(
    source: EditableNewsletter,
    change: { title?: string; tags?: string[]; primary?: boolean },
) {
    return submit('patch', newsletterPath(source), { data: change, only: NEWSLETTER_PROPS });
}

export async function removeSource(source: EditableSource) {
    if (source.kind === 'feed') return unsubscribe(source.rkey);
    await submit('post', `${newsletterPath(source)}/stop`, { only: NEWSLETTER_PROPS });
}

export function unsubscribeNewsletter(source: EditableNewsletter) {
    return submit('post', `${newsletterPath(source)}/unsubscribe`);
}

export function deleteNewsletter(source: EditableNewsletter) {
    return submit('delete', newsletterPath(source));
}

export function resumeNewsletter(source: EditableNewsletter) {
    return submit('delete', `${newsletterPath(source)}/stop`, { only: NEWSLETTER_PROPS });
}

function codePoints(text: string): number {
    return [...text].length;
}

export function titleTooLong(title: string): boolean {
    return codePoints(title.trim()) > MAX_TITLE_LENGTH;
}

export function hasOverlongTag(input: string): boolean {
    return input.split(',').some((tag) => codePoints(tag.trim()) > MAX_TAG_LENGTH);
}

export function canAddTags(tags: string[], input: string): boolean {
    return tags.length < MAX_TAGS && input.trim() !== '' && !hasOverlongTag(input);
}

export function addTags(tags: string[], input: string): string[] {
    const next = [...tags];
    const seen = new Set(tags.map((tag) => tag.toLowerCase()));
    for (const raw of input.split(',')) {
        const tag = raw.trim();
        if (!tag || seen.has(tag.toLowerCase()) || next.length >= MAX_TAGS) continue;
        seen.add(tag.toLowerCase());
        next.push(tag);
    }
    return next;
}
