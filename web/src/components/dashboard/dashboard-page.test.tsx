import { cleanup, render, screen, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, expect, it, vi } from "vitest"

import { DashboardPage } from "@/components/dashboard/dashboard-page"
import { Toaster } from "@/components/ui/sonner"
import { TooltipProvider } from "@/components/ui/tooltip"
import type {
  CloudRun,
  OnDemandSuite,
  QueueState,
  RunningRun,
} from "@/lib/types"
import { queueState, runningRun, step, waitingRun } from "@/test-state"

interface Post {
  path: string
  body: unknown
}

let posts: Post[]
let refusal: string | null

class NoResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

function serve(state: QueueState) {
  const answer = async (path: string, init?: RequestInit) => {
    if (init?.method === "POST") {
      posts.push({ path, body: JSON.parse(String(init.body)) })
      return refusal === null
        ? new Response(null, { status: 204 })
        : new Response(refusal, { status: 409 })
    }
    if (path.startsWith("/api/changelog"))
      return new Response("## v1\n### Added\n* a `flag`\n")
    return Response.json(state)
  }
  vi.stubGlobal("fetch", vi.fn(answer))
}

async function show(state: QueueState) {
  serve(state)
  render(
    <TooltipProvider>
      <DashboardPage />
      <Toaster />
    </TooltipProvider>
  )
  await screen.findByText("Commit queue")
}

async function openSheet(name: string) {
  await userEvent.click(screen.getByRole("button", { name }))
  return within(await screen.findByRole("dialog"))
}

async function openRunning(more: Partial<RunningRun>) {
  const run = runningRun(more)
  const slot = {
    slot: 1,
    owner: "one",
    repoKey: "app",
    repo: "app",
    startedAt: 0,
    canSkipChecks: true,
  }
  await show(queueState({ running: [run], slots: [slot] }))
  return openSheet("one")
}

beforeEach(() => {
  posts = []
  refusal = null
  vi.stubGlobal("ResizeObserver", NoResizeObserver)
  vi.stubGlobal("matchMedia", () => ({
    matches: false,
    addEventListener: () => {},
    removeEventListener: () => {},
  }))
  localStorage.clear()
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

it("keeps the details of a run in its sheet", async () => {
  await show(
    queueState({
      running: [
        runningRun({ steps: [step("Tests web", { result: "running" })] }),
      ],
    })
  )
  expect(screen.getByText("Tests web")).toBeTruthy()
  expect(screen.queryByRole("button", { name: "Stop one" })).toBeNull()
  const sheet = await openSheet("one")
  expect(sheet.getByRole("button", { name: "Stop one" })).toBeTruthy()
  expect(sheet.getByRole("tab", { name: "Timeline" })).toBeTruthy()
})

it("stops a run on the second click only", async () => {
  const sheet = await openRunning({})
  await userEvent.click(sheet.getByRole("button", { name: "Stop one" }))
  expect(posts).toEqual([])
  await userEvent.click(
    sheet.getByRole("button", { name: "Confirm: Stop one" })
  )
  expect(posts).toEqual([
    { path: "/api/runs/stop", body: { repoKey: "app", name: "one" } },
  ])
})

it("says why an action failed", async () => {
  refusal = "the run has ended"
  const sheet = await openRunning({})
  await userEvent.click(sheet.getByRole("button", { name: "Pause one" }))
  expect(await sheet.findByText("Could not pause one")).toBeTruthy()
  expect(sheet.getByText("the run has ended")).toBeTruthy()
})

it("keeps a refused stop with its run until it is put away", async () => {
  refusal = "the owner is not a commit-queue runner"
  const sheet = await openRunning({})
  await userEvent.click(sheet.getByRole("button", { name: "Stop one" }))
  await userEvent.click(
    sheet.getByRole("button", { name: "Confirm: Stop one" })
  )
  expect(await sheet.findByText("Could not stop one")).toBeTruthy()
  expect(sheet.queryByText(/^stopping/)).toBeNull()
  await userEvent.keyboard("{Escape}")
  expect(await screen.findByText("action failed")).toBeTruthy()
  const again = await openSheet("one")
  await userEvent.click(again.getByRole("button", { name: "Dismiss" }))
  expect(again.queryByText("Could not stop one")).toBeNull()
})

it("shows a run as stopping as soon as the stop is sent", async () => {
  const sheet = await openRunning({})
  await userEvent.click(sheet.getByRole("button", { name: "Stop one" }))
  await userEvent.click(
    sheet.getByRole("button", { name: "Confirm: Stop one" })
  )
  expect(await sheet.findByText(/^stopping/)).toBeTruthy()
  expect(
    sheet.getByRole<HTMLButtonElement>("button", { name: "Stop one" }).disabled
  ).toBe(true)
})

it("says since when a run is stopping, and lets a long one be asked again", async () => {
  const sheet = await openRunning({ stopAskedAt: 10000 - 45000 })
  expect(sheet.getByText(/^stopping 45/)).toBeTruthy()
  expect(
    sheet.getByRole<HTMLButtonElement>("button", { name: "Stop one" }).disabled
  ).toBe(false)
})

it("tells a stop from a trip back in line", async () => {
  const sheet = await openRunning({ stopAskedAt: 8000, goingBack: true })
  expect(sheet.getByText("going back in line 2.0s")).toBeTruthy()
})

it("says that nothing was done when the second click does not come", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  try {
    const sheet = await openRunning({})
    await userEvent.click(sheet.getByRole("button", { name: "Stop one" }))
    await vi.advanceTimersByTimeAsync(9000)
    expect(
      sheet.getByRole("button", { name: "Confirm: Stop one" })
    ).toBeTruthy()
    await vi.advanceTimersByTimeAsync(1500)
    expect(
      sheet.getByText("Stop: not confirmed, nothing was done")
    ).toBeTruthy()
    expect(posts).toEqual([])
  } finally {
    vi.useRealTimers()
  }
})

// A click is lost when a redraw replaces the button between press and release.
it("keeps a button, and its confirm step, through a redraw", async () => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  try {
    const sheet = await openRunning({})
    const poll = async () => {
      const calls = vi.mocked(fetch).mock.calls.length
      await vi.advanceTimersByTimeAsync(2100)
      expect(vi.mocked(fetch).mock.calls.length).toBeGreaterThan(calls)
    }
    for (const name of [
      "Pause one",
      "Stop one",
      "Back in line: one",
      "Skip all checks: one",
    ]) {
      const button = sheet.getByRole("button", { name })
      await poll()
      expect(sheet.getByRole("button", { name })).toBe(button)
    }
    const stop = sheet.getByRole("button", { name: "Stop one" })
    await userEvent.click(stop)
    await poll()
    expect(sheet.getByRole("button", { name: "Confirm: Stop one" })).toBe(stop)
  } finally {
    vi.useRealTimers()
  }
})

