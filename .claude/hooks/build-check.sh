#!/usr/bin/env bash
# Stop hook: Claude may not end a turn with code that doesn't build or vet.
# Tests are deliberately NOT run here: a failing test is expected at a [red] checkpoint.
input="$(cat)"

# Allow one forced retry only. If this stop already follows a hook block, let it end
# so Claude can report the blocker (AGENTS.md stop rule) instead of looping.
if printf '%s' "$input" | grep -Eq '"stop_hook_active"[[:space:]]*:[[:space:]]*true'; then
  exit 0
fi

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0

if ! out="$(go build ./... 2>&1 && go vet ./... 2>&1)"; then
  {
    echo "go build / go vet failed. Fix this before ending the turn."
    echo "If you can't fix it, report the root blocker. Do not weaken tests or disable checks."
    printf '%s\n' "$out" | tail -n 30
  } >&2
  exit 2
fi
exit 0
