import { useState } from "react"

const KEY = "commit-queue-window"

function saved(): number | null {
  try {
    const value = Number(localStorage.getItem(KEY))
    return Number.isInteger(value) && value > 0 ? value : null
  } catch {
    return null
  }
}

/**
 * How many runs the statistics cover: this browser's choice, or null for the
 * server's --window.
 */
export function useStatsWindow() {
  const [window, setWindow] = useState(saved)
  const choose = (value: number) => {
    setWindow(value)
    try {
      localStorage.setItem(KEY, String(value))
    } catch {
      // Private browsing: the choice lasts as long as the page.
    }
  }
  return [window, choose] as const
}
