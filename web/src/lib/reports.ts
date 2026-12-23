import type { ReportFile, ReportGroup, ReportListing, Run } from "@/lib/types"

/** Longer text shows its end only: failures summarize there. */
export const TEXT_TAIL_BYTES = 1 << 20

/**
 * Report folders by step name, where the folder is not the step name lowercased
 * and hyphenated. A step "<name> <app>" (Lint portal, End-to-end tests mobile)
 * reads <folder>/<app>.
 */
const STEP_FOLDERS: Record<string, string> = {
  "End-to-end tests": "e2e",
  Oracles: "oracles",
  "Go linting": "go-lint",
  "SRP compliance": "srp",
  "Next image refs": "next-image",
  "Next link check": "next-link",
}

function slug(name: string): string {
  return name.trim().toLowerCase().replace(/\s+/g, "-")
}

/** The report folders a step's name could map to, most specific first. */
export function stepFolders(name: string): string[] {
  const out: string[] = []
  for (const [step, folder] of Object.entries(STEP_FOLDERS)) {
    if (name === step) out.push(folder)
    else if (name.startsWith(`${step} `))
      out.push(`${folder}/${slug(name.slice(step.length + 1))}`)
  }
  const words = name.trim().split(/\s+/)
  if (words.length > 1)
    out.push(`${slug(words.slice(0, -1).join(" "))}/${slug(words.at(-1)!)}`)
  out.push(slug(name))
  return out
}

/** folder's own group and the ones under it: lint covers lint/portal. */
function groupsIn(listing: ReportListing, folder: string): ReportGroup[] {
  return listing.groups.filter(
    (g) => g.name === folder || g.name.startsWith(`${folder}/`)
  )
}

export interface StepReport {
  folder: string
  findings: boolean
}

/** Where a step's report is, once it is written. */
export function stepReport(
  listing: ReportListing | null,
  step: string
): StepReport | null {
  if (!listing?.exists) return null
  for (const folder of stepFolders(step)) {
    const groups = groupsIn(listing, folder)
    if (groups.length)
      return { folder, findings: groups.some((g) => g.findings) }
  }
  return null
}

export function allFiles(listing: ReportListing): ReportFile[] {
  return listing.groups.flatMap((g) => g.files)
}

/**
 * The file to open first. wanted is a file, or a check's folder: its findings,
 * or its full report.
 */
export function firstFile(
  listing: ReportListing,
  wanted: string | null
): ReportFile | null {
  const exact = allFiles(listing).find((f) => f.path === wanted)
  if (exact) return exact
  const inFolder = wanted ? groupsIn(listing, wanted) : []
  const pool = inFolder.length ? inFolder : listing.groups
  return (pool.find((g) => g.findings) ?? pool[0])?.files[0] ?? null
}

export function fileURL(runId: string, path: string): string {
  const escaped = path.split("/").map(encodeURIComponent).join("/")
  return `/reports/${encodeURIComponent(runId)}/${escaped}`
}

/**
 * What the viewer says when a run's report folder is not there. A running run
 * has not written its reports yet, or its runner has not sent them; only a
 * finished run's folder is really gone.
 */
export function missingReports(run: Run | undefined, running: boolean): string {
  if (!run || !running)
    return "This run's report folder no longer exists: its worktree was removed or its reports cleaned."
  if (run.where?.location === "remote" && run.where.label)
    return `Reports are still on their way from ${run.where.label}; this refreshes on its own.`
  return "This run has not written its reports yet; this refreshes on its own."
}
