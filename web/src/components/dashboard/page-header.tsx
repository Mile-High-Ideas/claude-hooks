import { ChartNoAxesColumnIcon } from "lucide-react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { Hint } from "@/components/dashboard/hint"
import { ToneBadge } from "@/components/dashboard/tone-badge"
import { Button } from "@/components/ui/button"
import { clock } from "@/lib/format"
import { slotHolders } from "@/lib/runs"

export function PageHeader({
  onChangelog,
  onStats,
}: {
  onChangelog: () => void
  onStats: () => void
}) {
  const { state } = useDashboard()
  const { running, installed } = state.version
  return (
    <header className="flex flex-wrap items-center gap-2">
      <Hint text={`${slotHolders(state)}\nupdated ${clock(state.generatedAt)}`}>
        <h1 className="text-lg font-semibold">Commit queue</h1>
      </Hint>
      {running && (
        <Button
          variant="ghost"
          size="xs"
          aria-label={`Changelog of ${running}`}
          onClick={onChangelog}
          className="font-mono text-muted-foreground"
        >
          {running}
        </Button>
      )}
      {installed && (
        <ToneBadge tone="warning">
          {installed} installed: restart to update
        </ToneBadge>
      )}
      <Button variant="outline" size="sm" className="ml-auto" onClick={onStats}>
        <ChartNoAxesColumnIcon data-icon="inline-start" />
        Stats
      </Button>
    </header>
  )
}
