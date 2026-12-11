import { describe, expect, test } from 'bun:test';

import {
    completeTag,
    groupSaves,
    librarySort,
    libraryView,
    savedPhrase,
    tagSuggestions,
    type LibrarySave,
} from '@/lib/library';

const save = (title: string, createdAt: string, source?: string): LibrarySave => ({
    rkey: `${title}-${createdAt}`,
    itemUrl: `https://${source ?? 'example.com'}/${encodeURIComponent(title)}`,
    createdAt,
    title,
});

const titles = (groups: ReturnType<typeof groupSaves>) =>
    groups.map((group) => [group.title, group.saves.map((s) => s.title || 'Untitled')]);

describe('Library view and sort', () => {
    test('the view and sort come from the URL and fall back to title', () => {
        expect(libraryView('?view=everything')).toBe('everything');
        expect(libraryView('?tab=archived')).toBe('recent');
        expect(libraryView('')).toBe('recent');
        expect(librarySort('?view=everything&sort=site')).toBe('site');
        expect(librarySort('?sort=time')).toBe('time');
        expect(librarySort('?sort=newest')).toBe('title');
        expect(librarySort('')).toBe('title');
    });
});

describe('grouping everything', () => {
    const now = new Date(2026, 10, 27, 12);
    const saves = [
        save('zebra crossings', new Date(2026, 10, 20).toISOString(), 'b.example.com'),
        save('Árbol', new Date(2026, 9, 3).toISOString(), 'a.example.com'),
        save('apples', new Date(2026, 0, 15).toISOString(), 'b.example.com'),
        save('', new Date(2025, 11, 30).toISOString(), 'a.example.com'),
    ];

    test('time keeps the saved order and names the year only for earlier years', () => {
        expect(titles(groupSaves(saves, 'time', now))).toEqual([
            ['November', ['zebra crossings']],
            ['October', ['Árbol']],
            ['January', ['apples']],
            ['December 2025', ['Untitled']],
        ]);
    });

    test('title ignores case and accents, and an untitled save files under U', () => {
        expect(titles(groupSaves(saves, 'title', now))).toEqual([
            ['A', ['apples', 'Árbol']],
            ['U', ['Untitled']],
            ['Z', ['zebra crossings']],
        ]);
    });

    test('site groups by source and keeps each site’s saves newest first', () => {
        expect(titles(groupSaves(saves, 'site', now))).toEqual([
            ['a.example.com', ['Árbol', 'Untitled']],
            ['b.example.com', ['zebra crossings', 'apples']],
        ]);
    });
});

describe('saved phrase', () => {
    const now = new Date(2026, 10, 27, 9);
    test('reads as a sentence on either side of each boundary', () => {
        expect(savedPhrase(new Date(2026, 10, 27, 0, 5).toISOString(), now)).toBe('Saved to your Library today');
        expect(savedPhrase(new Date(2026, 10, 26, 23, 55).toISOString(), now)).toBe('Saved to your Library yesterday');
        expect(savedPhrase(new Date(2026, 10, 21, 12).toISOString(), now)).toBe('Saved to your Library 6 days ago');
        expect(savedPhrase(new Date(2026, 10, 20, 12).toISOString(), now)).toMatch(/^Saved to your Library on \D*20/);
    });
});

describe('Library tag suggestions', () => {
    test('a trailing #draft suggests the Library’s tags by prefix, keeping their order and skipping chosen ones', () => {
        const tags = ['design', 'travel', 'Design-notes', 'machine learning'];
        expect(tagSuggestions(tags, '#')).toEqual(['design', 'travel', 'Design-notes', 'machine learning']);
        expect(tagSuggestions(tags, 'why #DÉS')).toEqual(['design', 'Design-notes']);
        expect(tagSuggestions(tags, '#travel #')).toEqual(['design', 'Design-notes', 'machine learning']);
        expect(tagSuggestions(tags, '#des ')).toEqual([]);
        expect(tagSuggestions(tags, 'a#des')).toEqual([]);
        expect(tagSuggestions(tags, 'design')).toEqual([]);
        expect(tagSuggestions(tags, '#machine l')).toEqual(['machine learning']);
        expect(tagSuggestions(tags, '#machine learning ')).toEqual([]);
        expect(tagSuggestions(tags, '#machine learning #')).toEqual(['design', 'travel', 'Design-notes']);
    });

    test('a tag typed in full is suggested before longer, more used tags it begins', () => {
        const tags = ['life advice', 'Life'];
        expect(tagSuggestions(tags, '#lif')).toEqual(['life advice', 'Life']);
        expect(tagSuggestions(tags, '#LIFE')).toEqual(['Life', 'life advice']);
    });

    test('completing a tag replaces only the trailing #draft', () => {
        expect(completeTag('zürich #des', 'design')).toBe('zürich #design ');
        expect(completeTag('#', '$&')).toBe('#$& ');
        expect(completeTag('why #machine l', 'Machine learning')).toBe('why #Machine learning ');
    });
});
