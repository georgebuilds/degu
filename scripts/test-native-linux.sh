#!/usr/bin/env bash
set -euo pipefail

release="$(realpath "${1:?expected package dir}")"
tag="v${2:?expected version}"
scratch="$(mktemp -d)"
pids=()
apparmor_profile=
cleanup() {
  if (("${#pids[@]}" > 0)); then kill "${pids[@]}" 2>/dev/null || true; fi
  if [[ -n "$apparmor_profile" ]]; then sudo apparmor_parser -R "$apparmor_profile" || true; fi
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

# Ubuntu's hosted runner restricts user namespaces. Allow this disposable app
# to launch its WebKit sandbox through the same AppArmor profile Wails documents.
if [[ "${DEGU_TEST_APPARMOR:-}" == true && -r /proc/sys/kernel/apparmor_restrict_unprivileged_userns ]] &&
   [[ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" == 1 ]]; then
  apparmor_profile="$scratch/degu-ci.apparmor"
  printf '%s\n' 'abi <abi/4.0>,' 'include <tunables/global>' \
    "profile degu-ci \"$gui\" flags=(unconfined) {" '  userns,' '}' > "$apparmor_profile"
  sudo apparmor_parser -r "$apparmor_profile"
fi

wait_for_url() {
  local file="$1" url=''
  for _ in {1..100}; do
    url="$(awk '/^  url / {print $2}' "$file")"
    if [[ -n "$url" ]]; then
      printf '%s\n' "$url"
      return
    fi
    sleep 0.1
  done
  return 1
}

wait_for_window() {
  local pid="$1" deadline=$((SECONDS + 30)) clients window properties
  while (( SECONDS < deadline )); do
    clients="$(xprop -root _NET_CLIENT_LIST 2>/dev/null || true)"
    # Openbox lists managed clients here. Searching the entire X tree can hit
    # a transient WebKit window that disappears during an X11 attribute read.
    for window in ${clients#*#}; do
      window="${window%,}"
      [[ "$window" =~ ^0x[0-9a-fA-F]+$ ]] || continue
      properties="$(xprop -id "$window" -notype _NET_WM_PID _NET_WM_NAME 2>/dev/null)" || continue
      if [[ "$properties" == $'_NET_WM_PID = '"$pid"$'\n_NET_WM_NAME = "degu"' ]]; then
        printf '%s\n' "$((window))"
        return
      fi
    done
    sleep 0.1
  done
  printf 'No managed Degu window for process %s.\n' "$pid" >&2
  return 1
}

if [[ -n "${DEGU_PRIOR_CLI:-}" ]]; then
  "$DEGU_PRIOR_CLI" -no-browser -port 19788 "$root" > "$scratch/prior.log" 2>&1 &
  prior_pid="$!"
  pids+=("$prior_pid")
  prior_url="$(wait_for_url "$scratch/prior.log")"
  curl -fsS -X PUT -H "Origin: ${prior_url%/}" -H 'Content-Type: application/json' \
    --data '{"tags":{"example.png":["previous-release"]}}' "${prior_url}api/tags"
  kill -TERM "$prior_pid"
  wait "$prior_pid"
  unset 'pids[-1]'
fi

openbox > "$scratch/wm.log" 2>&1 &
pids+=("$!")
"$cli" -no-browser -port 0 "$root" > "$scratch/cli.log" 2>&1 &
pids+=("$!")
url="$(wait_for_url "$scratch/cli.log")"
curl -fsS "${url}api/info" | jq -e --arg root "$root" '.root == $root'
if [[ -n "${DEGU_PRIOR_CLI:-}" ]]; then
  curl -fsS "${url}api/tags" | jq -e '.tags["example.png"] == ["previous-release"]'
fi
"$gui" "$root" > "$scratch/desktop.log" 2>&1 &
first_pid="$!"
pids+=("$first_pid")
first="$(wait_for_window "$first_pid")"
"$gui" "$other" > "$scratch/second.log" 2>&1 &
second_pid="$!"
pids+=("$second_pid")
second="$(wait_for_window "$second_pid")"
test "$first" != "$second"
test -s "$root/degu.db"
test -s "$other/degu.db"
timeout 10 xdotool windowactivate --sync "$second"
timeout 10 xdotool windowminimize --sync "$first"
timeout 10 "$gui" "$scratch/alias" > "$scratch/relaunch.log" 2>&1
for _ in {1..60}; do
  [[ "$(xdotool getactivewindow)" != "$first" ]] || break
  sleep 0.1
done
if [[ "$(xdotool getactivewindow)" != "$first" ]]; then
  echo 'Relaunching the same root did not activate the first window.' >&2
  xprop -id "$first" WM_STATE _NET_WM_STATE || true
  xprop -root _NET_ACTIVE_WINDOW || true
  exit 1
fi
curl -fsS "${url}api/healthz" | jq -e '.ok == true'
if [[ -n "${DEGU_SCREENSHOT:-}" ]]; then scrot --focused "$DEGU_SCREENSHOT"; fi
xdotool key Alt+F4
for _ in {1..60}; do
  kill -0 "$first_pid" 2>/dev/null || break
  sleep 0.1
done
if kill -0 "$first_pid" 2>/dev/null; then
  echo 'The first desktop app did not close.' >&2
  exit 1
fi
wait "$first_pid"
kill -0 "$second_pid"
curl -fsS "${url}api/healthz" | jq -e '.ok == true'
