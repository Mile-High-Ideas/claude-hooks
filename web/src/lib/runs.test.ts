import { describe, expect, it } from "vitest"

import {
  currentSteps,
  E2E_STEP,
  e2eFinished,
  gridSteps,
  isSkipAsked,
  movedTo,
  nudged,
  progress,
  skipReaches,
  slotUse,
  timeline,
  waitsForWorker,
} from "@/lib/runs"
import type { Where } from "@/lib/types"
import { queueState, runningRun, step } from "@/test-state"

const tower: Where = {
  location: "remote",
  runner: "tower-ci",
  label: "Tower",
  reason: "",
  macChecks: ["End-to-end tests mobile"],
}

describe("where a skip reaches", () => {
  it.each([
    ["now", "Tests", true, false],
    ["starting", "Tests", true, true],
    ["starting", "End-to-end tests mobile", true, false],
    ["never", "Tests", false, false],
    ["never", "End-to-end tests mobile", true, false],
    ["never", "End-to-end tests mobile-android", false, false],
  ] as const)("%s, %s", (skipReach, name, reaches, waits) => {
    const run = runningRun({ skipReach, where: tower })
    expect(skipReaches(run, name)).toBe(reaches)
    expect(waitsForWorker(run, name)).toBe(waits)
  })

  it("covers the parts of a skipped step", () => {
    const run = { skipRequested: ["Tests"] }
    expect(isSkipAsked(run, "Tests web")).toBe(true)
    expect(isSkipAsked(run, "Test files")).toBe(false)
    expect(isSkipAsked({ skipRequested: null }, "Tests")).toBe(false)
  })
})

describe("e2eFinished", () => {
  const passed = step(`${E2E_STEP} portal`)
  const pending = { name: `${E2E_STEP} mobile`, typicalMs: null }

  it("needs e2e steps that are all over", () => {
    expect(e2eFinished(runningRun({ steps: [step("Lint")] }))).toBe(false)
    expect(e2eFinished(runningRun({ steps: [passed] }))).toBe(true)
    expect(
      e2eFinished(runningRun({ steps: [{ ...passed, result: "running" }] }))
    ).toBe(false)
    expect(
      e2eFinished(runningRun({ steps: [passed], pending: [pending] }))
    ).toBe(false)
  })
})

it("orders running and failed steps first", () => {
  const steps = [
    step("a", { seq: 1 }),
    step("b", { seq: 2, result: "failed" }),
    step("c", { seq: 3, result: "running" }),
    step("d", { seq: 0 }),
  ]
  expect(gridSteps(steps).map((s) => s.name)).toEqual(["c", "b", "d", "a"])
})

it("counts progress without derived and skipped steps", () => {
  const run = runningRun({
    steps: [
      step("Setup", { derived: true }),
      step("Lint"),
      step("Tests", { result: "running" }),
    ],
    pending: [
      { name: "Build", typicalMs: null },
      { name: "Oracles", typicalMs: null },
    ],
    skipRequested: ["Oracles"],
  })
  expect(progress(run)).toEqual({ done: 1, total: 3, percent: 33 })
  expect(progress(runningRun()).percent).toBe(0)
})

it("names what runs now, not the group around it", () => {
  const running = { result: "running" } as const
  const steps = [
    step("Tests", running),
    step("Tests web", running),
    step("Lint"),
    step("End-to-end tests mobile", { ...running, label: "iOS e2e" }),
  ]
  expect(currentSteps(runningRun({ steps }))).toBe("Tests web, iOS e2e")
  expect(currentSteps(runningRun())).toBe("Finishing")
})

describe("timeline", () => {
  it("places steps from when the slot was taken", () => {
    const run = runningRun({
      steps: [
        step("Lint", { startedAt: 6000, endedAt: null, result: "running" }),
        step("Tests", { startedAt: 1000, endedAt: 6000, durationMs: 5000 }),
      ],
    })
    const view = timeline(run, 11000)
    expect(view?.spanMs).toBe(10000)
    expect(
      view?.rows.map((r) => [r.step.name, r.left, r.width, r.shownMs])
    ).toEqual([
      ["Tests", 0, 50, 5000],
      ["Lint", 50, 50, 5000],
    ])
  })

  it("leaves out skipped steps, groups and quick ones", () => {
    const steps = [
      step("Tests"),
      step("Tests web"),
      step("Build", { result: "skipped" }),
      step("Quick", { durationMs: 20 }),
    ]
    const view = timeline(runningRun({ steps }), null)
    expect(view?.rows.map((r) => r.step.name)).toEqual(["Tests web"])
    expect(view?.hidden).toBe(1)
    expect(timeline(runningRun(), null)).toBeNull()
  })
})

it("counts each machine's slots once there are workers", () => {
  const local = { name: "local", label: "M4", used: 1, slots: 2 }
  const m1 = { name: "m1", label: "M1", used: 0, slots: 1, down: true }
  expect(slotUse(queueState({ devices: [local] }))).toBe("0 of 2 slots")
  expect(slotUse(queueState({ devices: [local, m1] }))).toBe("M4 1/2 · M1 down")
})

describe("the order of the line", () => {
  const ids = ["a", "b", "c"]
  it.each([
    ["a", "c", true, ["b", "c", "a"]],
    ["a", "c", false, ["b", "a", "c"]],
    ["c", "a", false, ["c", "a", "b"]],
    ["b", "b", true, ids],
  ])("drops %s at %s", (moved, target, after, want) => {
    expect(movedTo(ids, moved, target, after)).toEqual(want)
  })

  it("moves one place, never past an end", () => {
    expect(nudged(ids, "b", -1)).toEqual(["b", "a", "c"])
    expect(nudged(ids, "a", -1)).toBeNull()
    expect(nudged(ids, "c", 1)).toBeNull()
    expect(nudged(ids, "gone", 1)).toBeNull()
  })
})
