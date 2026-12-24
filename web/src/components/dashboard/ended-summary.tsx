import { ConfirmButton } from "@/components/dashboard/action-buttons"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { Facts } from "@/components/dashboard/facts"
import {
  ChecksSkippedBadge,
  E2EAskedBadge,
  E2ESkippedBadge,
  ExitBadge,
} from "@/components/dashboard/run-badges"
import { clock, duration } from "@/lib/format"
import { sameRun, shownName } from "@/lib/runs"
import type { Run, RunningRun } from "@/lib/types"

/** How a finished commit went. */
export function FinishedSummary({ run }: { run: Run }) {
  const skipped = run.checksSkipped || run.e2eSkip
  return (
    <Facts
      facts={[
        ["Exit", <ExitBadge key="exit" code={run.exitCode} />],
        ["Failure", run.failure],
        ["Commit", run.sha && <span className="font-mono">{run.sha}</span>],
        ["Repo", run.repo],
        ["Finished", clock(run.finishedAt)],
        [
          "Time",
          `${duration(run.runMs)} in slot, waited ${duration(run.slotWaitMs)}`,
        ],
        ["Tests", run.testMode],
        ["Asked for", run.e2eAsk && <E2EAskedBadge ask={run.e2eAsk} />],
        [
          "Skipped",
          skipped && (
            <span className="flex flex-wrap gap-1.5">
              <ChecksSkippedBadge skipped={run.checksSkipped} />
              <E2ESkippedBadge skip={run.e2eSkip} />
            </span>
          ),
        ],
      ]}
    />
  )
}

function diedAt(run: RunningRun): string {
  if (run.slotAcquiredAt === null) return "while waiting for a slot"
  const last = run.steps.findLast((s) => !s.derived)
  return `in slot-${run.slot}${last ? `, last step ${shownName(last)}` : ""}`
}

/** A run whose runner is gone and wrote no exit code. */
export function AbandonedSummary({ run }: { run: RunningRun }) {
  const { state, actions } = useDashboard()
  const held = state.slots.some((s) =>
    sameRun({ repoKey: s.repoKey, name: s.owner }, run)
  )
  return (
    <Facts
      facts={[
        ["Died", diedAt(run)],
        ["Repo", run.repo],
        ["Queued", clock(run.queuedAt)],
        [
          "To clear",
          held ? (
            <span className="font-mono">commit-queue release {run.name}</span>
          ) : (
            <ConfirmButton
              label="Remove"
              danger
              confirmLabel="Confirm remove"
              name={`Remove abandoned run ${run.name}`}
              hint="Delete this run's log"
              disabled={false}
              onAct={() => actions.removeAbandoned(run)}
            />
          ),
        ],
      ]}
    />
  )
}
