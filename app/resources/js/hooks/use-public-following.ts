import { usePage } from '@inertiajs/react';
import { useState } from 'react';
import { toast } from 'sonner';

import { describeMutationError } from '@/lib/api';
import { submit } from '@/lib/inertia-submit';
import { PATHS } from '@/lib/paths';

export function usePublicFollowing() {
    const enabled = usePage().props.publicFollowing ?? undefined;
    const [busy, setBusy] = useState(false);

    async function set(next: boolean) {
        await submit('put', PATHS.publicFollowing, { data: { enabled: next }, only: ['publicFollowing'] });
    }

    async function toggle() {
        setBusy(true);
        try {
            await set(!enabled);
        } catch (error) {
            toast.error(describeMutationError(error, 'Couldn’t change your public list. Try again.'));
        } finally {
            setBusy(false);
        }
    }

    return { enabled, busy, toggle, set };
}
