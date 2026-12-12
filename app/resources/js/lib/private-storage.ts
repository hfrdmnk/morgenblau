export type Storage = 'public' | 'switchable' | 'moving' | 'private';

export type PrivateStorage = {
    storage: Storage | '';
    sources: number;
    saves: number;
    standardfeed: number;
    move: { status: 'pending' | 'running' | 'done' | 'failed'; moved: number; total: number } | null;
};

export type SwitchPhase = 'public' | 'offer' | 'moving' | 'failed' | 'done';

const phaseByStatus = { pending: 'moving', running: 'moving', failed: 'failed', done: 'offer' } as const;
const offered = new Set(['switchable', 'moving']);

export function switchPhase({ storage, move }: PrivateStorage): SwitchPhase | null {
    if (storage === 'private') return 'done';
    if (storage === 'public') return 'public';
    if (!offered.has(storage)) return null;
    return move ? phaseByStatus[move.status] : 'offer';
}

export const BANNER_DISMISSED_KEY = 'morgenblau:private-storage-banner-dismissed';
export const OPEN_SWITCH_PARAM = 'make-private';
export const SWITCH_TIME = 'Switching takes a minute, and you can keep reading in the meantime.';

const number = new Intl.NumberFormat('en');

export function counted(n: number, one: string, many: string) {
    return `${number.format(n)} ${n === 1 ? one : many}`;
}

export function formatCount(n: number) {
    return number.format(n);
}

export function storedPrivately(storage: Storage | '' | null | undefined): boolean | null {
    if (storage === 'private' || storage === 'moving') return true;
    if (storage === 'public' || storage === 'switchable') return false;
    return null;
}