it("skips one step", async () => {
  const sheet = await openRunning({
    pending: [{ name: "Build", typicalMs: 1000 }],
  })
  await userEvent.click(
    sheet.getByRole("button", { name: "Skip Build in one" })
  )
  expect(posts[0].body).toEqual({ repoKey: "app", name: "one", step: "Build" })
  expect(await sheet.findByText("skip requested")).toBeTruthy()
})

// A step that writes files runs to its end whatever is skipped, and the page
// must say so rather than leave it looking like a skip that did not work.
it("labels a step that has to finish", async () => {
  const sheet = await openRunning({
    steps: [step("Formatting", { result: "running", finishing: true })],
  })
  expect(sheet.getByText("finishing, can't be interrupted")).toBeTruthy()
  expect(
    sheet.queryByRole("button", { name: "Skip Formatting in one" })
  ).toBeNull()
})

it("offers the e2e skips and says what is skipped", async () => {
  const sheet = await openRunning({
    hasE2E: true,
    e2eSkip: { text: "Android e2e skipped" },
    suiteGroups: [
      {
        group: "mobile",
        steps: ["End-to-end tests mobile"],
        names: ["iOS"],
      },
    ],
  })
  expect(sheet.getByText("Android e2e skipped")).toBeTruthy()
  expect(sheet.getByRole("button", { name: "Skip e2e in one" })).toBeTruthy()
  await userEvent.click(
    sheet.getByRole("button", { name: "Skip mobile e2e tests in one" })
  )
  expect(posts[0].body).toEqual({
    repoKey: "app",
    name: "one",
    steps: ["End-to-end tests mobile"],
  })
})

function onDemand(
  ios: OnDemandSuite["state"],
  android: OnDemandSuite["state"]
): OnDemandSuite[] {
  const suite = (
    name: string,
    shown: string,
    state: OnDemandSuite["state"]
  ) => ({
    suite: name,
    step: `End-to-end tests ${name}`,
    name: shown,
    group: "mobile",
    state,
  })
  return [
    suite("mobile", "iOS", ios),
    suite("mobile-android", "Android", android),
  ]
}

it("runs a waiting commit's on-demand suites, one or all, or takes it back", async () => {
  await show(
    queueState({
      waiting: [
        waitingRun("a", { onDemand: onDemand("offered", "offered") }),
        waitingRun("b", { onDemand: onDemand("asked", "offered") }),
      ],
    })
  )
  const a = await openSheet("a")
  for (const label of ["iOS", "Android"])
    expect(
      a.getByRole("button", { name: `Run ${label} e2e in a` })
    ).toBeTruthy()
  await userEvent.click(a.getByRole("button", { name: "Run mobile e2e in a" }))
  expect(posts[0]).toEqual({
    path: "/api/runs/with-e2e",
    body: { repoKey: "app", name: "a", suites: ["mobile", "mobile-android"] },
  })
  // Shown at once, before the next poll.
  expect(
    a.getByRole("button", { name: "Don't run mobile e2e in a" })
  ).toBeTruthy()
  await userEvent.keyboard("{Escape}")

  const b = await openSheet("b")
  await userEvent.click(
    b.getByRole("button", { name: "Don't run iOS e2e in b" })
  )
  expect(posts[1].body).toEqual({
    repoKey: "app",
    name: "b",
    suites: ["mobile"],
    undo: true,
  })
})

