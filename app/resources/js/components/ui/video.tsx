import type { ComponentProps } from 'react';

function VideoEmbed(props: Omit<ComponentProps<'iframe'>, 'className' | 'style'>) {
    return (
        <div data-slot="video-embed" className="aspect-video overflow-hidden rounded-lg bg-muted">
            <iframe className="h-full w-full border-0" {...props} />
        </div>
    );
}

function VideoPlayer(props: Omit<ComponentProps<'video'>, 'className' | 'style'>) {
    return <video data-slot="video-player" className="aspect-video w-full rounded-lg bg-muted" {...props} />;
}

export { VideoEmbed, VideoPlayer };
