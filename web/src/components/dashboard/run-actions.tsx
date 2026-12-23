import {
  ActionButton,
  ConfirmButton,
  UnavailableButton,
} from "@/components/dashboard/action-buttons"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import {
  E2E_STEP,
  e2eFinished,
  neverReachedReason,
  runKey,
  sameRun,
  skipReaches,
} from "@/lib/runs"
import type { RunningRun, SuiteGroup, WaitingRun } from "@/lib/types"

function SkipE2E({
  run,
  undo,
}: {
  run: RunningRun | WaitingRun
  undo: boolean
}) {
  const { actions } = useDashboard()
  return (
    <ActionButton
      label={undo ? "Run e2e" : "Skip e2e"}
      name={`${undo ? "Run" : "Skip"} e2e in ${run.name}`}
      hint={
        undo
          ? "Run this commit's e2e suites after all"
          : "Skip every e2e suite of this commit; no e2e pass is recorded for its content"
      }
      warning={!undo}
      onAct={() => actions.skipE2E(run, undo)}
    />
  )
}

function groupLabel({ group, undo }: SuiteGroup): string {
  return `${undo ? "Run" : "Skip"} ${group} e2e tests`
}

function SkipGroup({
  run,
  group,
}: {
  run: RunningRun | WaitingRun
  group: SuiteGroup
}) {
  const { actions } = useDashboard()
  const names = group.names.join(" and ")
  return (
    <ActionButton
      label={groupLabel(group)}
      name={`${groupLabel(group)} in ${run.name}`}
      hint={
        group.undo
          ? `Run ${names} after all`
          : `Skip ${names}, also if running; everything else goes on. No e2e pass is recorded for them.`
      }
      warning={!group.undo}
      onAct={() => actions.skipGroup(run, group)}
    />
  )
}

/** Whether every e2e suite is asked to be skipped, which can be taken back. */
function e2eAsked(run: RunningRun | WaitingRun): boolean {
  return (run.skipRequested ?? []).includes(E2E_STEP)
}

/**
 * Skips a running run's e2e suites, all or by group (such as iOS and Android
 * for "mobile"), while that still reaches them.
 */
export function RunningE2EActions({ run }: { run: RunningRun }) {
  if (!run.repoKey) return null
  const offered = run.hasE2E && !e2eAsked(run) && !e2eFinished(run)
  const reason = neverReachedReason(run)
  return (
    <>
      {offered &&
        (skipReaches(run, E2E_STEP) ? (
          <SkipE2E run={run} undo={false} />
        ) : (
          <UnavailableButton label="Skip e2e" reason={reason} />
        ))}
      {run.suiteGroups?.map((group) =>
        group.steps.every((step) => skipReaches(run, step)) ? (
          <SkipGroup key={group.group} run={run} group={group} />
        ) : (
          <UnavailableButton
            key={group.group}
            label={groupLabel(group)}
            reason={reason}
          />
        )
      )}
    </>
  )
}

/** Skips a waiting run's e2e suites, or takes that back. */
export function WaitingE2EActions({ run }: { run: WaitingRun }) {
  if (!run.repoKey) return null
  const asked = e2eAsked(run)
  return (
    <>
      {(run.hasE2E || asked) && <SkipE2E run={run} undo={asked} />}
      {run.suiteGroups?.map((group) => (
        <SkipGroup key={group.group} run={run} group={group} />
      ))}
    </>
  )
}

function SkipChecks({
  run,
  hint,
}: {
  run: RunningRun | WaitingRun
  hint: string
}) {
  const { actions, busy } = useDashboard()
  return (
    <ConfirmButton
      label="Skip all checks"
      name={`Skip all checks: ${run.name}`}
      hint={hint}
      disabled={busy.has(runKey(run))}
      onAct={() => actions.skipChecks(run)}
    />
  )
}

