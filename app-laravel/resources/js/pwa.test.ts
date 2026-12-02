import { expect, test } from 'bun:test';
import { existsSync, readdirSync, readFileSync } from 'node:fs';
import path from 'node:path';

import { OFFLINE_IMAGES } from '@/lib/api';

const root = path.join(import.meta.dir, '..', '..');
const config = readFileSync(path.join(root, 'vite.config.ts'), 'utf8');
const rootView = readFileSync(path.join(root, 'resources', 'views', 'app.html'), 'utf8');

test('the service worker stores only images, in the cache that clearOfflineCopies deletes', () => {
    expect(config.match(/handler: '\w+'/g)).toEqual(["handler: 'CacheFirst'"]);
    expect(config.match(/cacheName: '[\w-]+'/g)).toEqual([`cacheName: '${OFFLINE_IMAGES}'`]);
    expect(
        config,
        'injectManifest hands routing to a custom service worker, which could register /api routes.',
    ).not.toContain('injectManifest');
});

test('documents always go to the server, since Inertia pages render there and no precached shell can stand in for them', () => {
    expect(config).toContain('directoryIndex: null');
    expect(config).toContain('navigateFallback: null');
    expect(config).not.toContain('precacheFallback');
    expect(config).not.toContain("request.mode === 'navigate'");
});

test('the precache holds webp, since the empty and error states paint their art as a CSS background an offline error screen needs', () => {
    expect(config).toMatch(/globPatterns: \[\s*'[^']*\bwebp\b[^']*'/);
});

test('the service worker is served from the site root, so its scope covers every page and image proxy', () => {
    expect(config).toContain("outDir: 'public'");
    expect(config).toContain("scope: '/'");
    expect(rootView).toContain('<link rel="manifest" href="/manifest.webmanifest">');
    const manifest = JSON.parse(readFileSync(path.join(root, 'public', 'manifest.webmanifest'), 'utf8'));
    expect([manifest.start_url, manifest.scope]).toEqual(['/', '/']);
});

test('every splash screen has a startup image link for each orientation, since iOS shows one only when its pixel size matches the screen exactly', () => {
    const links = [
        ...rootView.matchAll(/<link rel="apple-touch-startup-image" href="\/splash\/([^"]+)" media="([^"]+)">/g),
    ];
    expect(links.length).toBeGreaterThan(0);
    const linked = links.map(([, file]) => file);
    expect(linked.filter((file) => !existsSync(path.join(root, 'public', 'splash', file)))).toEqual([]);
    expect(readdirSync(path.join(root, 'public', 'splash')).filter((file) => !linked.includes(file))).toEqual([]);
    for (const [, file, media] of links) {
        const [width, height] = file.replace('.png', '').split('x').map(Number);
        const screen = media.match(
            /\(device-width: (\d+)px\) and \(device-height: (\d+)px\) and \(-webkit-device-pixel-ratio: (\d)\) and \(orientation: (portrait|landscape)\)/,
        );
        expect(screen, media).not.toBeNull();
        const [, deviceWidth, deviceHeight, ratio, orientation] = screen!;
        const portrait = [Number(deviceWidth) * Number(ratio), Number(deviceHeight) * Number(ratio)];
        expect([width, height], file).toEqual(orientation === 'portrait' ? portrait : [portrait[1], portrait[0]]);
    }
});