it("says when a running commit is too far along for a suite", async () => {
  const [ios, android] = onDemand("closed", "offered")
  const sheet = await openRunning({
    e2eAsk: { text: "web e2e asked for", suites: ["web"] },
    onDemand: [{ ...ios, tooLate: true }, android],
  })
  expect(sheet.getByText("web e2e asked for")).toBeTruthy()
  expect(sheet.getByText("iOS e2e asked too late")).toBeTruthy()
  expect(
    sheet.getByRole("note", { name: /^Run iOS e2e: not available.*are over/ })
  ).toBeTruthy()
  refusal = "too late: the end-to-end tests of one are over"
  await userEvent.click(
    sheet.getByRole("button", { name: "Run Android e2e in one" })
  )
  expect(
    await sheet.findByText(/the end-to-end tests of one are over/)
  ).toBeTruthy()
})

it("explains what cannot reach a run's worker", async () => {
  const sheet = await openRunning({ skipReach: "never", hasE2E: true })
  for (const label of ["Pause", "Skip e2e", "Skip all checks"])
    expect(
      sheet.getByRole("note", { name: new RegExp(`^${label}: not available`) })
    ).toBeTruthy()
})

it("moves a waiting run up the line", async () => {
  await show(
    queueState({
      waiting: [waitingRun("a"), waitingRun("b", { position: 2 })],
    })
  )
  const sheet = await openSheet("b")
  await userEvent.click(sheet.getByRole("button", { name: "Move b up" }))
  expect(posts).toEqual([
    { path: "/api/waiting/reorder", body: { ids: ["ticket-b", "ticket-a"] } },
  ])
})

it("shows stats over the server's window, and the changelog", async () => {
  await show(queueState({ defaultWindow: 35 }))
  const stats = await openSheet("Stats")
  expect(stats.getByText("last 35 runs")).toBeTruthy()
  await userEvent.keyboard("{Escape}")
  const changelog = await openSheet("Changelog of v1")
  expect(await changelog.findByText("flag")).toBeTruthy()
})

function cloudRun(more: Partial<CloudRun> = {}): CloudRun {
  const run = runningRun({
    name: "far",
    steps: [step("Tests web", { result: "running", durationMs: null })],
  })
  return { id: "s/app/far@0", asOf: 10000, run, ...more }
}

it("shows cloud runs, which can only be watched", async () => {
  await show(
    queueState({
      cloud: {
        runs: [
          cloudRun({ sessionUrl: "https://claude.ai/code/session_1" }),
          cloudRun({
            id: "done",
            run: runningRun({ name: "done", state: "finished", exitCode: 0 }),
          }),
        ],
      },
    })
  )
  const section = within(screen.getByRole("region", { name: "Cloud" }))
  expect(section.getByText("Tests web")).toBeTruthy()
  expect(section.queryByText("lost contact")).toBeNull()
  const sheet = await openSheet("far")
  expect(
    sheet.getByRole("link", { name: "Open the session" }).getAttribute("href")
  ).toBe("https://claude.ai/code/session_1")
  expect(sheet.queryByRole("button", { name: /Stop|Skip|Pause/ })).toBeNull()
})

it("reads a cloud run's log", async () => {
  await show(queueState({ cloud: { runs: [cloudRun()] } }))
  vi.stubGlobal(
    "fetch",
    vi.fn(async (path: string) =>
      path === "/api/cloud/log?id=s%2Fapp%2Ffar%400"
        ? new Response("the last line")
        : Response.json(queueState({ cloud: { runs: [cloudRun()] } }))
    )
  )
  const sheet = await openSheet("far")
  await userEvent.click(sheet.getByRole("tab", { name: "Log" }))
  expect(await sheet.findByText("the last line")).toBeTruthy()
})

it("says when a cloud run or the inbox is lost", async () => {
  await show(
    queueState({
      cloud: { runs: [cloudRun({ lost: true })], problem: "Cannot read it" },
    })
  )
  expect(screen.getByText("lost contact")).toBeTruthy()
  expect(screen.getByText("Cannot read it")).toBeTruthy()
})

it("has no Cloud section without an inbox", async () => {
  await show(queueState())
  expect(screen.queryByRole("region", { name: "Cloud" })).toBeNull()
})
