#!/usr/bin/env bash
# Exercise the public wizard with a fake CLI, not a live Feishu tenant.
set -euo pipefail
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
export PATH="$tmp/bin:$PATH" XDG_STATE_HOME="$tmp/state" CALLS="$tmp/calls"
mkdir "$tmp/bin"
cat > "$tmp/bin/go" <<'MOCK'
#!/usr/bin/env bash
set -eu
[[ $1 == build && $2 == -o && $4 == ./cmd/feishu-pair ]]
cp -- "$FAKE_PAIR" "$3"
chmod +x "$3"
MOCK
cat > "$tmp/bin/qrencode" <<'MOCK'
#!/usr/bin/env bash
exit 99
MOCK
export FAKE_PAIR="$tmp/fake-pair"
cat > "$FAKE_PAIR" <<'MOCK'
#!/usr/bin/env bash
set -eu
case "$1" in
    -dir)
        [[ ! -e $2 ]]
        printf 'new\n' >> "$CALLS"
        mkdir "$2"
        printf 'fake-secret\n' > "$2/app-profile.json"
        printf 'fake-code\n' > "$2/bind-code"
        ;;
    -bind)
        printf 'bind\n' >> "$CALLS"
        [[ $2 == -dir && -f $3/bind-code ]]
        [[ ${FAIL_BIND:-0} == 0 ]] || exit 1
        touch "$3/dm-binding.json"
        ;;
    *) exit 99 ;;
esac
MOCK
chmod +x "$tmp/bin/"*
printf '1\n\n\n' | bash "$root/scripts/feishu-pair.sh" > "$tmp/log" 2>&1
[[ $(cat "$CALLS") == $'new\nbind' ]]
! grep -Eq 'fake-secret|fake-code' "$tmp/log"
find "$XDG_STATE_HOME" -name dm-binding.json | grep -q .
: > "$CALLS"
mkdir "$tmp/existing session"
touch "$tmp/existing session/app-profile.json" "$tmp/existing session/bind-code"
if printf '2\n%s\n\n' "$tmp/existing session" | FAIL_BIND=1 bash "$root/scripts/feishu-pair.sh" > "$tmp/log" 2>&1; then exit 1; fi
[[ $(cat "$CALLS") == bind && ! -e "$tmp/existing session/dm-binding.json" ]]
: > "$CALLS"
printf '2\n%s\n\n' "$tmp/existing session" | bash "$root/scripts/feishu-pair.sh" > "$tmp/log" 2>&1
[[ $(cat "$CALLS") == bind && -f "$tmp/existing session/dm-binding.json" ]]
: > "$CALLS"
printf '3\n' | bash "$root/scripts/feishu-pair.sh" >/dev/null
[[ ! -s "$CALLS" ]]
printf 'Wizard smoke passed: create, failed bind, resume, quit\n'
