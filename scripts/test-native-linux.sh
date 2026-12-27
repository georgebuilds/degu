#!/usr/bin/env bash
set -euo pipefail

release="$(realpath "${1:?expected package dir}")"
tag="v${2:?expected version}"
scratch="$(mktemp -d)"
pids=()
cleanup() {
  if (("${#pids[@]}" > 0)); then kill "${pids[@]}" 2>/dev/null || true; fi
  for log in "$scratch"/*.log; do [[ ! -f "$log" ]] || tail -30 "$log"; done
  rm -rf "$scratch"
}
trap cleanup EXIT
export XDG_CACHE_HOME="$scratch/cache"
export XDG_CONFIG_HOME="$scratch/config"
export XDG_DATA_HOME="$scratch/data"
export XDG_RUNTIME_DIR="$scratch/runtime"
mkdir -m 700 "$XDG_RUNTIME_DIR"
mkdir "$scratch/bin" "$scratch/media # 100% café" "$scratch/second root"
root="$scratch/media # 100% café"
other="$scratch/second root"
ln -s "$root" "$scratch/alias"
tar -xzf "$release/degu-$tag-linux-amd64.tar.gz" -C "$scratch/bin"
gui="$scratch/bin/degu"
cli="$release/degu-cli-$tag-linux-amd64"

openbox > "$scratch/wm.log" 2>&1 &
pids+=("$!")
"$cli" -no-browser -port 0 "$root" > "$scratch/cli.log" 2>&1 &
pids+=("$!")
url=''
for _ in {1..100}; do
  url="$(awk '/^  url / {print $2}' "$scratch/cli.log")"
  [[ -z "$url" ]] || break
  sleep 0.1
done
[[ -n "$url" ]]
curl -fsS "${url}api/info" | jq -e --arg root "$root" '.root == $root'
"$gui" "$root" > "$scratch/desktop.log" 2>&1 &
first_pid="$!"
pids+=("$first_pid")
first="$(timeout 30 xdotool search --sync --onlyvisible --all --limit 1 --pid "$first_pid" --name '^degu$')"
"$gui" "$other" > "$scratch/second.log" 2>&1 &
second_pid="$!"
pids+=("$second_pid")
second="$(timeout 30 xdotool search --sync --onlyvisible --all --limit 1 --pid "$second_pid" --name '^degu$')"
test "$first" != "$second"
test -s "$root/degu.db"
test -s "$other/degu.db"
xdotool windowactivate --sync "$second"
xdotool windowminimize "$first"
timeout 10 "$gui" "$scratch/alias" > "$scratch/relaunch.log" 2>&1
for _ in {1..60}; do
  [[ "$(xdotool getactivewindow)" != "$first" ]] || break
  sleep 0.1
done
test "$(xdotool getactivewindow)" = "$first"
curl -fsS "${url}api/healthz" | jq -e '.ok == true'
if [[ -n "${DEGU_SCREENSHOT:-}" ]]; then scrot --focused "$DEGU_SCREENSHOT"; fi
xdotool key Alt+F4
for _ in {1..60}; do
  kill -0 "$first_pid" 2>/dev/null || break
  sleep 0.1
done
wait "$first_pid"
kill -0 "$second_pid"
curl -fsS "${url}api/healthz" | jq -e '.ok == true'
