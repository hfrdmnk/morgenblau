import { subscriptionChanges } from '@/lib/add-source';
import { describeMutationError } from '@/lib/api';
import { submit } from '@/lib/inertia-submit';
import { PATHS } from '@/lib/paths';

export type ImportSource = {
    feedUrl: string;
    title?: string;
    siteUrl?: string;
    tags?: string[];
};

export type ImportProvider = 'opml' | 'youtube' | 'skyreader' | 'glean';
export type ListProvider = Extract<ImportProvider, 'skyreader' | 'glean'>;
export type PrivateList = 'ask' | 'read' | 'declined' | 'unsupported' | 'unreadable';

export const LIST_NAMES: Record<ListProvider, string> = { skyreader: 'Skyreader', glean: 'Glean' };

export type ImportPlan = {
    sources: ImportSource[];
    warnings: string[];
    provider?: ListProvider;
    privateList?: PrivateList;
};
export type ImportBatch = {
    added: number;
    updated: number;
    unchanged: number;
    failures: { feedUrl: string; message: string }[];
};
export type ImportOutcome = ImportBatch & {
    remaining: ImportSource[];
    imported: ImportSource[];
    error?: string;
};

const IMPORT_PROPS = ['pendingFetches'];

export async function prepareImport(body: {
    provider: ImportProvider;
    opml?: string;
    csv?: string;
}): Promise<ImportPlan> {
    const page = await submit('post', PATHS.importPrepare, { data: body, only: IMPORT_PROPS });
    const plan = page.flash.importPlan;
    if (!plan) throw new Error('Couldn’t read these sources. Try again.');
    return plan;
}

export async function allowPrivateList(provider: ListProvider): Promise<ImportPlan | undefined> {
    const page = await submit('post', PATHS.importPrivate, { data: { provider } });
    if (page.flash.importFailure) throw new Error(page.flash.importFailure.message);
    return page.flash.importPlan;
}

async function importBatch(sources: ImportSource[]): Promise<ImportBatch> {
    const page = await submit('post', PATHS.sourceImport, { data: { sources }, only: IMPORT_PROPS });
    const result = page.flash.imported;
    if (!result) throw new Error('The connection was interrupted. You can retry safely.');
    return result;
}

export async function importSources(
    sources: ImportSource[],
    signal: AbortSignal,
    onProgress: (completed: number) => void,
): Promise<ImportOutcome> {
    const outcome: ImportOutcome = {
        added: 0,
        updated: 0,
        unchanged: 0,
        failures: [],
        remaining: [],
        imported: [],
    };
    for (let offset = 0; offset < sources.length; offset += 5) {
        if (signal.aborted) {
            outcome.remaining = sources.slice(offset);
            return outcome;
        }
        const batch = sources.slice(offset, offset + 5);
        try {
            const result = await importBatch(batch);
            outcome.added += result.added;
            outcome.updated += result.updated;
            outcome.unchanged += result.unchanged;
            outcome.failures.push(...result.failures);
            const failed = new Set(result.failures.map((failure) => failure.feedUrl));
            outcome.imported.push(...batch.filter((source) => !failed.has(source.feedUrl)));
            if (result.added + result.updated + result.unchanged > 0) {
                subscriptionChanges.dispatchEvent(new Event('change'));
            }
            onProgress(outcome.added + outcome.updated + outcome.unchanged);
            if (result.failures.length) {
                outcome.remaining = [
                    ...batch.filter((source) => failed.has(source.feedUrl)),
                    ...sources.slice(offset + 5),
                ];
                return outcome;
            }
        } catch (error) {
            outcome.error = describeMutationError(error, 'The connection was interrupted. You can retry safely.');
            outcome.remaining = sources.slice(offset);
            return outcome;
        }
    }
    return outcome;
}
