import { router } from '@inertiajs/react';

import { EditNewsletterSheet } from '@/components/add-source-dialog';
import { SourceDetailPage, SourceEntries, SourceHeader } from '@/components/source-detail';
import { Text } from '@/design/text';
import { useAppLocation } from '@/hooks/use-app-location';
import { useDocumentTitle } from '@/hooks/use-document-title';
import { useNewsletterCommands } from '@/hooks/use-source-commands';
import type { NewsletterSourceDetail, SourceEntry } from '@/hooks/use-sources';
import { newsletterSourceHref, PATHS } from '@/lib/paths';
import { newsletterFacts, newsletterTitle } from '@/lib/source-display';

type Props = { id: string; source: NewsletterSourceDetail; entries: SourceEntry[] };

export default function NewsletterSource({ id, source, entries }: Props) {
    const [, navigate] = useAppLocation();
    const refresh = () => router.reload({ only: ['source', 'entries'] });
    useDocumentTitle(newsletterTitle(source));
    useNewsletterCommands(source, refresh);

    return (
        <SourceDetailPage>
            <NewsletterHeader onChanged={refresh} onRemoved={() => navigate(PATHS.sources)} source={source} />
            <SourceEntries
                empty={
                    source.status === 'stopped'
                        ? 'Unsaved issues were removed when this newsletter stopped.'
                        : 'No issues have arrived yet.'
                }
                from={newsletterSourceHref(id)}
                state={{ status: 'loaded', data: entries, retry: refresh, refresh }}
                title="Issues"
            />
        </SourceDetailPage>
    );
}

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
