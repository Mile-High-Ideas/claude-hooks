import { ToneBadge } from "@/components/dashboard/tone-badge"
import { ExitBadge } from "@/components/dashboard/run-badges"
import { WhereBadge } from "@/components/dashboard/where-badge"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { clock, duration } from "@/lib/format"
import { shownName } from "@/lib/runs"
import type { SlowRun, StepStat } from "@/lib/types"

const NUMBER = "text-right font-mono text-xs tabular-nums"

/** Every step's times, slowest p95 first. */
export function StepsTable({ steps }: { steps: StepStat[] }) {
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Step</TableHead>
          <TableHead className="text-right">Runs</TableHead>
          <TableHead className="text-right">p50</TableHead>
          <TableHead className="text-right">p95</TableHead>
          <TableHead className="text-right">Max</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {steps.map((step) => (
          <TableRow key={step.name}>
            <TableCell>
              <span className="flex items-center gap-1.5">
                {shownName(step)}
                {step.group && <ToneBadge small>group</ToneBadge>}
                {step.derived && <ToneBadge small>unstamped</ToneBadge>}
              </span>
            </TableCell>
            <TableCell className={NUMBER}>{step.count}</TableCell>
            <TableCell className={NUMBER}>{duration(step.p50)}</TableCell>
            <TableCell className={NUMBER}>{duration(step.p95)}</TableCell>
            <TableCell className={NUMBER}>{duration(step.max)}</TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}

export function SlowestTable({ runs }: { runs: SlowRun[] }) {
  if (runs.length === 0)
    return (
      <Empty>
        <EmptyDescription>No runs yet.</EmptyDescription>
      </Empty>
    )
  return (
    <Table>
      <TableHeader>
        <TableRow>
          <TableHead>Name</TableHead>
          <TableHead>Exit</TableHead>
          <TableHead className="text-right">Finished</TableHead>
          <TableHead className="text-right">In slot</TableHead>
          <TableHead className="text-right">Waited</TableHead>
          <TableHead>Slowest step</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {runs.map((run) => (
          <TableRow key={run.id}>
            <TableCell>
              <span className="flex items-center gap-1.5">
                {run.name}
                <WhereBadge where={run.where} />
              </span>
            </TableCell>
            <TableCell>
              <ExitBadge code={run.exitCode} />
            </TableCell>
            <TableCell className={NUMBER}>{clock(run.finishedAt)}</TableCell>
            <TableCell className={NUMBER}>{duration(run.runMs)}</TableCell>
            <TableCell className={NUMBER}>{duration(run.slotWaitMs)}</TableCell>
            <TableCell>
              {run.slowestStep
                ? `${shownName(run.slowestStep)} (${duration(run.slowestStep.durationMs)})`
                : "-"}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  )
}
