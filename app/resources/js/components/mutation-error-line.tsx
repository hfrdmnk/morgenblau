import { Button } from '@/components/ui/button';
import { Link } from '@/components/ui/link';
import { Text } from '@/design/text';
import type { MutationErrorKind } from '@/lib/api';
import { PATHS } from '@/lib/paths';

export type MutationProblem = { message: string; kind: MutationErrorKind };

export function MutationErrorLine({ problem, onRetry }: { problem: MutationProblem; onRetry: () => void }) {
    return (
        <Text role="alert" size="sm" tone="destructive">
            {problem.message} {problem.kind === 'reauth' ? <Link href={PATHS.login}>Sign in again</Link> : null}
            {problem.kind === 'retry' ? (
                <Button onClick={onRetry} size="in-text" variant="link">
                    Try again
                </Button>
            ) : null}
        </Text>
    );
}
