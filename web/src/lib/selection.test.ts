import { expect, it } from "vitest"

import { findRun } from "@/lib/selection"
import type { Run } from "@/lib/types"
import { queueState, runningRun, waitingRun } from "@/test-state"

const one = { repoKey: "app", name: "one" }
const finished: Run = runningRun({ id: "app/one@1", state: "finished" })

it("follows a commit from the line to its result", () => {
  const waiting = queueState({ waiting: [waitingRun("one")] })
  const running = queueState({ running: [runningRun()], recent: [finished] })
  const done = queueState({ recent: [finished] })
  expect(
    [waiting, running, done, queueState()].map((s) => findRun(s, one)?.kind)
  ).toEqual(["waiting", "running", "finished", undefined])
})

it("keeps to the finished run that was opened when its name runs again", () => {
  const state = queueState({ running: [runningRun()], recent: [finished] })
  const found = findRun(state, { ...one, finishedId: "app/one@1" })
  expect(found?.kind).toBe("finished")
})
