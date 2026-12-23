import type {
  LiveStep,
  QueueState,
  RunningRun,
  Summary,
  WaitingRun,
} from "@/lib/types"

// Queue states for the tests.

const NONE: Summary = { count: 0, p50: null, p95: null, max: null }
const NO_MODE = { runs: 0, run: NONE, tests: NONE }

export function step(name: string, more: Partial<LiveStep> = {}): LiveStep {
  return {
    name,
    seq: 0,
    startedAt: 1000,
    endedAt: 5000,
    durationMs: 4000,
    result: "passed",
    note: null,
    derived: false,
    elapsedMs: null,
    typicalMs: null,
    ...more,
  }
}

export function runningRun(more: Partial<RunningRun> = {}): RunningRun {
  return {
    id: "app/one",
    name: "one",
    repoKey: "app",
    repo: "app",
    state: "running",
    branch: "feat/one",
    reportDir: null,
    subject: "feat: one",
    sha: null,
    queuedAt: 0,
    slot: 1,
    handedTo: null,
    slotAcquiredAt: 1000,
    finishedAt: null,
    exitCode: null,
    slotWaitMs: 0,
    runMs: null,
    failure: null,
    requeues: 0,
    skipRequested: null,
    steps: [],
    pending: [],
    where: null,
    testMode: null,
    elapsedMs: 9000,
    skipReach: "now",
    ...more,
  }
}

export function waitingRun(
  name: string,
  more: Partial<WaitingRun> = {}
): WaitingRun {
  return {
    position: 1,
    id: `ticket-${name}`,
    name,
    repoKey: "app",
    repo: "app",
    branch: null,
    subject: null,
    skipRequested: null,
    where: null,
    queuedAt: 0,
    waitMs: 1000,
    ...more,
  }
}

export function queueState(more: Partial<QueueState> = {}): QueueState {
  return {
    generatedAt: 10000,
    slotCount: 2,
    slots: [],
    running: [],
    heldWithoutRun: [],
    abandoned: [],
    waiting: [],
    recent: [],
    bottlenecks: {
      runs: 0,
      passed: 0,
      steps: [],
      slotWait: NONE,
      run: NONE,
      total: NONE,
      byTestMode: { sequential: NO_MODE, parallel: NO_MODE },
      slowest: [],
    },
    history: { runs: 0, steps: 0 },
    targets: null,
    devices: null,
    version: { running: "v1" },
    defaultWindow: 50,
    ...more,
  }
}
