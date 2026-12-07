package workerpool

import _ "embed"

// Lib is the worker-side shell library (worker-lib.sh): machine-wide slot
// locks with stale takeover, per-slot CPU limits and the stale-process
// sweep. `commit-queue worker lib` prints it, so a worker needs nothing from
// claude-hooks installed to take runs.
//
//go:embed worker-lib.sh
var Lib string
