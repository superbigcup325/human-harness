# Telegram 私聊

[English](telegram.md) · [概览](../README.zh-CN.md)

Telegram 默认关闭。适配器使用 [Bot API 长轮询](https://core.telegram.org/bots/api#getupdates)，只需出站 HTTPS。每个令牌只运行一个轮询实例，使用前确保没有启用 webhook。

1. 用 @BotFather 创建机器人。通过进程环境变量 `TELEGRAM_BOT_TOKEN` 提供令牌，或用 `TELEGRAM_BOT_TOKEN_FILE` 指向可读的密钥文件。令牌不要写入 JSON 或提交到仓库。
2. 单独运行时，将下方配置保存为 `config.json`，在仓库根目录执行 `go run ./cmd/workbench`。无需飞书凭据、模型或网页服务。使用 Compose 时将 `database` 设为 `/data/workbench.db`，通过私有环境文件提供令牌。
3. 私聊发送 `/start` 查看成员 ID。管理员独立核实身份后，将形如 `telegram:123456789` 的 ID 加到项目的 `members` 或 `leads` 数组，重启生效。用户名和飞书群成员身份均不授予 Telegram 权限。

```json
{
  "telegram": {"enable_bot": true},
  "projects": [
    {"id": "demo", "name": "Demo", "membership": "list", "members": []}
  ]
}
```

已有飞书部署可在原配置中加入同样的顶层 `telegram` 设置和成员 ID。两个入口共享本地工单库。飞书私聊隔离测试模式不能与 Telegram 同时启用。

## 私聊示例

```text
/projects
/list demo
/new demo 导出失败 | 点击导出没有反应 | P2 | 2027-01-31 | 可下载 CSV
/append demo 123 安卓端 | 安卓端也能复现 | 真机验证
```

命令和项目 ID 后用空格，字段之间用 `|`。优先级可填 P0 至 P3，无截止日期填 `不限`。将 123 换成未完成的工单号。核对预览并点击按钮才会提交。追加只新增记录，保留原优先级和截止日期。需要修改时重新发命令生成预览，旧预览在确认或失效前仍可操作。

`/projects` 最多列出 40 个有权限的项目 ID，`/list` 显示最新 10 条本地工单。暂不处理群聊、媒体、模型路由或外部工作台查询。如果没收到回执，可再次点击同一个按钮获取工单号，不会重复写入。
