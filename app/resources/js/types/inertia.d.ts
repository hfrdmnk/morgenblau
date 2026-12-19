import '@inertiajs/core';

import type { GeneratedSource } from '@/lib/add-source';
import type { Storage } from '@/lib/private-storage';
import type { ImportBatch, ImportPlan, ListProvider } from '@/lib/source-import';

export type AppProfile = {
    did: string;
    handle: string;
    displayName: string | null;
    avatar: string | null;
    isAdmin: boolean;
    feedbackEnabled: boolean;
    newsletterAddress: string | null;
};

declare module '@inertiajs/core' {
    export interface InertiaConfig {
        sharedPageProps: {
            name: string;
            status?: string | null;
            auth: { user: AppProfile | null };
            publicFollowing?: boolean | null;
            storage?: Storage | null;
        };
        flashDataType: {
            toast?: string;
            generated?: GeneratedSource;
            subscribed?: { rkey: string; fetchRun?: string };
            newsletterSaveId?: string;
            saved?: { rkey: string; tags: string[] };
            importPlan?: ImportPlan;
            importFailure?: { provider: ListProvider; message: string };
            imported?: ImportBatch;
            followed?: { followed: number; failed: string[] };
        };
    }
}
