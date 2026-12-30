// The JSON of internal/queuedash (types.go, where.go, reports.go). Times are
// Unix milliseconds.

export type StepResult =
  "running" | "passed" | "failed" | "warning" | "skipped" | "ended"
export type TestMode = "sequential" | "parallel"

export interface StepWhere {
  location: "local" | "remote" | "mixed"
  label: string
}

export interface Where {
  location: "local" | "remote"
  runner: string
  label: string
  reason: string
  macChecks?: string[]
  assumed?: boolean
}

export interface RunStep {
  name: string
  label?: string
  seq: number
  startedAt: number | null
  endedAt: number | null
  durationMs: number | null
  result: StepResult
  note: string | null
  derived: boolean
  where?: StepWhere
  reason?: string
}

export interface LiveStep extends RunStep {
  elapsedMs: number | null
  typicalMs: number | null
  finishing?: boolean
}

export interface PendingStep {
  name: string
  label?: string
  typicalMs: number | null
  where?: StepWhere
  reason?: string
  slotHolders?: string
}

export interface E2ESkip {
  text: string
  suites?: string[]
}

/** Which e2e suites someone asked for. */
export interface E2EAsk {
  text: string
  suites: string[]
}

/** An e2e suite that runs only when someone asks for it. */
export interface OnDemandSuite {
  /** Its name in the config, which a request gives. */
  suite: string
  step: string
  name: string
  group?: string
  state: "offered" | "asked" | "started" | "closed"
  /** Asked for after the run took no more requests. */
  tooLate?: boolean
}

export interface SuiteGroup {
  group: string
  steps: string[]
  names: string[]
  undo?: boolean
}

export interface Run {
  id: string
  name: string
  repoKey: string
  repo: string
  state: "waiting" | "running" | "finished" | "abandoned"
  branch: string | null
  reportDir: string | null
  subject: string | null
  sha: string | null
  queuedAt: number | null
  slot: number | null
  handedTo: string | null
  slotAcquiredAt: number | null
  finishedAt: number | null
  exitCode: number | null
  slotWaitMs: number | null
  runMs: number | null
  failure: string | null
  requeues: number
  skipRequested: string[] | null
  skipChecksAsked?: boolean
  checksSkipped?: boolean
  pausedAt?: number
  /** When someone asked it to stop; goingBack: to go back in line. */
  stopAskedAt?: number
  goingBack?: boolean
  hasE2E?: boolean
  steps: RunStep[]
  where: Where | null
  testMode: TestMode | null
  e2eSkip?: E2ESkip
  e2eAsk?: E2EAsk
  onDemand?: OnDemandSuite[]
}

export interface RunningRun extends Run {
  elapsedMs: number | null
  steps: LiveStep[]
  pending: PendingStep[]
  skipReach: "now" | "starting" | "never"
  suiteGroups?: SuiteGroup[]
}

export interface WaitingRun {
  position: number
  id: string
  name: string
  repoKey: string
  repo: string
  branch: string | null
  subject: string | null
  skipRequested: string[] | null
  target?: string
  hasE2E?: boolean
  e2eSkip?: E2ESkip
  e2eAsk?: E2EAsk
  onDemand?: OnDemandSuite[]
  suiteGroups?: SuiteGroup[]
  scheduled?: boolean
  canSkipChecks?: boolean
  heldAt?: number
  where: Where | null
  queuedAt: number
  waitMs: number
}

export interface QueueSlot {
  slot: number
  owner: string
  repoKey: string
  repo: string
  startedAt: number
  worker?: string
  where?: Where
  canSkipChecks?: boolean
}

export interface Summary {
  count: number
  p50: number | null
  p95: number | null
  max: number | null
}

export interface StepStat extends Summary {
  name: string
  label?: string
  derived: boolean
  group: boolean
}

export interface SlowRun {
  id: string
  name: string
  branch: string | null
  finishedAt: number | null
  exitCode: number | null
  runMs: number | null
  slotWaitMs: number | null
  slowestStep: { name: string; label?: string; durationMs: number } | null
  where: Where | null
}

export interface ModeStats {
  runs: number
  run: Summary
  tests: Summary
}

export interface Bottlenecks {
  runs: number
  passed: number
  steps: StepStat[]
  slotWait: Summary
  run: Summary
  total: Summary
  byTestMode: Record<TestMode, ModeStats>
  slowest: SlowRun[]
}

export interface Device {
  name: string
  label: string
  used: number
  slots: number
  down?: boolean
}

export interface Target {
  value: string
  label: string
}

export interface QueueState {
  generatedAt: number
  slotCount: number
  slots: QueueSlot[]
  running: RunningRun[]
  heldWithoutRun: QueueSlot[]
  abandoned: RunningRun[]
  waiting: WaitingRun[]
  recent: Run[]
  bottlenecks: Bottlenecks
  history: { runs: number; steps: number }
  targets: Target[] | null
  devices: Device[] | null
  version: { running: string; installed?: string }
  /** The server's --window. Absent from servers older than this page. */
  defaultWindow?: number
  /** Absent without an inbox, and from servers older than this page. */
  cloud?: CloudView
}

/** A cloud session's run. The page can only look at it. */
export interface CloudRun {
  id: string
  sessionUrl?: string
  /** Unfinished, but its session has stopped reporting. */
  lost?: boolean
  /** The time its elapsed times are measured to. */
  asOf: number
  run: RunningRun
}

export interface CloudView {
  runs: CloudRun[]
  problem?: string
}

export type FileKind = "text" | "image" | "video" | "html" | "other"

export interface ReportFile {
  path: string
  size: number
  kind: FileKind
}

export interface ReportGroup {
  name: string
  findings: boolean
  files: ReportFile[]
}

export interface ReportListing {
  runId: string
  dir: string
  exists: boolean
  groups: ReportGroup[]
  truncated: boolean
}

/** What names a run to the server. */
export interface RunRef {
  repoKey: string
  name: string
}
