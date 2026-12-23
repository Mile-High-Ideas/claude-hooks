import { useState } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { WaitingRun } from "@/lib/types"

/** The select has no empty value, which is what the server calls Auto. */
const AUTO = "auto"

/**
 * Where a waiting run's checks run: Auto takes whichever target has a free
 * slot, a target pins the run there. Shown only with workers, for a run whose
 * repository's hook takes a target, or that is pinned already.
 */
export function TargetPicker({ run }: { run: WaitingRun }) {
  const { state, actions } = useDashboard()
  const [sending, setSending] = useState(false)
  const targets = state.targets ?? []
  if (!run.repoKey || targets.length < 3) return null
  if (!run.scheduled && !run.target) return null

  const choose = async (value: string) => {
    setSending(true)
    await actions.setTarget(run, value === AUTO ? "" : value)
    setSending(false)
  }
  return (
    <Select
      value={run.target || AUTO}
      disabled={sending}
      onValueChange={choose}
    >
      <SelectTrigger size="sm" aria-label={`Target for ${run.name}`}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          {targets.map((target) => (
            <SelectItem key={target.value} value={target.value || AUTO}>
              {target.label}
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}
