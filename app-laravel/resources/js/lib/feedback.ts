import { submit } from '@/lib/inertia-submit';

export const MAX_FEEDBACK_IMAGES = 5;
export const MAX_FEEDBACK_IMAGE_BYTES = 12 * 1024 * 1024;
export const FEEDBACK_IMAGE_TYPES = ['image/png', 'image/jpeg', 'image/gif', 'image/webp'];

function browserContext(): [string, string][] {
    const media = (query: string) => window.matchMedia(query).matches;
    return [
        ['Page', location.href],
        ['Title', document.title],
        ['Referrer', document.referrer || 'none'],
        ['Viewport', `${innerWidth} × ${innerHeight} @${devicePixelRatio}x`],
        ['Screen', `${screen.width} × ${screen.height}`],
        ['Theme', document.documentElement.classList.contains('dark') ? 'dark' : 'light'],
        ['Reduced motion', media('(prefers-reduced-motion: reduce)') ? 'yes' : 'no'],
        ['Pointer', media('(pointer: coarse)') ? 'touch' : 'fine'],
        ['Display mode', media('(display-mode: standalone)') ? 'installed app' : 'browser'],
        ['Service worker', navigator.serviceWorker?.controller ? 'active' : 'none'],
        ['Online', navigator.onLine ? 'yes' : 'no'],
        ['Languages', navigator.languages.join(', ')],
        ['Time zone', Intl.DateTimeFormat().resolvedOptions().timeZone],
        ['Local time', new Date().toString()],
    ];
}

export function sendFeedback(message: string, images: File[]) {
    const data = { message, context: JSON.stringify(browserContext()) };
    return submit('post', '/feedback', { data: images.length > 0 ? { ...data, images } : data, only: ['auth'] });
}
