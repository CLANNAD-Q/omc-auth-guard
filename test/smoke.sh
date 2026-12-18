#!/bin/sh
# Exercise the real CPA native loader against a temporary, isolated config.
# Run on a Linux Docker host: sh test/smoke.sh path/to/omc-auth-guard.so [CPA_IMAGE]
set -eu
so=$(realpath "$1")
image=${2:-eceasy/cli-proxy-api:v8.1.17}
d=$(mktemp -d)
name=guard-smoke-$(basename "$d" | tr '[:upper:].' '[:lower:]-')
cleanup() { docker rm -f "$name" >/dev/null 2>&1 || :; rm -rf "$d"; }
trap cleanup EXIT
mkdir -p "$d/plugins/linux/amd64" "$d/auth/agy-home/.gemini"
# CPA derives the plugin id from the file name and only loads ids listed under plugins.configs.
cp "$so" "$d/plugins/linux/amd64/omc-auth-guard.so"
# One real credential, one stray hidden cache, one JSON nested in a subdirectory.
printf '%s\n' '{"type":"workbuddy","site":"workbuddy","uid":"fixture","access":"synthetic-token-not-for-output"}' > "$d/auth/workbuddy-fixture.json"
printf '%s\n' '{"cached":true}' > "$d/auth/.stray-cache.json"
printf '%s\n' '{"name":"inner"}' > "$d/auth/agy-home/.gemini/mcp.json"
printf '%s\n' 'host: 127.0.0.1' 'port: 8317' 'auth-dir: /stage/auth' 'remote-management:' '  secret-key: fixture-management-only' '  disable-control-panel: true' 'plugins:' '  enabled: true' '  dir: /stage/plugins' '  configs:' '    omc-auth-guard:' '      enabled: true' > "$d/config.yaml"
# The auth dir is discovered from the host's -config argument, not from an override.
docker run -d --name "$name" --network none --memory 320m -e OMC_AUTH_GUARD_DATA_DIR=/stage/plugins/auth-guard -v "$d:/stage" -w /stage "$image" /CLIProxyAPI/CLIProxyAPI -config /stage/config.yaml >/dev/null
pid=$(docker inspect --format '{{.State.Pid}}' "$name")
get() { nsenter -t "$pid" -n curl -sS -m 4 "$@"; }
url=http://127.0.0.1:8317
for i in $(seq 1 15); do
  code=$(get -o /dev/null -w '%{http_code}' "$url/v0/resource/plugins/omc-auth-guard/ui" 2>/dev/null || :)
  [ "$code" != 200 ] || break
  sleep 1
done
if [ "$code" != 200 ]; then docker logs "$name"; exit 1; fi
base=$url/v0/management/plugins/omc-auth-guard
auth='Authorization: Bearer fixture-management-only'
get -f "$url/v0/resource/plugins/omc-auth-guard/ui" | grep -q '凭证卫士'
get -f "$url/v0/resource/plugins/omc-auth-guard/mark.svg" | grep -q '<svg'
[ "$(get -o /dev/null -w '%{http_code}' "$base/scan")" = 401 ]
[ "$(get -o /dev/null -w '%{http_code}' -X POST -H 'Content-Type: application/json' -d '{"confirm":true,"ids":[".stray-cache.json"]}' "$base/isolate")" = 401 ]
get -f -H "$auth" "$base/scan" | python3 -c '
import sys, json
raw = sys.stdin.read()
assert "synthetic-token-not-for-output" not in raw
data = json.loads(raw)
assert data["auth_dir"] == "/stage/auth", data["auth_dir"]
assert data["valid"] == 1, data
kinds = {f["id"]: f["kind"] for f in data["findings"]}
assert kinds == {".stray-cache.json": "hidden_state", "agy-home": "nested_dir"}, kinds
print("PASS: auth dir discovered from the host config; only stray entries are reported")'
get -f -X POST -H "$auth" -H 'Content-Type: application/json' -d '{"confirm":true,"ids":["workbuddy-fixture.json","agy-home"]}' "$base/isolate" | python3 -c 'import sys,json; x=json.load(sys.stdin); assert x["isolated"]==0 and len(x["failed"])==2, x'
[ -f "$d/auth/workbuddy-fixture.json" ]
get -f -X POST -H "$auth" -H 'Content-Type: application/json' -d '{"confirm":true,"ids":[".stray-cache.json"]}' "$base/isolate" | python3 -c 'import sys,json; x=json.load(sys.stdin); assert x["isolated"]==1 and not x["failed"], x'
[ ! -e "$d/auth/.stray-cache.json" ]
qid=$(get -f -H "$auth" "$base/isolated" | python3 -c 'import sys,json; items=json.load(sys.stdin)["items"]; assert len(items)==1 and items[0]["original"]==".stray-cache.json", items; print(items[0]["id"])')
get -f -X POST -H "$auth" -H 'Content-Type: application/json' -d "{\"id\":\"$qid\"}" "$base/restore" >/dev/null
[ -f "$d/auth/.stray-cache.json" ]
echo 'PASS: isolate refuses credentials and directories, moves a stray file out, and restores it'
