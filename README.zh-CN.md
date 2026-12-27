# Human Harness

[English](README.md) · 简体中文

把飞书里的项目讨论变成团队能跟进的工单。可以只跑 Bot，也可以按需打开内置网页工作台，或者接入各项目已经在用的工作台。

[Telegram 私聊](docs/telegram.zh-CN.md)也支持查询本地工单、预览和按钮确认。可单独运行，也可和飞书同时运行。

两端都读取富文本正文，忽略输入样式。飞书会读取富文本消息的标题、段落和链接显示文字，跳过附件和隐藏的链接地址。两端的帮助会加粗命令。飞书工作台查询结果、Telegram 工单列表和草稿预览会加粗标题。

飞书可按需开启[项目记忆](docs/commands.zh-CN.md#项目记忆飞书默认关闭)。负责人可以确认群内决定、发布共享知识、维护清单和数据快照。

## 在飞书里试试

**项目群里**用飞书的提及列表选中 Bot：

| 你发什么 | Bot 会怎么做 |
| --- | --- |
| `@Bot 刚才定了什么？还有哪些没定？` | 有话题就总结当前话题，否则只看本群近期消息。需要项目开启历史总结、飞书授予读历史权限。 |
| `@Bot 把安卓导出的问题记一下：点导出没反应。` | 给本群绑定的项目起草工单。你补齐缺项，再确认新建或追加到已有工单。 |
| `@Bot 帮忙跟一下这个。` | 意图不明确就给「整理讨论」「起草工单」两个选项，不替你猜。 |

也可以先总结，再点一条行动转为草稿。**总结和草稿都不会直接建单，要由你核对并确认。**

**私聊不用 @。** 直接问「安卓项目有哪些任务分给我？」或发 `/work android`；用 `/projects` 看可访问的项目。有多个候选时，Bot 会让你选。个人查询结果只回私聊，私聊不读取群历史。

自然语言需要配置模型；斜杠命令也能用。见[指令速查](docs/commands.zh-CN.md)和[意图工作流](docs/intent-workflow.zh-CN.md)。

## 默认只启动 Bot

第一次创建飞书测试应用，可运行 `bash scripts/feishu-pair.sh`，按[向导扫码和绑定私聊](docs/feishu-pair.zh-CN.md)。已有应用可直接按下面的步骤配置。

1. 复制 `config.example.json` 为 `config.json`，复制 `.env.example` 为 `.env`。配置飞书应用、租户、项目成员和群绑定。设置 `FEISHU_APP_SECRET` 和至少 32 字符的随机 `WORKBENCH_SESSION_KEY`。
2. 在飞书测试租户开启 Bot 和长连接事件订阅，把机器人加入已绑定项目的群，然后启动：

   ```sh
   docker compose up --build -d
   ```

内置网页工作台**默认关闭**。只跑 Bot 时不监听 HTTP，用飞书私聊或群 @ 验证，不要用 `/healthz` 判断 Bot 是否在线。见[验收说明](docs/acceptance.zh-CN.md)。

## 工作台怎么选

**内置网页工作台。** 设置 `"web": {"enabled": true}` 和 HTTPS `public_url`，在飞书登记它的 `/oauth/callback`，再运行：

```sh
docker compose -f compose.yaml -f compose.web.yaml up --build -d
curl -fsS http://127.0.0.1:8080/healthz
```

已经在用网页的部署升级时也要显式开启，原数据卷不变。

**外部工作台。** 一只 Bot 可以给不同项目绑定不同后端。给项目配置描述和工作台 ID；每家工作台各自配置地址、凭据引用，可选 `path_prefix` 和 `paths`。例如前缀为 `/api/v2`、工作查询路径为 `/issues/assigned`，就调用 `POST /api/v2/issues/assigned`，请求和响应格式不变。

外部接口**只读**，一次查询只发给选中的工作台，不会群发给所有后端。确认后的工单仍写入 Human Harness，不会在外部系统建单或改状态。见[接口契约](docs/workbench-v1.zh-CN.md)和[两家工作台配置示例](docs/workbench-v1.multi.example.json)。

## 文档

- [飞书扫码接入](docs/feishu-pair.zh-CN.md)
- [指令速查](docs/commands.zh-CN.md)和[意图路由](docs/intent-workflow.zh-CN.md)
- [讨论总结与持久收件](docs/feishu-discussion-inbox.zh-CN.md)
- [外部工作台接口](docs/workbench-v1.zh-CN.md)和[适配 Skill（英文）](skills/workbench-provider-adapter/SKILL.md)
- [验收说明](docs/acceptance.zh-CN.md)和[仓库协作说明（英文）](AGENTS.md)

## 配置与测试

- **模型：** 可用 Claude 或 [OpenAI 兼容接口](docs/model-api.zh-CN.md)。示例项目默认禁用外部模型，只为需要的项目开启。
- **聊天历史：** 按项目[授权后按需读取](docs/feishu-discussion-inbox.zh-CN.md)，不后台收集。也可以把要总结的文字放在 `/summary` 后，不授予历史权限。
- **本机调试：** 用[本机 Bot 调试入口](docs/debug-bot.zh-CN.md)模拟消息、查看文字和卡片，并接 Mock 工作台，不用真实飞书账号。

源码按 [PolyForm Noncommercial 1.0.0](LICENSE) 许可用于非商业用途。