/** Ends a running run's checks, starts nothing more and commits. */
export function SkipRunningChecks({ run }: { run: RunningRun }) {
  const { state } = useDashboard()
  if (!run.repoKey || run.skipChecksAsked) return null
  const slot = state.slots.find((s) =>
    sameRun({ repoKey: s.repoKey, name: s.owner }, run)
  )
  if (!slot) return null
  const cannot = !slot.canSkipChecks
    ? "This run was started by an older commit-queue, which cannot skip all its checks."
    : run.skipReach === "never" && neverReachedReason(run)
  if (cannot)
    return <UnavailableButton label="Skip all checks" reason={cannot} />
  return (
    <SkipChecks
      run={run}
      hint="Let this commit through without its remaining checks. Running checks are ended, except one that writes files, such as a formatter; one that has failed no longer blocks it."
    />
  )
}

/** Commits a waiting run at once. */
export function SkipWaitingChecks({ run }: { run: WaitingRun }) {
  if (!run.repoKey || !run.canSkipChecks) return null
  return (
    <SkipChecks
      run={run}
      hint="Commit what is staged now, without waiting and without any check: the commit hook does not run. Formatting and generated files are skipped too."
    />
  )
}

/**
 * Freezes a running commit's checks where they are; it keeps its slot. A run
 * whose hook does not pass a pause on to its worker says so instead.
 */
export function PauseAction({ run }: { run: RunningRun }) {
  const { actions } = useDashboard()
  if (!run.repoKey) return null
  const paused = (run.pausedAt ?? 0) > 0
  if (!paused && run.skipReach === "never")
    return <UnavailableButton label="Pause" reason={neverReachedReason(run)} />
  return (
    <ActionButton
      label={paused ? "Resume" : "Pause"}
      name={`${paused ? "Resume" : "Pause"} ${run.name}`}
      hint={
        paused
          ? "Let this commit's checks go on from where they were frozen"
          : "Freeze this commit's checks where they are. It keeps its slot and its CPU goes to the other runs; a test that fails after the pause is run again once."
      }
      warning={paused}
      onAct={() => actions.pause(run, paused)}
    />
  )
}

/** Lets a run on hold take its turn. */
export function ResumeHeldAction({ run }: { run: WaitingRun }) {
  const { actions } = useDashboard()
  if (!run.heldAt) return null
  return (
    <ActionButton
      label="Resume"
      name={`Resume ${run.name}`}
      hint="Let this commit take its turn"
      warning
      onAct={() => actions.pause(run, true)}
    />
  )
}

/** How long a stop is given before it can be asked again. */
const STOP_AGAIN_MS = 30000

/** Whether run was just asked to stop: asking for more would change nothing. */
function useStopping(run: RunningRun | WaitingRun): boolean {
  const { state } = useDashboard()
  const at = "stopAskedAt" in run ? run.stopAskedAt : undefined
  return Boolean(at) && state.generatedAt - (at ?? 0) < STOP_AGAIN_MS
}

export function RequeueAction({ run }: { run: RunningRun }) {
  const { actions, busy } = useDashboard()
  const stopping = useStopping(run)
  return (
    <ConfirmButton
      label="Back in line"
      name={`Back in line: ${run.name}`}
      hint="Abort this commit and put it back in line at #2; it reruns when served. With nothing else waiting that could take its place, it goes back on hold until you resume it."
      disabled={stopping || busy.has(runKey(run))}
      onAct={() => actions.requeue(run)}
    />
  )
}

/** Stop for a running run, Cancel for a waiting one. */
export function StopAction({
  run,
  label,
  hint,
}: {
  run: RunningRun | WaitingRun
  label: "Stop" | "Cancel"
  hint: string
}) {
  const { actions, busy } = useDashboard()
  const stopping = useStopping(run)
  return (
    <ConfirmButton
      label={label}
      danger
      confirmLabel={`Confirm ${label.toLowerCase()}`}
      name={`${label} ${run.name}`}
      hint={hint}
      disabled={stopping || busy.has(runKey(run))}
      onAct={() => actions.stop(run)}
    />
  )
}
