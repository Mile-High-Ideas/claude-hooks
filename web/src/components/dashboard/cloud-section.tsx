import { useState } from "react"

import { CloudBadges } from "@/components/dashboard/cloud-badges"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { RunRow } from "@/components/dashboard/run-row"
import { Section } from "@/components/dashboard/section"
import { StepDot } from "@/components/dashboard/step-dot"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Progress } from "@/components/ui/progress"
import { cloudAbout, cloudResult } from "@/lib/cloud"
import { clock, duration } from "@/lib/format"
import { progress } from "@/lib/runs"
import type { CloudRun } from "@/lib/types"

const FINISHED_SHOWN = 4

function CloudRow({ cloud }: { cloud: CloudRun }) {
  const { run, asOf } = cloud
  const result = cloudResult(cloud)
  const { done, total, percent } = progress(run)
  const finished = run.state === "finished"
  const waited = run.queuedAt === null ? null : asOf - run.queuedAt
  return (
    <RunRow
      run={{ repoKey: run.repoKey, name: run.name, cloudId: cloud.id }}
      media={<StepDot result={result} label={result} />}
      badges={<CloudBadges cloud={cloud} />}
      about={cloudAbout(cloud)}
      aside={
        finished ? (
          <span className="flex flex-col items-end">
            <span>{duration(run.runMs)}</span>
            <span>{clock(run.finishedAt)}</span>
          </span>
        ) : (
          duration(run.state === "waiting" ? waited : run.elapsedMs)
        )
      }
      footer={
        run.state === "running" && (
          <Progress
            value={percent}
            aria-label={`${done} of about ${total} steps done`}
          />
        )
      }
    />
  )
}

/** The runs of cloud sessions; hidden on a machine that has no inbox. */
export function CloudSection() {
  const { state } = useDashboard()
  const [all, setAll] = useState(false)
  if (!state.cloud) return null
  const { runs, problem } = state.cloud
  const open = runs.filter((r) => r.run.state !== "finished")
  const finished = runs.filter((r) => r.run.state === "finished")
  const shown = [
    ...open,
    ...(all ? finished : finished.slice(0, FINISHED_SHOWN)),
  ]
  return (
    <>
      <Section
        title="Cloud"
        note="commits in cloud sessions, last 24 hours"
        empty={
          runs.length === 0 && !problem && "No cloud session has committed."
        }
      >
        {problem && (
          <Alert variant="destructive">
            <AlertDescription>{problem}</AlertDescription>
          </Alert>
        )}
        {shown.map((cloud) => (
          <CloudRow key={cloud.id} cloud={cloud} />
        ))}
      </Section>
      {finished.length > FINISHED_SHOWN && (
        <Button
          variant="ghost"
          size="sm"
          className="self-center"
          onClick={() => setAll(!all)}
        >
          {all ? "Show fewer cloud runs" : `Show all ${runs.length} cloud runs`}
        </Button>
      )}
    </>
  )
}
