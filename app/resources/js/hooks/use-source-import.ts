import { usePage } from '@inertiajs/react';
import { useEffect, useRef, useState } from 'react';
import { toast } from 'sonner';

import { describeMutationError } from '@/lib/api';
import {
    allowPrivateList,
    importSources,
    prepareImport,
    type ImportOutcome,
    type ImportPlan,
    type ImportProvider,
    type ListProvider,
    type PrivateList,
} from '@/lib/source-import';

export type ImportState =
    | { kind: 'idle' }
    | { kind: 'preparing'; provider: string }
    | { kind: 'failed'; provider: string; message: string }
    | { kind: 'asking'; provider: ListProvider }
    | { kind: 'leaving'; provider: ListProvider }
    | { kind: 'unread'; provider: ListProvider; privateList: Exclude<PrivateList, 'ask' | 'read'> }
    | { kind: 'confirm'; plan: ImportPlan }
    | { kind: 'importing'; completed: number; total: number }
    | { kind: 'done'; outcome: ImportOutcome };

async function prepareImportBody(provider: ImportProvider, file?: File) {
    const field = provider === 'youtube' ? 'csv' : 'opml';
    if (file && file.size > 512 * 1024) throw new Error(`${field.toUpperCase()} files must be smaller than 512 KB.`);
    return { provider, [field]: await file?.text() };
}

function preparationError(error: unknown) {
    return describeMutationError(
        error,
        error instanceof Error ? error.message : 'Couldn’t read these sources. Try again.',
    );
}

function confirmPlan(plan: ImportPlan): ImportState {
    const { provider, privateList } = plan;
    if (provider && privateList === 'ask') return { kind: 'asking', provider };
    if (plan.sources.length > 0) return { kind: 'confirm', plan };
    if (provider && privateList && privateList !== 'read' && privateList !== 'ask')
        return { kind: 'unread', provider, privateList };
    toast('No sources to import');
    return { kind: 'idle' };
}

function returnedState(flash: ReturnType<typeof usePage>['flash']): ImportState {
    if (flash.importFailure) return { kind: 'failed', ...flash.importFailure };
    if (flash.importPlan) return confirmPlan(flash.importPlan);
    return { kind: 'idle' };
}

export function useSourceImport() {
    const { flash } = usePage();
    const [state, setState] = useState<ImportState>(() => returnedState(flash));
    const request = useRef<AbortController | null>(null);
    useEffect(() => () => request.current?.abort(), []);

    async function prepare(provider: ImportProvider, file?: File) {
        if (request.current) return;
        const controller = new AbortController();
        request.current = controller;
        setState({ kind: 'preparing', provider });
        try {
            const plan = await prepareImport(await prepareImportBody(provider, file));
            controller.signal.throwIfAborted();
            setState(confirmPlan(plan));
        } catch (error) {
            if (controller.signal.aborted) return;
            setState({ kind: 'failed', provider, message: preparationError(error) });
        } finally {
            request.current = null;
        }
    }

    async function startImport(
        plan: ImportPlan,
        previous: Pick<ImportOutcome, 'added' | 'updated' | 'unchanged' | 'imported'> = {
            added: 0,
            updated: 0,
            unchanged: 0,
            imported: [],
        },
    ) {
        if (request.current) return;
        const controller = new AbortController();
        request.current = controller;
        setState({
            kind: 'importing',
            completed: 0,
            total: plan.sources.length,
        });
        const outcome = await importSources(plan.sources, controller.signal, (completed) => {
            setState({
                kind: 'importing',
                completed,
                total: plan.sources.length,
            });
        });
        request.current = null;
        if (controller.signal.aborted) return;
        const combined = {
            ...outcome,
            added: previous.added + outcome.added,
            updated: previous.updated + outcome.updated,
            unchanged: previous.unchanged + outcome.unchanged,
            imported: [...previous.imported, ...outcome.imported],
        };
        setState({ kind: 'done', outcome: combined });
        if (combined.remaining.length > 0) {
            toast.error('Import paused', {
                description: 'Morgenblau couldn’t import some sources. Retry them in the import dialog.',
            });
        } else {
            toast.success('Subscriptions saved', {
                description: 'Morgenblau fetches their posts in the background.',
            });
        }
    }

    async function allow(provider: ListProvider) {
        setState({ kind: 'leaving', provider });
        try {
            await allowPrivateList(provider);
        } catch (error) {
            setState({ kind: 'failed', provider, message: preparationError(error) });
        }
    }

    return {
        state,
        prepare,
        allow,
        startImport,
        cancel: () => setState({ kind: 'idle' }),
    };
}
