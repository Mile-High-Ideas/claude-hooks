import { ToneBadge } from "@/components/dashboard/tone-badge"
import { duration } from "@/lib/format"
import { workerName } from "@/lib/runs"
import type {
  E2EAsk,
  E2ESkip,
  OnDemandSuite,
  RunningRun,
  TestMode,
} from "@/lib/types"

/**
 * The queue serves every repo on the machine, so name the repo when a run has
 * one (logs from the old per-repo queue do not).
 */
export function RepoTag({ repo }: { repo?: string }) {
  return repo ? <ToneBadge>{repo}</ToneBadge> : null
}

/** How the run's app test suites ran; null until there is evidence. */
export function TestModeBadge({ mode }: { mode: TestMode | null }) {
  if (!mode) return null
  const how = mode === "parallel" ? "at the same time" : "one after another"
  return (
    <ToneBadge hint={`app test suites ran ${how}`}>tests: {mode}</ToneBadge>
  )
}

export function ExitBadge({ code }: { code: number | null }) {
  return (
    <ToneBadge tone={code === 0 ? "success" : "failure"}>
      {code ?? "?"}
    </ToneBadge>
  )
}

/** Which e2e suites someone asked to skip. They post no local-e2e status. */
export function E2ESkippedBadge({ skip }: { skip?: E2ESkip }) {
  if (!skip) return null
  const which = skip.suites?.length
    ? `Skipped for this commit: ${skip.suites.join(", ")}.`
    : "e2e skipped for this commit."
  return (
    <ToneBadge
      tone="warning"
      hint={`${which} No e2e pass is recorded for that, so a later commit (the release commit or the merge to main) has to run it.`}
    >
      {skip.text}
    </ToneBadge>
  )
}

/** Which e2e suites run because someone asked, and which were asked too late. */
export function E2EAskedBadge({
  ask,
  onDemand = [],
}: {
  ask?: E2EAsk
  onDemand?: OnDemandSuite[]
}) {
  const late = onDemand.filter((s) => s.tooLate).map((s) => s.name)
  return (
    <>
      {ask && (
        <ToneBadge
          tone="plain"
          hint={`Someone asked for it: ${ask.suites.join(", ")}. It runs whatever the commit changes.`}
        >
          {ask.text}
        </ToneBadge>
      )}
      {late.length > 0 && (
        <ToneBadge
          tone="failure"
          hint="The commit's end-to-end tests were over when it was asked for, so it does not run. Put the commit back in line to run it."
        >
          {late.join(", ")} e2e asked too late
        </ToneBadge>
      )}
    </>
  )
}

/** On a commit someone let through without all its checks. */
export function ChecksSkippedBadge({ skipped }: { skipped?: boolean }) {
  if (!skipped) return null
  return (
    <ToneBadge
      tone="warning"
      hint="Someone let this commit through without all its checks. The ones that ran are in its timeline; nothing is recorded as passed for the rest."
    >
      checks skipped
    </ToneBadge>
  )
}

/** Skip all checks was asked; a run whose worker has not started keeps it. */
export function SkippingBadge({ run }: { run: RunningRun }) {
  if (!run.skipChecksAsked) return null
  if (run.skipReach !== "starting")
    return <ToneBadge tone="warning">skipping checks</ToneBadge>
  return (
    <ToneBadge
      tone="warning"
      hint={`Kept for this run: its checks on ${workerName(run)} are skipped as soon as they start. A check on this Mac that writes files finishes first.`}
    >
      will skip when checks start
    </ToneBadge>
  )
}

export function PausedBadge({
  pausedAt = 0,
  nowMs,
}: {
  pausedAt?: number
  nowMs: number
}) {
  if (pausedAt <= 0) return null
  const since = new Date(pausedAt).toLocaleTimeString()
  return (
    <ToneBadge
      tone="warning"
      hint={`Paused since ${since}: its checks are frozen and it keeps its slot`}
    >
      paused {duration(Math.max(0, nowMs - pausedAt))}
    </ToneBadge>
  )
}

/** Someone asked the run to stop, or to go back in line, and it is ending. */
export function StoppingBadge({
  run,
  nowMs,
}: {
  run: RunningRun
  nowMs: number
}) {
  if (!run.stopAskedAt) return null
  const since = nowMs - run.stopAskedAt
  return (
    <ToneBadge
      tone="warning"
      hint="Its checks are being ended. A check gets up to 20 seconds to close what it started, such as servers and simulators."
    >
      {run.goingBack ? "going back in line" : "stopping"}
      {since >= 1000 && ` ${duration(since)}`}
    </ToneBadge>
  )
}

export function RequeuedBadge({ times }: { times: number }) {
  if (!times) return null
  return <ToneBadge>requeued{times > 1 && ` ×${times}`}</ToneBadge>
}
