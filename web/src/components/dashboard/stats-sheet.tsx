import type { ReactNode } from "react"

import { useDashboard } from "@/components/dashboard/dashboard-context"
import { SidePanel } from "@/components/dashboard/side-panel"
import { SlowestTable, StepsTable } from "@/components/dashboard/stats-tables"
import { StepsChart } from "@/components/dashboard/steps-chart"
import { Empty, EmptyDescription } from "@/components/ui/empty"
import {
  Item,
  ItemContent,
  ItemDescription,
  ItemTitle,
} from "@/components/ui/item"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { duration } from "@/lib/format"
import type { Bottlenecks, Summary, TestMode } from "@/lib/types"

const WINDOWS = [20, 50, 100, 500]
const MODES: TestMode[] = ["sequential", "parallel"]

function Tile({
  label,
  note,
  children,
}: {
  label: string
  note?: string
  children: ReactNode
}) {
  return (
    <Item variant="muted">
      <ItemContent>
        <ItemDescription>{label}</ItemDescription>
        <ItemTitle className="text-lg tabular-nums">{children}</ItemTitle>
        {note && <ItemDescription className="text-xs">{note}</ItemDescription>}
      </ItemContent>
    </Item>
  )
}

function Times({ of }: { of: Summary }) {
  return (
    <>
      {duration(of.p50)}
      <span className="text-sm font-normal text-muted-foreground">
        p95 {duration(of.p95)}
      </span>
    </>
  )
}

function Tiles({ stats }: { stats: Bottlenecks }) {
  const passed = stats.runs ? Math.round((stats.passed / stats.runs) * 100) : 0
  return (
    <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-3">
      <Tile label="Waiting for a slot">
        <Times of={stats.slotWait} />
      </Tile>
      <Tile label="In the slot (whole suite)">
        <Times of={stats.run} />
      </Tile>
      <Tile label="Queued to done">
        <Times of={stats.total} />
      </Tile>
      {MODES.filter((mode) => stats.byTestMode[mode].runs > 0).map((mode) => {
        const { runs, run, tests } = stats.byTestMode[mode]
        return (
          <Tile
            key={mode}
            label={`In the slot, ${mode} tests`}
            note={`${runs} passing runs · Tests phase ${duration(tests.p50)} p50`}
          >
            <Times of={run} />
          </Tile>
        )
      })}
      <Tile label="Passed" note={`${stats.passed} of ${stats.runs}`}>
        {passed}%
      </Tile>
    </div>
  )
}

function WindowPicker({
  window,
  onWindow,
}: {
  window: number
  onWindow: (window: number) => void
}) {
  const choices = [...new Set([...WINDOWS, window])].sort((a, b) => a - b)
  return (
    <Select
      value={String(window)}
      onValueChange={(value) => onWindow(Number(value))}
    >
      <SelectTrigger size="sm" aria-label="Runs the statistics cover">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectGroup>
          {choices.map((n) => (
            <SelectItem key={n} value={String(n)}>
              last {n} runs
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}

/** Where the time goes, over the last runs. */
export function StatsSheet({
  open,
  onOpenChange,
  window,
  onWindow,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  window: number
  onWindow: (window: number) => void
}) {
  const { state } = useDashboard()
  const stats = state.bottlenecks
  return (
    <SidePanel
      open={open}
      onOpenChange={onOpenChange}
      title="Stats"
      description={
        <>
          {stats.runs} finished runs, {stats.passed} passed · history holds{" "}
          {state.history.runs} runs
        </>
      }
    >
      <Tabs defaultValue="overview" className="min-h-0 flex-1 px-4 pb-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <TabsList>
            <TabsTrigger value="overview">Overview</TabsTrigger>
            <TabsTrigger value="steps">Steps</TabsTrigger>
            <TabsTrigger value="slowest">Slowest runs</TabsTrigger>
          </TabsList>
          <WindowPicker window={window} onWindow={onWindow} />
        </div>
        <TabsContent
          value="overview"
          className="flex min-h-0 flex-col gap-6 overflow-y-auto"
        >
          <Tiles stats={stats} />
          <StepsChart steps={stats.steps} />
        </TabsContent>
        <TabsContent value="steps" className="min-h-0 overflow-y-auto">
          {stats.steps.length ? (
            <StepsTable steps={stats.steps} />
          ) : (
            <Empty>
              <EmptyDescription>No step timings yet.</EmptyDescription>
            </Empty>
          )}
        </TabsContent>
        <TabsContent value="slowest" className="min-h-0 overflow-y-auto">
          <SlowestTable runs={stats.slowest} />
        </TabsContent>
      </Tabs>
    </SidePanel>
  )
}
