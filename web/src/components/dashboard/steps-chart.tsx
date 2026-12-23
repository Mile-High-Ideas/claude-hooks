import { Bar, BarChart, XAxis, YAxis } from "recharts"

import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart"
import { duration } from "@/lib/format"
import { shownName } from "@/lib/runs"
import type { StepStat } from "@/lib/types"

const TOP = 8
const ROW_PX = 40

const CONFIG = {
  p50: { label: "p50", color: "var(--running)" },
  p95: {
    label: "p95",
    color: "color-mix(in oklch, var(--running) 45%, transparent)",
  },
} satisfies ChartConfig

function tooltipLine(value: unknown, name: unknown) {
  return (
    <span className="flex w-full justify-between gap-4">
      {String(name)}
      <span className="font-mono">{duration(Number(value))}</span>
    </span>
  )
}

/** The slowest steps, without groups, which overlap the steps inside them. */
export function StepsChart({ steps }: { steps: StepStat[] }) {
  const data = steps
    .filter((s) => !s.group && !s.derived)
    .slice(0, TOP)
    .map((s) => ({ step: shownName(s), p50: s.p50 ?? 0, p95: s.p95 ?? 0 }))
  if (data.length === 0) return null
  return (
    <ChartContainer
      config={CONFIG}
      className="aspect-auto w-full"
      style={{ height: data.length * ROW_PX + 60 }}
    >
      <BarChart accessibilityLayer data={data} layout="vertical" barGap={2}>
        <XAxis
          type="number"
          tickFormatter={duration}
          tickLine={false}
          axisLine={false}
        />
        <YAxis
          type="category"
          dataKey="step"
          width={170}
          tickLine={false}
          axisLine={false}
        />
        <ChartTooltip
          content={<ChartTooltipContent formatter={tooltipLine} />}
        />
        <ChartLegend content={<ChartLegendContent />} />
        <Bar dataKey="p50" fill="var(--color-p50)" radius={3} />
        <Bar dataKey="p95" fill="var(--color-p95)" radius={3} />
      </BarChart>
    </ChartContainer>
  )
}
