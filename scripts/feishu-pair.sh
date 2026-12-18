#!/usr/bin/env bash
set -euo pipefail
umask 077

if [[ ${1:-} == --help || ${1:-} == -h ]]; then
    printf '%s\n' '用法：bash scripts/feishu-pair.sh' '创建飞书测试 Bot，或继续尚未完成的私聊绑定。不会自动授权、加群或启动服务。'
    exit 0
fi
if [[ $# != 0 ]]; then
    printf '%s\n' '不接受位置参数。使用 --help 查看用法。' >&2
    exit 2
fi

printf '%s\n' 'Human Harness · 飞书测试 Bot 接入' '1) 扫码创建新测试 Bot' '2) 继续已有会话的私聊绑定' '3) 退出'
printf '请选择 [1/2/3]：'
IFS= read -r mode || exit 0
case "$mode" in
    1)
        command -v qrencode >/dev/null || { printf '%s\n' '缺少 qrencode，请安装后重试。' >&2; exit 1; }
        state="${XDG_STATE_HOME:-$HOME/.local/state}/human-harness/feishu-pair"
        [[ $state == /* ]] || { printf '%s\n' 'XDG_STATE_HOME 必须是绝对路径。' >&2; exit 1; }
        ;;
    2)
        printf '输入先前显示的会话绝对路径（不加引号）：'
        IFS= read -r dir || exit 0
        [[ $dir == /* && -f $dir/app-profile.json ]] || { printf '%s\n' '未找到已扫码注册的会话。没有创建任何新应用。' >&2; exit 1; }
        if [[ -f $dir/dm-binding.json ]]; then
            printf '%s\n' '这次会话已完成私聊绑定，不会重复绑定。'
            exit 0
        fi
        [[ -f $dir/bind-code ]] || { printf '%s\n' '此会话没有可用的绑定码。' >&2; exit 1; }
        ;;
    3) exit 0 ;;
    *) printf '%s\n' '请选择 1、2 或 3。' >&2; exit 2 ;;
esac

command -v go >/dev/null || { printf '%s\n' '缺少 Go，请安装项目 go.mod 要求的工具链后重试。' >&2; exit 1; }
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)
tmp=$(mktemp -d)
trap 'rm -rf -- "$tmp"' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM
pair="$tmp/feishu-pair"
(cd -- "$root" && go build -o "$pair" ./cmd/feishu-pair)

if [[ $mode == 1 ]]; then
    printf 'Bot 名称 [Human Harness 联调 Bot]：'
    IFS= read -r name || exit 0
    mkdir -p -- "$state"
    dir="$(mktemp -d "$state/session.XXXXXXXX")/pairing"
    printf '\n会话目录：%s\n请在手机飞书中扫码，核对后确认创建。\n二维码图片：%s/feishu-pair.png（出现 QR_READY 后可打开）\n' "$dir" "$dir"
    qr=()
    if [[ -t 1 && ${TERM:-dumb} != dumb ]]; then qr=(-terminal-qr); fi
    "$pair" -dir "$dir" -name "${name:-Human Harness 联调 Bot}" "${qr[@]}"
    printf '\n扫码创建成功，还没有绑定私聊。\n'
fi

printf '%s\n' '确认应用可在飞书打开，并已开启长连接的接收消息事件。' '若还不能打开，可先去飞书开放平台检查应用是否已发布、你是否在可用范围内。'
printf 'Bot 已可用时按回车开始绑定；输入 q 先退出：'
IFS= read -r ready || exit 0
if [[ $ready == q ]]; then
    printf '稍后选 2 继续：%s（仅在绑定码仍有效时）\n' "$dir"
    exit 0
fi
if [[ -t 1 && -f $dir/bind-code && ! -L $dir/bind-code ]]; then
    IFS= read -r code < "$dir/bind-code"
    if [[ $code =~ ^[0-9A-F]{24}$ ]]; then
        printf '用扫码的账号，在 Bot 私聊中发送：/bind %s\n' "$code"
    fi
    unset code
else
    printf '用扫码的账号，在 Bot 私聊中发送 /bind <码>。一次性码见 %s/bind-code。\n' "$dir"
fi
if ! "$pair" -bind -dir "$dir"; then
    printf '未完成绑定。可用选项 2 重试（绑定码有效期为 10 分钟）；过期不会自动新建应用。会话：%s\n' "$dir" >&2
    exit 1
fi
[[ -f $dir/dm-binding.json ]] || { printf '%s\n' '未找到私聊绑定结果，不能确认绑定成功。' >&2; exit 1; }
printf '\n私聊绑定成功。下一步：配置测试项目并启动服务，再在 Bot 私聊发 /help 验收。\n群聊需另外授权、加群和绑定项目。详见 docs/feishu-pair.md。\n'
