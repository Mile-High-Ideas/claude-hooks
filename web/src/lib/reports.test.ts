import { expect, it } from "vitest"

import { fileURL, firstFile, missingReports, stepReport } from "@/lib/reports"
import type { ReportGroup, ReportListing } from "@/lib/types"
import { runningRun } from "@/test-state"

function group(name: string, findings = false): ReportGroup {
  const file = findings ? "findings.txt" : "full.txt"
  return {
    name,
    findings,
    files: [{ path: `${name}/${file}`, size: 1, kind: "text" }],
  }
}

function listing(...groups: ReportGroup[]): ReportListing {
  return { runId: "r", dir: "/d", exists: true, groups, truncated: false }
}

const all = listing(
  group("e2e/mobile"),
  group("go-lint"),
  group("go-tests"),
  group("lint/portal", true),
  group("next-link"),
  group("test-files")
)

it.each([
  ["End-to-end tests mobile", "e2e/mobile", false],
  ["Lint portal", "lint/portal", true],
  ["Lint", "lint", true],
  ["Next link check", "next-link", false],
  ["Go linting", "go-lint", false],
  ["Go tests", "go-tests", false],
  ["Test files", "test-files", false],
])("finds the report of %s", (step, folder, findings) => {
  expect(stepReport(all, step)).toEqual({ folder, findings })
})

it("has no report before one is written", () => {
  expect(stepReport(all, "Build")).toBeNull()
  expect(stepReport(null, "Lint")).toBeNull()
  expect(stepReport({ ...all, exists: false }, "Lint")).toBeNull()
})

it("opens the file asked for, else findings", () => {
  expect(firstFile(all, "next-link/full.txt")?.path).toBe("next-link/full.txt")
  expect(firstFile(all, "e2e")?.path).toBe("e2e/mobile/full.txt")
  expect(firstFile(all, null)?.path).toBe("lint/portal/findings.txt")
  expect(firstFile(listing(), null)).toBeNull()
})

it("escapes the run and each part of the path", () => {
  expect(fileURL("a/b", "x y/z#1.txt")).toBe("/reports/a%2Fb/x%20y/z%231.txt")
})

it("says a running run's reports are still to come", () => {
  const where = {
    location: "remote",
    runner: "",
    label: "Tower",
    reason: "",
  } as const
  expect(missingReports(runningRun({ where }), true)).toContain("from Tower")
  expect(missingReports(runningRun(), true)).toContain("not written")
  expect(missingReports(runningRun(), false)).toContain("no longer exists")
})
