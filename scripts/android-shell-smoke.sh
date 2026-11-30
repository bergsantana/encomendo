#!/usr/bin/env bash
# Smoke test of the Android shell on a running emulator or a phone on adb (step 8.22):
# it builds the debug shell and its UiAutomator test, signs up a fresh owner with one
# store on the local stack through the API, and runs ShellSmokeTest, which opens the
# shell, signs in on the admin's login page and checks that "Hoje" opens.
#
# Needs, on this machine:
#   - the built-image stack:   make stack-up         (admin at http://admin.localhost:8080)
#   - adb, with one device:    adb devices           (an emulator, or a phone with USB debugging)
#   - Docker, Node and pnpm:   the shell builds as in web/apps/android/README.md
#   - web dependencies:        (cd web && pnpm install --frozen-lockfile)
#   - python3, curl
# Several devices on adb: set ANDROID_SERIAL to the one to use.
#
#   scripts/android-shell-smoke.sh
#
# On a failure the test leaves a screenshot and the accessibility tree on the device;
# this script copies them to web/apps/android/android/app/build/smoke-evidence/.
set -euo pipefail

root="$(git rev-parse --show-toplevel)"
android="$root/web/apps/android"
apk_dir="$android/android/app/build/outputs/apk"
package="br.com.encomendo.app"
# Port 8080 is fixed: the debug shell opens http://admin.localhost:8080 (capacitor.config.ts).
port=8080
base="http://admin.localhost:$port"

for tool in adb curl python3 docker pnpm; do
  command -v "$tool" >/dev/null || { echo "android-shell-smoke: $tool is not installed" >&2; exit 1; }
done
if ! adb get-state >/dev/null 2>&1; then
  echo "android-shell-smoke: no device on adb (adb devices); start an emulator or connect a phone" >&2
  exit 1
fi

# curl reaches the stack through loopback whatever the resolver does with *.localhost.
api() {
  local method="$1" path="$2" body="$3" token="${4:-}"
  local -a auth=()
  [[ -n "$token" ]] && auth=(-H "Authorization: Bearer $token")
  # A fresh benchmarking-range client address per run, as web/e2e/support.ts does, so the signup
  # limit (per IP) never counts a previous run.
  curl --fail-with-body --silent --show-error --resolve "admin.localhost:$port:127.0.0.1" \
    -X "$method" -H 'Content-Type: application/json' \
    -H "X-Forwarded-For: 198.18.$((RANDOM % 256)).$((1 + RANDOM % 254))" \
    ${auth[@]+"${auth[@]}"} -d "$body" "$base$path"
}

json_field() {
  python3 -I -c 'import json, sys; print(json.load(sys.stdin)[sys.argv[1]])' "$1"
}

echo "== building the debug shell and its test"
# Gradle only; adb runs on this machine. The sync comes first, as package.json's build:debug does,
# so the APK opens the local stack and never a stale release config.
(cd "$root/web" && pnpm --filter @encomendo/android sync:debug)
"$root/scripts/android-shell-docker.sh" :app:assembleDebug :app:assembleDebugAndroidTest

echo "== signing up a fresh owner on $base"
suffix="$(date +%s)-$RANDOM"
email="smoke-$suffix@example.com"
# Letters and digits only: the value crosses `adb shell`, which would read anything else as shell syntax.
password="Smoke$(head -c 12 /dev/urandom | od -An -tx1 | tr -d ' \n')"
store="Smoke-$suffix" # no spaces: the name crosses `adb shell`
session="$(api POST /auth/signup "{\"name\":\"Smoke Test\",\"email\":\"$email\",\"password\":\"$password\"}")"
token="$(printf '%s' "$session" | json_field accessToken)"
api POST /api/v1/admin/tenants "{\"name\":\"$store\",\"slug\":\"smoke-${suffix//[^0-9a-z]/}\"}" "$token" >/dev/null

echo "== installing"
# The phone's localhost is this machine's, for the admin (and the photos' host).
adb reverse tcp:$port tcp:$port
adb reverse tcp:9000 tcp:9000
adb uninstall "$package.test" >/dev/null 2>&1 || true
adb uninstall "$package" >/dev/null 2>&1 || true # a clean app: no session from a last run
adb install -r -t "$apk_dir/debug/app-debug.apk"
adb install -r -t "$apk_dir/androidTest/debug/app-debug-androidTest.apk"

echo "== running ShellSmokeTest"
# `am instrument` exits 0 whatever happens, so the verdict is read from its output.
output="$(adb shell am instrument -w \
  -e class "$package.ShellSmokeTest" \
  -e smokeEmail "$email" -e smokePassword "$password" -e smokeStore "$store" \
  "$package.test/androidx.test.runner.AndroidJUnitRunner" | tr -d '\r')" || true
printf '%s\n' "$output"

# Exactly one test: "OK (0 tests)" (a class that matched nothing) is not a pass.
if grep -qx 'OK (1 test)' <<<"$output"; then
  echo "android-shell-smoke: passed"
  exit 0
fi

evidence="$android/android/app/build/smoke-evidence"
rm -rf "$evidence" # no files from an older run next to this one's
mkdir -p "$evidence"
adb pull "/sdcard/Android/data/$package/files/smoke/." "$evidence" >/dev/null 2>&1 || true
echo "android-shell-smoke: FAILED (screen and accessibility tree, if saved: $evidence)" >&2
exit 1
