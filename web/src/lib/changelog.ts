export type ChangelogBlock =
  | { kind: "version" | "heading" | "text"; text: string }
  | { kind: "list"; items: string[] }

/** changie's output: headings, one-line bullets and plain lines. */
export function parseChangelog(markdown: string): ChangelogBlock[] {
  const blocks: ChangelogBlock[] = []
  for (const line of markdown.split("\n")) {
    const last = blocks.at(-1)
    if (line.startsWith("* ")) {
      if (last?.kind === "list") last.items.push(line.slice(2))
      else blocks.push({ kind: "list", items: [line.slice(2)] })
    } else if (line.startsWith("### ")) {
      blocks.push({ kind: "heading", text: line.slice(4) })
    } else if (line.startsWith("## ")) {
      blocks.push({ kind: "version", text: line.slice(3) })
    } else if (line && !line.startsWith("# ")) {
      blocks.push({ kind: "text", text: line })
    }
  }
  return blocks
}
