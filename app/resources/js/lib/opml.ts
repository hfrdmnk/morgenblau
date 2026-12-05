import { apiBlob } from '@/lib/api';
import { PATHS } from '@/lib/paths';

export async function downloadOpml() {
    const url = URL.createObjectURL(await apiBlob(PATHS.opmlExport));
    const link = document.createElement('a');
    link.href = url;
    link.download = 'morgenblau.opml';
    document.body.append(link);
    link.click();
    link.remove();
    setTimeout(() => URL.revokeObjectURL(url), 1000);
    return 'Your OPML download is ready.';
}
