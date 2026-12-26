# 工单卡片工具

[English](README.md) · 简体中文

两端通过 `internal/richtext` 标记标题和命令。飞书将这些片段作为带样式的文字节点发送到 `post` 消息中。Telegram 通过 `TelegramMessage` 按 UTF-16 计算实体偏移量，不设置 `parse_mode`。用户和模型提供的文字按原文展示。Telegram 的草稿预览使用这套渲染逻辑。飞书工单确认沿用现有交互卡片和回调格式。

`Registry` 只公开一个给模型使用的工具 `preview_card`。只接受标题和正文，严格拒绝未知或重复字段。工具返回的 `Preview` 无发送、查找或写入能力。应用层仍应先脱敏、限制内容，检查项目与会话权限。

可信宿主可调用 `Render(Feishu|Telegram|Text, preview, actions)`。输出中没有目的地。只有宿主生成不透明的动作引用后才有按钮：飞书用 `agent_card_ref`，Telegram 用前缀 `wb1:` 和同一引用（总长度不超过 64 字节）。两端的纯文字退化均不包含引用、命令或确认入口。

后续接入时，用服务端的短引用表保持操作者、会话、项目、草稿版本和动作绑定，再调用现有的核心确认机制；不要做第二套写入逻辑。可以用 `go test ./internal/agenttools` 验证渲染、降级、大小限制及工具白名单，不需要账号和网络。预览输出与真实发送应当分别审计。

实现对照：[飞书开发交互卡片](https://open.feishu.cn/document/uAjLw4CM/ukzMukzMukzM/feishu-cards/quick-start) · [Telegram Bot API](https://core.telegram.org/bots/api#inlinekeyboardbutton) · [go-telegram/bot 官方仓库示例](https://github.com/go-telegram/bot/blob/main/examples/inline_keyboard/main.go)。示例用于核对数据形状，未复制第三方代码或引入 Telegram SDK 依赖。
