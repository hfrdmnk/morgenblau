import { ApiError } from '@/lib/api';

export async function downloadOpml() {
    const response = await fetch('/settings/export.opml', { redirect: 'error' });
    if (!response.ok) {
        if (!response.headers.get('content-type')?.startsWith('text/plain')) {
            throw new Error(`Export failed (${response.status})`);
        }
        throw new ApiError(response.status, undefined, await response.text());
    }
    const url = URL.createObjectURL(await response.blob());
    const link = document.createElement('a');
    link.href = url;
    link.download = 'morgenblau.opml';
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    return 'Your OPML download is ready.';
}
