#!/usr/bin/env bash
set -euo pipefail

desktop="${DEGU_TEST_DESKTOP:?expected a native test binary}"
profile=''
cleanup() {
  if [[ -n "$profile" ]]; then
    sudo apparmor_parser -R "$profile" || true
    rm -f "$profile"
  fi
}
trap cleanup EXIT

# Give the test executable access to user namespaces so WebKit can create its sandbox.
if [[ -r /proc/sys/kernel/apparmor_restrict_unprivileged_userns ]] &&
   [[ "$(cat /proc/sys/kernel/apparmor_restrict_unprivileged_userns)" == 1 ]]; then
  profile="$(mktemp)"
  printf '%s\n' 'abi <abi/4.0>,' 'include <tunables/global>' \
    "profile degu-media-ci \"$desktop\" flags=(unconfined) {" '  userns,' '}' > "$profile"
  sudo apparmor_parser -r "$profile"
fi

timeout --kill-after=5s 120s xvfb-run -a dbus-run-session -- node --test scripts/test-media-browser.mjs
