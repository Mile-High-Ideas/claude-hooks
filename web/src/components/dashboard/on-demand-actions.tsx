import {
  ActionButton,
  UnavailableButton,
} from "@/components/dashboard/action-buttons"
import { useDashboard } from "@/components/dashboard/dashboard-context"
import { ButtonGroup } from "@/components/ui/button-group"
import {
  neverReachedReason,
  onDemandChoices,
  skipReaches,
  type OnDemandChoice,
} from "@/lib/runs"
import type { OnDemandSuite, RunningRun, WaitingRun } from "@/lib/types"

function namesOf(choice: OnDemandChoice): string {
  return choice.suites.map((s) => s.name).join(" and ")
}

function AskButton({
  run,
  choice,
  undo = false,
}: {
  run: RunningRun | WaitingRun
  choice: OnDemandChoice
  undo?: boolean
}) {
  const { actions } = useDashboard()
  const label = `${undo ? "Don't run" : "Run"} ${choice.label} e2e`
  return (
    <ActionButton
      label={label}
      name={`${label} in ${run.name}`}
      hint={
        undo
          ? `Leave ${namesOf(choice)} out again`
          : `Run ${namesOf(choice)} for this commit, whatever it changes. Commits leave it out unless someone asks.`
      }
      warning={undo}
      onAct={() => actions.askE2E(run, choice.suites, undo)}
    />
  )
}

const CLOSED =
  "This commit's end-to-end tests are over, or have none left to wait for. Put it back in line and ask while it waits."

/** Why suite can no longer be asked for, or "" when it can. */
function closedReason(run: RunningRun, suite: OnDemandSuite): string {
  if (suite.state === "closed") return CLOSED
  return skipReaches(run, suite.step) ? "" : neverReachedReason(run)
}

/**
 * Runs a waiting commit's on-demand suites, such as iOS and Android, one by one
 * or together, or takes that back.
 */
export function WaitingOnDemandActions({ run }: { run: WaitingRun }) {
  const suites = run.onDemand ?? []
  if (!run.repoKey || suites.length === 0) return null
  return (
    <>
      <ButtonGroup className="empty:hidden">
        {onDemandChoices(suites, "offered").map((choice) => (
          <AskButton key={choice.label} run={run} choice={choice} />
        ))}
      </ButtonGroup>
      <ButtonGroup className="empty:hidden">
        {onDemandChoices(suites, "asked").map((choice) => (
          <AskButton key={choice.label} run={run} choice={choice} undo />
        ))}
      </ButtonGroup>
    </>
  )
}

/**
 * The same for a running commit, which takes a request until its e2e is over. A
 * suite that was asked for is then skipped as any other.
 */
export function RunningOnDemandActions({ run }: { run: RunningRun }) {
  const suites = run.onDemand ?? []
  if (!run.repoKey || suites.length === 0) return null
  const open = suites.filter((s) => !closedReason(run, s))
  const closed = suites.filter(
    (s) => ["offered", "closed"].includes(s.state) && closedReason(run, s)
  )
  return (
    <ButtonGroup className="empty:hidden">
      {onDemandChoices(open, "offered").map((choice) => (
        <AskButton key={choice.label} run={run} choice={choice} />
      ))}
      {closed.map((suite) => (
        <UnavailableButton
          key={suite.suite}
          label={`Run ${suite.name} e2e`}
          reason={closedReason(run, suite)}
        />
      ))}
    </ButtonGroup>
  )
}
