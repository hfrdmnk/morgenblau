import type { Page, RequestPayload, VisitHelperOptions } from '@inertiajs/core';
import { router } from '@inertiajs/react';

import { ApiError } from '@/lib/api';

type MutationMethod = 'post' | 'put' | 'patch' | 'delete';

type SubmitOptions = { data?: RequestPayload; only?: string[] };

export function mutate(method: MutationMethod, url: string, data: RequestPayload, options: VisitHelperOptions) {
    if (method === 'delete') router.delete(url, { ...options, data });
    else router[method](url, data, options);
}

export function failureMessage(data: unknown, status: number): string {
    if (data && typeof data === 'object' && 'message' in data && typeof data.message === 'string') return data.message;
    return `Request failed (${status})`;
}

export function submit(method: MutationMethod, url: string, { data = {}, only }: SubmitOptions = {}): Promise<Page> {
    return new Promise((resolve, reject) => {
        mutate(method, url, data, {
            only,
            preserveScroll: true,
            preserveState: true,
            onSuccess: resolve,
            onError: (errors) => {
                if (errors.reauth_required) {
                    reject(new ApiError(403, 'reauth_required', errors.reauth_required, errors));
                    return;
                }
                const message = Object.values(errors)[0] ?? 'Request failed (422)';
                reject(new ApiError(422, 'invalid_request', message, errors));
            },
            onHttpException: (response) => {
                reject(new ApiError(response.status, undefined, failureMessage(response.data, response.status)));
                return false;
            },
            onNetworkError: (error) => {
                reject(error);
                return false;
            },
            onCancel: () => reject(new ApiError(0, 'cancelled', 'Request cancelled')),
        });
    });
}
