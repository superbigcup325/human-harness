# 从飞书讨论到工单

[English](feishu-discussion-inbox.md) · 简体中文

日常命令见[飞书 Bot 指令速查](commands.zh-CN.md)。

在已经绑定项目的群里真正提及 Bot，直接发 `@Bot /summary` 或 `@Bot 总结刚才的讨论`。项目启用了 `summary_history: true` 才会读取：

- 话题内：只查当前话题，回复也留在话题里。
- 普通群聊：只查触发前半小时内的本群消息，不读其他话题或群。
- 每次最多请求 30 条，不翻页、不下载附件。过滤机器人消息、撤回、跨租户和触发之后的消息。只保存筛出的摘录与来源标识，不保存聊天全文。不后台监听。
- 依照[飞书历史消息 API](https://open.feishu.cn/document/uAjLw4CM/ukTMukTMukTM/reference/im-v1/message/list)，需要应用具备群历史权限 `im:message.group_msg`，并具备 API 要求的基础消息读取权限；只有接收 @ 的权限不够。未配置或未授权时明确提示，不改读其他范围。启用前确认群成员知情，并按项目决定是否允许把脱敏后摘录交给外部分类模型；`no_external_model` 仍然禁用外部模型。

也可以粘贴这次明确要总结的内容：

```text
@Bot /summary 已定：保留旧通知入口。
待确认：谁负责验收？
行动项：补一次 Android 回归。
```

贴了正文时，Bot 只归纳本次提交的文字，不自动补读群历史。两种方式都列出已定、待定、行动项。`no_external_model` 项目只本地解析显式分类；未启用外部模型时也可以用上面的写法。

点行动项的「生成草稿」只会建立草稿。可在草稿页补充字段，或由草稿发起人在同一群内发 `@Bot /summary fill 草稿ID 补充内容`。优先级、日期和验收标准仍按现有流程检查，只有确认卡通过才能新建或追加工单。工单审计保留总结标识，授权成员在原群使用 `@Bot /summary show 总结ID` 查回来源。

## 可选：飞书事件持久收件

为启用 Bot 的实例配置独立可写的数据文件，例如在现有 `feishu` 对象下加 `"inbox_path": "/data/feishu-inbox.db"`。注入部署独享的 32 字节随机密钥，以 64 位十六进制通过 `FEISHU_INBOX_KEY` 或 `FEISHU_INBOX_KEY_FILE` 提供。请勿复用会话密钥，不要提交真实配置或密钥。目录应只对运行账号可写。留空沿用旧模式。

启用后，只有明确授权的消息才落库；普通群聊不归档。正文在存储前脱敏并加密，不需要新增读历史权限。此模式下不处理表情触发，确认卡仍同步。回执成功仅表示本实例已持久接收，并不表示飞书保证重投未接收事件，也不表示工单已经创建。

在同一个部署的配置和密钥环境下，本地运维可以运行：

```sh
workbench inbox list
workbench inbox replay EVENT_ID
workbench inbox resolve EVENT_ID --discard
workbench inbox resolve EVENT_ID --retry-confirmed-not-sent
```

`list` 只列失败或待核对的元数据。普通重放仅允许确认尚未进入可能产生副作用的处理。发送结果不明时先核对飞书与工单状态；无法确认则不要重试，确认未送达才用最后一条。等待核对的事件会暂缓同一会话的后续处理，其他会话不受影响。更多保留与容量约束见[收件库说明](../internal/inbox/README.zh-CN.md)。
