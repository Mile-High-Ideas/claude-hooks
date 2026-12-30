import {
  ChecksSkippedBadge,
  E2EAskedBadge,
  E2ESkippedBadge,
} from "@/components/dashboard/run-badges"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { WhereBadge } from "@/components/dashboard/where-badge"
import { clock } from "@/lib/format"
import type { CloudRun } from "@/lib/types"

/** Where a cloud run ran, and what is out of the ordinary about it. */
export function CloudBadges({ cloud }: { cloud: CloudRun }) {
  const { run, lost, asOf } = cloud
  return (
    <>
      <WhereBadge where={run.where} />
      {lost && (
        <ToneBadge
          tone="warning"
          hint={`Its session last reported at ${clock(asOf)}. It may have ended, or be offline.`}
        >
          lost contact
        </ToneBadge>
      )}
      {run.state !== "finished" &&
        run.steps.some((s) => s.result === "failed") && (
          <ToneBadge tone="failure">a step failed</ToneBadge>
        )}
      <ChecksSkippedBadge skipped={run.checksSkipped} />
      <E2ESkippedBadge skip={run.e2eSkip} />
      <E2EAskedBadge ask={run.e2eAsk} />
    </>
  )
}
