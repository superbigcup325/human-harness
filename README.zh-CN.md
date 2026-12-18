# Human Harness：团队工单工作台

[English](README.md) · 简体中文

团队可以通过飞书 Bot 草拟工单，也可以登录网页手动建单。两条路共用同一套项目权限、查重、确认和审计。源码公开，非商业使用按许可条款，见 [PolyForm Noncommercial 1.0.0](LICENSE)。

## 使用场景

在项目群真 @ 一下 Bot，就能直接问「刚才定了什么？」或说「把安卓导出那个问题记一下」。含糊时 Bot 会先发选择卡。斜杠命令仍可用，见[意图工作流](docs/intent-workflow.md)。

- **讨论 Bug 时顺手记单。** 在项目群发 `@Bot /ticket Android 上点导出没反应`，在草稿补上复现步骤和验收标准。有相似的未完成工单时，可以确认追加，不必另开一单。
- **把方案讨论变成待办。** 启用按需读历史后，在原话题发 `@Bot /summary`。先核对已定和待定，再从行动项挑一条转草稿、补齐字段、确认建单。
- **站会前看自己手里的活。** 私聊发 `/work` 看分配给自己的任务，发 `/projects` 看可见项目。两条命令都查询已接入的外部工作台，不会把个人结果发到群里。
- **群里没 Bot，或项目不接模型。** 打开网页工作台，选项目并手动建单；权限和审计规则一样。

命令写法和使用条件见[飞书 Bot 指令速查](docs/commands.zh-CN.md)。

## 首版怎么用

- Bot 默认只处理项目群中 @Bot、`/ticket 内容`、指定表情，以及私聊。在项目配置里设置 `listen_all: true` 才识别未提及 Bot 的普通群消息，并需相应的飞书权限。未加入且未绑定的群不会被取作项目上下文。表情只接受用户自己的原始消息；群里没有 Bot，不影响网页手动建单。
- 指定项目可在私聊发 `/ticket 项目标识 内容`。有多个项目时，Bot 会列出可用标识。补充时请回复自己原来的消息；也可打开草稿链接编辑。
- 缺优先级或日期时会追问：优先级为 P0–P3，日期填 YYYY-MM-DD 或主动填「不限」。描述和可核验的验收标准也要齐全。
- 先看草稿，再确认新建或追加。改过草稿后旧卡片不能确认新内容；重复提交同一确认只返回同一个工单编号。查重只看同项目未完成工单，用本地字符二元组相似度提示三条候选；它不替人判断，更不会自动追加。
- 项目可选独立名单（`membership: "list"`）或群成员模式（`"chat"`）。群成员模式实时检查飞书成员身份，退群后失去从群取得的权限；单独授权的成员或负责人仍保留权限。飞书登录通过不等于有项目权限。
- 负责人能改派和修改优先级；负责人及被指派人可改状态。三种状态：待处理、进行中、完成。人选按飞书 Open ID 指定。
- `no_external_model: true` 的项目不调用外部模型，可在网页手动处理。其他项目发送给模型的内容先脱敏；模型只提取草稿，不访问数据库、不决定权限。默认规则覆盖邮箱、常见手机号和密钥格式；自定义规则放在配置里，不应该把脱敏视为不会漏检的保证。

## 飞书讨论总结和可靠收件

绑定项目群启用 `summary_history: true` 后，项目成员可用 `@Bot /summary` 按需总结当前话题或本群近期消息。命令后带正文时仍只总结粘贴内容。行动项可以转草稿，人工确认后才会创建或追加工单。Bot 不在后台收集聊天记录；按需读取需单独授予飞书权限。持久收件模式本身不要求该权限，也不处理表情触发。见[使用和恢复说明](docs/feishu-discussion-inbox.md)。

## 连接其他工作台（可选）

在飞书私聊用 `/projects` 查项目、`/work` 查指派给自己的工作。Bot 调用运营方配置的工作台，不要求该工作台使用本仓的 UI 或数据库。见 [只读接口契约与接入步骤](docs/workbench-v1.md) 和 [可独立运行的服务端模板](examples/workbench-provider/server.py)。

## 本地启动

1. 复制 `config.example.json` 为 `config.json`，配置项目、租户、飞书应用及真实 HTTPS `public_url`。网页登录与 Bot 使用同一飞书应用。飞书网页应用的回调地址设为 `https://你的域名/oauth/callback`，域名前接 HTTPS 反代，转发到本机 8080。
2. 复制 `.env.example` 为 `.env`。注入 `FEISHU_APP_SECRET` 和至少 32 字符的随机 `WORKBENCH_SESSION_KEY`，按需注入 `ANTHROPIC_API_KEY` 并填写 Claude 模型，或使用[OpenAI 兼容 Chat Completions API](docs/model-api.md)。进程也支持相同名称加 `_FILE` 读取密钥文件。不要将真配置或密钥提交。
3. 如需要 Bot，在飞书开放平台开启机器人及长连接订阅。启用接收消息、接收表情添加、卡片回调；按使用方式开放发送消息、读取指定消息、查询群成员权限。首版不要求开启所有群消息权限；只有计划使用全群开关时才打开相应权限。将应用发布到测试租户，把 Bot 加到明确绑定的项目群。
4. `docker compose up --build -d`；`curl -f http://127.0.0.1:8080/healthz` 检查 SQLite 可访问。数据默认放 Compose 卷。没绑域名和真实飞书应用时，只能测试本地逻辑，不能宣称飞书验收通过。见[验收说明](docs/acceptance.md)。

本地 Go（1.25+）和 Python 3（用于外部工作台协议模板测试）可以运行 `go test ./...`，不需要生产账号。上线前至少在测试租户覆盖登录、群 @、私聊、表情、重复点击、跨项目访问、退群撤权和重启后的持久化。

## 架构与参考

- `internal/core`：工单、草稿、项目权限、查重、事务与审计。MVP 使用 SQLite，项目名单和群绑定从配置加载；不要把多实例共享 SQLite 当作已支持。
- `internal/feishu`：飞书长连接、API、身份登录适配。依据[飞书官方长连接](https://open.feishu.cn/document/ukTMukTMukTM/uYDNxYjL2QTM24iN0EjN/event-subscription-configure-)与[第三方网页登录](https://open.feishu.cn/document/ukTMukTMukTM/uETOwYjLxkDM24SM5AjN?lang=zh-CN)，复用[官方 Go SDK](https://github.com/larksuite/oapi-sdk-go)。
- `internal/intake`：Bot 触发策略与确认卡片。Claude 适配参考 [官方 structured outputs](https://platform.claude.com/docs/en/build-with-claude/structured-outputs)，换模型实现需遵守同一草稿接口。模型不参与授权。
- `internal/web`：提供 JSON API，前端用 React + TypeScript，支持台账、看板、值班台三种布局；服务端页面作为回退。工单字段和项目界面的组织参考[开源项目 Plane](https://github.com/makeplane/plane)，没有复制其代码。
- PostgreSQL / Telegram、自动派单、催办、群内管理权限、用户对话保留策略、独立角色管理页不在此首版。项目和权限配置的变更需由管理员通过受版本控制的部署配置管理。工单变更写入应用审计表，普通成员没有修改入口。

第三方依赖各自沿用上游许可证。商业授权不随本仓许可证授予。
