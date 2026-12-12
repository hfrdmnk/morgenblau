import { describe, expect, test } from 'bun:test';

import { storedPrivately, switchPhase, type PrivateStorage } from '@/lib/private-storage';

const reader = (
    storage: PrivateStorage['storage'],
    status?: 'pending' | 'running' | 'done' | 'failed',
): PrivateStorage => ({
    storage,
    sources: 3,
    saves: 5,
    standardfeed: 0,
    move: status ? { status, moved: 1, total: 8 } : null,
});

describe('the settings section', () => {
    test('offers the switch only to a reader whose host can keep their data private, and tells the rest they are public for now', () => {
        expect(switchPhase(reader('switchable'))).toBe('offer');
        expect(switchPhase(reader('public'))).toBe('public');
        expect(switchPhase(reader(''))).toBeNull();
    });

    test('shows progress while a move is queued or running, and the failure after it stops', () => {
        expect(switchPhase(reader('moving', 'pending'))).toBe('moving');
        expect(switchPhase(reader('moving', 'running'))).toBe('moving');
        expect(switchPhase(reader('moving', 'failed'))).toBe('failed');
    });

    test('shows the finished section to every private reader, with or without a move behind them', () => {
        expect(switchPhase(reader('private', 'done'))).toBe('done');
        expect(switchPhase(reader('private'))).toBe('done');
        expect(switchPhase(reader('private', 'failed'))).toBe('done');
    });
});

describe('the storage hints', () => {
    test('call a reader private from the moment they start the switch, and public while they still are', () => {
        expect(storedPrivately('private')).toBe(true);
        expect(storedPrivately('moving')).toBe(true);
        expect(storedPrivately('switchable')).toBe(false);
        expect(storedPrivately('public')).toBe(false);
    });

    test('say nothing about storage before Morgenblau has decided it', () => {
        expect(storedPrivately('')).toBeNull();
        expect(storedPrivately(null)).toBeNull();
    });
});
