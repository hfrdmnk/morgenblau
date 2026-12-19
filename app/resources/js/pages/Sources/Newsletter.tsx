import { router } from '@inertiajs/react';

import { EditNewsletterSheet } from '@/components/add-source-dialog';
import { SourceDetailPage, SourceEntries, SourceHeader } from '@/components/source-detail';
import { Skeleton } from '@/components/ui/skeleton';
import { Text } from '@/design/text';
import { useAppLocation } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useNewsletterCommands } from '@/hooks/use-source-commands';
import type { NewsletterSourceDetail, SourceEntry } from '@/hooks/use-sources';
import { newsletterSourceHref, sourcesHref } from '@/lib/paths';
import { newsletterFacts, newsletterTitle } from '@/lib/source-display';

type Props = { id: string; source?: NewsletterSourceDetail; entries?: SourceEntry[] };

export default function NewsletterSource({ id, source, entries }: Props) {
    const [, navigate] = useAppLocation();
    const refresh = () => router.reload({ only: ['source', 'entries'] });
    useDocumentTitle(source ? newsletterTitle(source) : 'Newsletter');
    useNewsletterCommands(source ?? null, refresh);

    return (
        <SourceDetailPage back={sourcesHref('newsletters')}>
            <Skeleton data={source} label="Loading this newsletter" sample={SAMPLE_NEWSLETTER}>
                {(data) => (
                    <NewsletterHeader
                        onChanged={refresh}
                        onRemoved={() => navigate(sourcesHref('newsletters'))}
                        source={data}
                    />
                )}
            </Skeleton>
            <SourceEntries
                empty={emptyIssues(source)}
                entries={entries}
                from={newsletterSourceHref(id)}
                title="Issues"
            />
        </SourceDetailPage>
    );
}

function emptyIssues(source?: NewsletterSourceDetail): string {
    return source?.status === 'stopped'
        ? 'Unsaved issues were removed when this newsletter stopped.'
        : 'No issues have arrived yet.';
}

const SAMPLE_NEWSLETTER: NewsletterSourceDetail = {
    id: 'sample',
    title: 'Example Newsletter',
    senderAddress: 'hello@example.com',
    senderName: null,
    primary: false,
    canUnsubscribe: false,
    tags: [],
    status: 'active',
    lastReceivedAt: '2026-01-01T00:00:00Z',
    frequency: 'weekly',
    issueCount: 12,
};

function NewsletterHeader({
    source,
    onChanged,
    onRemoved,
}: {
    source: NewsletterSourceDetail;
    onChanged: () => void;
    onRemoved: () => void;
}) {
    const title = newsletterTitle(source);
    return (
        <SourceHeader
            facts={newsletterFacts(source)}
            menu={
                <EditNewsletterSheet
                    onChanged={onChanged}
                    onRemoved={onRemoved}
                    source={source}
                    stopped={source.status === 'stopped'}
                />
            }
            identity={
                title === source.senderAddress ? null : (
                    <Text as="span" break="all">
                        {source.senderAddress}
                    </Text>
                )
            }
            primary={source.status === 'active' && source.primary}
            tags={source.tags}
            title={title}
        />
    );
}
