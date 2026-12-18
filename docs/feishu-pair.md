# 飞书测试机器人扫码接入

需要 `qrencode` 和 Go。命令只创建新测试应用，不修改已有应用：

```sh
go build -o ./feishu-pair ./cmd/feishu-pair
./feishu-pair -dir "$HOME/.local/share/hh-feishu-test/new-session"
```

父目录需要已存在，最后一段必须是新目录。扫码进程等待本次授权；必须使用自己的手机飞书核对并确认。扫描 `feishu-pair.png` 前核对过期时间 `expires-at`；二维码只给预期扫码人。App Secret 只保存在该机的 0600 文件 `app-profile.json`，不打印、不传回聊天。

应用在飞书允许使用后，另开终端用相同目录执行 `./feishu-pair -bind -dir <会话目录>`。本机查看 `bind-code` 并在刚创建应用的私聊发送 `/bind <码>`；仅官方 SDK 收到的该应用及扫码者本人的私聊可消耗该码，限时十分钟，绑定后不可复用。同目录产生 `dm-binding.json`，只记录租户、扫码者和本次私聊，绑定不会加群或建工单。

如果飞书页面未发布应用，或未启用长连接的事件/卡片回调，需要应用管理权限的一方在飞书开放平台确认。测试仅用独立应用和虚拟数据；不把正式群接入测试应用。
