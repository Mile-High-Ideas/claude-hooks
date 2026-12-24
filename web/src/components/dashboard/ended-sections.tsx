import { useState } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import {
  ChecksSkippedBadge,
  E2EAskedBadge,
  E2ESkippedBadge,
} from "@/components/dashboard/run-badges"
import { RunRow } from "@/components/dashboard/run-row"
import { Section } from "@/components/dashboard/section"
import { StepDot } from "@/components/dashboard/step-dot"
import { WhereBadge } from "@/components/dashboard/where-badge"
import { Button } from "@/components/ui/button"
import { clock, duration } from "@/lib/format"
import { runKey } from "@/lib/runs"

const SHORT_LIST = 6

/** Runs whose runner is gone and wrote no exit code; hidden without any. */
export function AbandonedSection() {
  const { state } = useDashboard()
  if (state.abandoned.length === 0) return null
  return (
    <Section title="Abandoned" note="the runner is gone and wrote no exit code">
      {state.abandoned.map((run) => (
        <RunRow
          key={runKey(run)}
          run={run}
          media={<StepDot result="warning" />}
          about={[run.repo, run.subject].filter(Boolean).join(" · ")}
          aside={clock(run.queuedAt)}
        />
      ))}
    </Section>
  )
}

export function RecentSection() {
  const { state } = useDashboard()
  const [all, setAll] = useState(false)
  const { recent } = state
  const shown = all ? recent : recent.slice(0, SHORT_LIST)
  return (
    <>
      <Section
        title="Recent"
        empty={recent.length === 0 && "No finished commits yet."}
      >
        {shown.map((run) => (
          <RunRow
            key={run.id}
            run={{ repoKey: run.repoKey, name: run.name, finishedId: run.id }}
            media={
              <StepDot
                result={run.exitCode === 0 ? "passed" : "failed"}
                label={run.exitCode === 0 ? "passed" : "failed"}
              />
            }
            badges={
              <>
                <WhereBadge where={run.where} />
                <ChecksSkippedBadge skipped={run.checksSkipped} />
                <E2ESkippedBadge skip={run.e2eSkip} />
                <E2EAskedBadge ask={run.e2eAsk} />
              </>
            }
            about={
              run.failure
                ? `Failed: ${run.failure}`
                : [run.repo, run.subject].filter(Boolean).join(" · ")
            }
            aside={
              <span className="flex flex-col items-end">
                <span>{duration(run.runMs)}</span>
                <span>{clock(run.finishedAt)}</span>
              </span>
            }
          />
        ))}
      </Section>
      {recent.length > SHORT_LIST && (
        <Button
          variant="ghost"
          size="sm"
          className="self-center"
          onClick={() => setAll(!all)}
        >
          {all ? "Show fewer" : `Show all ${recent.length}`}
        </Button>
      )}
    </>
  )
}
