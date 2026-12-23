import { ToneBadge } from "@/components/dashboard/tone-badge"
import type { StepWhere, Where } from "@/lib/types"

/**
 * Where a run's checks ran: Tower for the remote runner, Local for this
 * machine, outlined when the run recorded nothing. A run that has not started
 * has no where, and no badge.
 */
export function WhereBadge({ where }: { where?: Where | null }) {
  if (!where?.label) return null
  const macChecks = where.macChecks ?? []
  const hint = [
    where.reason,
    where.runner && `runner: ${where.runner}`,
    macChecks.length && `on this Mac: ${macChecks.join(", ")}`,
  ]
    .filter(Boolean)
    .join(" · ")
  const local = where.assumed ? "assumed" : "local"
  return (
    <ToneBadge
      tone={where.location === "remote" ? "remote" : local}
      hint={hint || where.label}
    >
      {where.label}
    </ToneBadge>
  )
}

function stepHint(run: Where, step: StepWhere): string {
  if (step.location === "mixed")
    return `parts ran on this Mac, the rest on ${run.label}`
  if (step.location === "remote")
    return `ran on ${run.label}${run.runner ? ` (${run.runner})` : ""}`
  return "ran on this Mac"
}

/**
 * Where one check ran, only for a remote run, whose checks split between this
 * Mac and the runner. A local run's badge says it all.
 */
export function StepWhereMark({
  run,
  step,
}: {
  run: Where | null
  step?: StepWhere
}) {
  if (run?.location !== "remote" || !step) return null
  return (
    <ToneBadge tone={step.location} small hint={stepHint(run, step)}>
      {step.label}
    </ToneBadge>
  )
}
