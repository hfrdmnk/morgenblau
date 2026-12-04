import type { Method, Page, RequestPayload } from '@inertiajs/core';
import { router } from '@inertiajs/react';

import { ApiError } from '@/lib/api';

type SubmitOptions = { data?: RequestPayload; only?: string[] };

function failureMessage(data: unknown, status: number): string {
    if (data && typeof data === 'object' && 'message' in data && typeof data.message === 'string') return data.message;
    return `Request failed (${status})`;
}

export function submit(method: Method, url: string, { data = {}, only }: SubmitOptions = {}): Promise<Page> {
    return new Promise((resolve, reject) => {
        router.visit(url, {
            method,
            data,
            only,
            preserveScroll: true,
            preserveState: true,
            onSuccess: resolve,
            onError: (errors) => {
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
