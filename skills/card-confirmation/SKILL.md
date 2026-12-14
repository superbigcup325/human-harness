---
name: card-confirmation
description: 在提出者确认工单前制作清晰、可降级的预览，区分纯渲染工具、已授权发送和真实确认。
---

# 卡片预览和人工确认

1. 模型可以调用纯本地 `preview_card` 校验标题和正文。这个工具不接受项目、会话、平台、按钮、token 或操作者，也不会发送消息、读取工单或改变状态。
2. 只有可信应用层可以把预览装入已授权的飞书卡片或 Telegram 消息。发送前从事件上下文或配置解析目的地，将租户、项目、会话与 allowlist 交叉检查；不要用模型输出或消息正文当目的地。不允许在新平台静默打开真实发送。
3. 确认按钮携带的只是无业务信息的短引用。由宿主服务安全随机生成并存证，至少绑定提出人、租户、项目、来源会话、草稿版本、动作、候选工单与有效期。全部字段保留在服务端，不放进回调字符串。群里别人可以看到按钮，但不能凭按钮代提出者操作。
4. 收到回调，先校验平台传来的可信操作者和消息上下文，再重新检查项目权限及草稿版本。过期、无权限、被改过的草稿只给简短提示，不执行。重复点击返回原结果。执行前检查新建和追加是不同动作；追加须同项目且目标未完成。
5. Telegram 使用 inline keyboard，不需要让机器人修改用户消息。发送时正文为纯文本；回调最大 64 字节；正式接入时应调用 `answerCallbackQuery` 收起加载提示，不能把该调用结果当业务提交成功。无卡片的渠道只展示纯文字并提示返回原草稿，无可执行命令或回调引用。
6. 飞书用现有适配器承载可信卡片；保留官方卡片交互的事件验证。不同平台的用户 ID 不天然相同，不凭昵称做跨平台身份绑定。
7. 只有可信业务服务返回成功后才回复工单编号，日志不得写令牌或完整群聊原文。

参考：[飞书官方交互卡片](https://open.feishu.cn/document/uAjLw4CM/ukzMukzMukzM/feishu-cards/quick-start) · [Telegram InlineKeyboardButton](https://core.telegram.org/bots/api#inlinekeyboardbutton) · [Telegram answerCallbackQuery](https://core.telegram.org/bots/api#answercallbackquery)
