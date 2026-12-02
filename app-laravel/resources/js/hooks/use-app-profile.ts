import { usePage } from '@inertiajs/react';

import type { AppProfile } from '@/types/inertia';

export function useAppProfile(): AppProfile | null {
    return usePage().props.auth.user;
}
