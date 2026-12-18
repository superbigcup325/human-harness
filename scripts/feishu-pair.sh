#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf '%s\n' 'Usage: bash scripts/feishu-pair.sh' 'Create a Feishu test bot or resume DM pairing. Does not grant permissions, join groups, or start the service.'
    exit 0
fi
if [[ $# != 0 ]]; then
    printf '%s\n' 'No positional arguments are accepted. Use --help for usage.' >&2
    exit 2
fi

printf '%s\n' 'Human Harness: Feishu test bot setup' '1) Create a test bot by scanning a QR code' '2) Resume DM pairing' '3) Exit'
printf 'Choose [1/2/3]: '
IFS= read -r mode || exit 0
case "$mode" in
    1)
        command -v qrencode >/dev/null || { printf '%s\n' 'Install qrencode and try again.' >&2; exit 1; }
        state="${XDG_STATE_HOME:-$HOME/.local/state}/human-harness/feishu-pair"
        [[ $state == /* ]] || { printf '%s\n' 'XDG_STATE_HOME must be an absolute path.' >&2; exit 1; }
        ;;
    2)
        printf 'Enter the absolute session path shown earlier (without quotes): '
        IFS= read -r dir || exit 0
        [[ $dir == /* && -f $dir/app-profile.json ]] || { printf '%s\n' 'No registered session found. No new app was created.' >&2; exit 1; }
        if [[ -f $dir/dm-binding.json ]]; then
            printf '%s\n' 'This session is already paired. Nothing was changed.'
            exit 0
        fi
        [[ -f $dir/bind-code ]] || { printf '%s\n' 'No pairing code was found for this session.' >&2; exit 1; }
        ;;
    3) exit 0 ;;
    *) printf '%s\n' 'Choose 1, 2, or 3.' >&2; exit 2 ;;
esac

command -v go >/dev/null || { printf '%s\n' 'Install the Go version required by go.mod and try again.' >&2; exit 1; }
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
pair="$tmp/feishu-pair"
(cd -- "$root" && go build -o "$pair" ./cmd/feishu-pair)

if [[ $mode == 1 ]]; then
    printf 'Bot name [Human Harness Test Bot]: '
    IFS= read -r name || exit 0
    mkdir -p -- "$state"
    dir="$(mktemp -d "$state/session.XXXXXXXX")/pairing"
    printf '\nSession directory: %s\nScan with Feishu on your phone and review the app before confirming.\nQR image: %s/feishu-pair.png (available after QR_READY)\n' "$dir" "$dir"
    qr=()
    if [[ -t 1 && ${TERM:-dumb} != dumb ]]; then qr=(-terminal-qr); fi
    "$pair" -dir "$dir" -name "${name:-Human Harness Test Bot}" "${qr[@]}"
    printf '\nTest app created. DM pairing is still pending.\n'
fi

printf '%s\n' 'Make sure the app is accessible in Feishu and long-connection message events are enabled.' 'If the app is not accessible, check its publish status and availability in the Feishu Developer Console.'
printf 'Press Enter when the bot is available, or enter q to exit: '
IFS= read -r ready || exit 0
if [[ $ready == q ]]; then
    printf 'Choose 2 to resume before the code expires. Session: %s\n' "$dir"
    exit 0
fi
if [[ -t 1 && -f $dir/bind-code && ! -L $dir/bind-code ]]; then
    IFS= read -r code < "$dir/bind-code"
    if [[ $code =~ ^[0-9A-F]{24}$ ]]; then
        printf 'From the account that scanned the QR code, DM the bot: /bind %s\n' "$code"
    fi
    unset code
else
    printf 'From the account that scanned the QR code, DM the bot /bind <code>. The one-time code is in %s/bind-code.\n' "$dir"
fi
if ! "$pair" -bind -dir "$dir"; then
    printf 'Pairing did not complete. Choose 2 to retry within the 10-minute code window. This will not create a new app. Session: %s\n' "$dir" >&2
    exit 1
fi
[[ -f $dir/dm-binding.json ]] || { printf '%s\n' 'Pairing could not be confirmed: the DM binding record is missing.' >&2; exit 1; }
printf '\nDM pairing complete. Configure a test project, start the service, then send /help in a DM.\nGroup use requires separate permissions, group membership, and a project binding. See docs/feishu-pair.md.\n'
