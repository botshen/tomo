#!/usr/bin/env bash
# Exercise the real macOS compositor with mock data. Instrument a disposable
# copy so the monitor never ships, affects dev reload, or touches live chats.
set -euo pipefail
peers="${1:-1}"
seconds="${2:-10}"
if [[ ( "$peers" != --stream && ! "$peers" =~ ^[1-8]$ ) || ! "$seconds" =~ ^[1-9][0-9]{1,2}$ ]] || ((seconds > 300)); then
  echo 'Usage: scripts/perf-wait.sh [1-8 waiting members | --stream] [10-300 seconds]' >&2
  exit 2
fi
max_fps=10
stream_probe=false
if [[ "$peers" == --stream ]]; then
  stream_probe=true
  peers=8
  max_fps=35
  echo "Streaming eight replies over $seconds seconds"
else
  echo "Waiting for $peers members over $seconds seconds"
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
export PATH="$HOME/.nsh/bin:$PATH"
work="$(mktemp -d "${TMPDIR:-/tmp}/tomo-perf-wait.XXXXXXXX")"
trap 'rm -rf -- "$work"' EXIT
cd "$root/app"
cp -R App.tsx Collaboration.test.ts src assets nsh.json theme.json tsconfig.json "$work/"
cd "$work"

cat >> App.tsx <<'TS'

import { perfStats, setFpsEnabled, setFpsMode } from "nsh";
setFpsMode("hidden");
setFpsEnabled(true);
effect(() => {
  const rate = perfStats()?.fps;
  if (rate !== undefined) console.log("TOMO_FRAME_RATE", rate);
});
TS

printf '\nconst waitPeers = %d, waitSeconds = %d, streamProbe = %s;\n' "$peers" "$seconds" "$stream_probe" >> Collaboration.test.ts
cat >> Collaboration.test.ts <<'TS'

test("native frame budget for replies", async () => {
  if (streamProbe) {
    const steps = Math.round(waitSeconds * 1000 / 56);
    const app = await openReplyGroup(steps, true, true);
    await app.waitFor("答复7第" + steps + "段", { timeout: waitSeconds * 1800 + 6000 });
    checkReplies(app, steps);
    return;
  }
  const app = await openWaitingGroup(true, waitPeers);
  await app.waitUntil(() => app.texts().some(t => t.startsWith("思考中…")));
  await app.wait(waitSeconds * 1000);
  const elapsed = app.texts().map(t => Number(/^思考中… · (\d+)s$/.exec(t)?.[1]) || 0);
  expect(elapsed.filter(t => t >= waitSeconds - 2).length).toBeGreaterThan(waitPeers > 1 ? 1 : 0);
}, waitSeconds * 2000 + 10000);
TS

# Ignore startup and the one-shot animation. Allow for scheduling noise.
nsh test --offline --target macos --filter 'native frame budget' 2>&1 |
  awk -v duration="$seconds" -v ceiling="$max_fps" '
    $1 != "TOMO_FRAME_RATE" { print; next }
    ++samples == 1 { print "Startup rate", $2; next }
    $2 ~ /^[0-9]+([.][0-9]+)?$/ {
      n++
      if ($2 >= ceiling) high++
      rates = rates sprintf(" %.1f", $2)
    }
    END {
      print "NSH fps after startup" rates
      if (n < duration / 2) { print "Insufficient samples"; exit 1 }
      if (high * 2 >= n) { print "Frame rate budget exceeded", ceiling; exit 1 }
    }
  '
