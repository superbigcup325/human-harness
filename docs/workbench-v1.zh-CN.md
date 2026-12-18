# 可替换工作台查询接口：Workbench v1

[English](workbench-v1.md) · 简体中文

Human Harness **作为调用方**；自建工单系统、表格后台或任意语言编写的工作台**作为查询服务**。Bot 不打开对方的页面，不要求对方使用本仓的数据库、Go 或前端。不做集中式内置面板。当前契约仅提供项目和个人工作两项只读查询，不建单、不更新状态、不让模型选地址。原网页和 `/ticket` 草稿确认流程均不变。

## 多工作台接入

1. 每个服务实现下方的两个只读 POST 操作。可用[独立 Python 标准库模板](../examples/workbench-provider/server.py)起步，替换示例身份、项目权限和工作查询。模板仍使用默认协议路径并监听 `127.0.0.1`；需要自定义路径的部署可在 HTTPS 反向代理里转发到默认路径，或自行写适配器，不需要改模板。
2. 参考[双工作台配置](workbench-v1.multi.example.json)，在 Bot 配置加入按服务 ID 索引的 `workbench_providers`。在本地 `projects[]` 给需要查询的项目设置 `workbench_provider_id`，用可选的 `workbench_project_id` 指定远端 ID（省略时用本地 ID），可用 `description` 提供项目简介。项目权限仍按本地项目配置判断。
3. 为每家服务单独配置专用随机令牌（至少 32 个字符，无空格）。`token_env` 是环境变量**名称**，须符合 `WORKBENCH_PROVIDER_*_TOKEN`；Bot 从该变量或其对应的 `_FILE` 变量读取令牌。不把令牌写进 JSON，也不复用飞书或会话密钥。远端服务配置相匹配的令牌；若用 Python 模板，由模板自己的进程通过其 `WORKBENCH_PROVIDER_TOKEN` 读取。没有配置工作台时，不发出工作台请求。

| 配置示例中的本地项目 | 服务 | 向服务发送的项目 ID | 项目 / 工作最终路径 |
|---|---|---|---|
| `ops` | `ops-desk` | `operations` | `/workbench/v1/projects` / `/workbench/v1/work` |
| `research` | `lab-desk` | `research` | `/gateway/catalog/projects` / `/gateway/tasks/assigned` |

`origin` 为 HTTPS 根地址；开发可用数字回环 HTTP（容器中的回环指容器自身）。可选 `path_prefix` 拼在完整操作路径前面；`paths.projects`、`paths.work` 分别覆盖整个默认操作路径，不是别名列表，也不会自动扫描其它端点。非空路径由以 `/` 开头的一个或多个非空 ASCII 段组成，段内允许字母、数字和 `._~-`。拒绝 `//`、末尾斜杠、绝对 URL、单独的 `.` / `..` 段、百分号编码、反斜杠、查询串、片段和相同的两个端点。

### 飞书私聊查询

- `/projects` 仅列有本地权限且已绑定工作台的项目（本地 ID、名称、简介），不调用远端。用 `/projects PROJECT_ID [CURSOR]` 查询该项目在远端的可见记录。
- `/work [PROJECT_ID] [CURSOR]` 查询一个项目指派给当前账号的工作，包括已完成项。只有一个可访问候选时可以省略 ID；有多个候选且未指定项目，或指定项不明确时，Bot 请用户选明项目，不并发查多个服务，也不透露未授权项目。翻页按 Bot 提示回传原操作的项目和游标。
- 私聊自然语言查询只可按明确的本地名称或 ID 从已授权项目中选一个。自然语言未匹配到项目时，返回可见选项，不会把拼错或未绑定的项目当作唯一工作台；只有裸命令 `/work` 会自动取唯一候选。地址和凭据不交给模型。项目群不查询个人工作；建单仍走本地草稿和确认，不向工作台写入。

### 旧配置保持兼容

继续使用 `"workbench_provider":{"origin":"https://work.example.invalid","projects":["sample","ops"]}` 时，不需要为项目添加绑定，也不改变命令。两个 ID 都必须存在于本地 `projects` 中；旧模式用单独的 `WORKBENCH_PROVIDER_TOKEN`（或 `WORKBENCH_PROVIDER_TOKEN_FILE`）和原项目白名单。私聊仍用 `/projects [CURSOR]` / `/work [CURSOR]` 查询原来的授权范围。新旧模式不要混配。

## HTTP 契约

| 只读操作 | 默认路径 | `items` 元素 |
|---|---|---|
| 查询当前账号可见项目 | `POST /workbench/v1/projects` | `{"id":"sample","name":"示例项目"}` |
| 查询指派给当前账号的工作 | `POST /workbench/v1/work` | `{"id":"10","project_id":"sample","title":"核对需求","assignee":"ou_demo","status":"todo"}` |

POST 只为把身份与范围放在请求体而不是 URL；两个端点必须无副作用。每次请求头为 `Authorization: Bearer <专用令牌>`、`Content-Type: application/json`、`Accept: application/json`。请求体示例：

```json
{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["sample","ops"],"limit":10,"cursor":""}
```

上例为旧模式的请求；多工作台模式只发送选中项目映射后的一个远端 ID。服务先验证 Bot 凭据，再按 `(tenant, app_id, open_id)` 查自己的真实用户。飞书 `open_id` 不是跨应用通用账号。以自己的实时项目权限与传入项目标识**取交集**，`work` 还需按指派人过滤，最后才分页。不要仅验证服务令牌就开放跨租户或跨项目数据。返回 `200 application/json`，例如：

```json
{"items":[{"id":"10","project_id":"sample","title":"核对需求","assignee":"ou_demo","status":"todo"}],"next_cursor":""}
```

- 无结果返回 `items: []`；`next_cursor` 为空（或省略）表示末页。每页 1–10 条；不重复项目/工作键，不返回无数据但需翻页的页。游标（若有）仅限 1–128 位 `A–Z a–z 0–9 _ -`，不应包含秘密或用作权限凭证。按稳定顺序分页，游标绑定账号、操作和项目范围；每页重新校验身份和权限。工作标识只在项目内唯一，可能含点号，不能直接用作游标。模板用项目标识和工作标识共同确定记录，返回不透明游标；切换查询、访问范围变化或上一页末项消失时，旧游标返回 400。重新发送不带游标的原命令，从第一页开始。
- 项目标识为 1–48 位 `A–Z a–z 0–9 _ -`；工作标识为 1–80 位，另允许 `.`。名称和标题为 1–160 字的单行纯文本；状态为 `todo` / `in_progress` / `done`。不要附加可执行动作、链接按钮或发送目标。响应最多 64 KiB，请求最多 32 KiB。
- 输入错误 400，令牌错误 401，未知身份／无权调用 403，限流 429，暂时不可用 503。Bot 不跟随重定向、不回显响应原文、不回退到模型或工单写入。任一条目越界、格式不符或超时（5 秒），整页拒绝。不把 Provider 凭据交给用户。
- 对接排错：401 检查部署两端的专用凭据；403 核对账号映射和项目授权；429 或 5xx/连接失败时稍后重试。404/重定向、错误的内容类型或不符合 v1 的数据，应检查配置的根地址和协议实现。不要把错误响应的原文发回聊天。
- 传给此服务的只有查询主体、已授权的项目标识、页大小与游标，不含聊天正文、消息／群 ID、草稿、飞书 token。接入清单需由部署者明确配置；它与是否启用外部语言模型是两件事。Bot 和 Provider 的授权同时生效。v1 为封闭字段集合；不兼容变更引入新路径版本，而非改变现有字段含义。

## 不用飞书验证模板

```sh
# 同一 shell 中生成临时凭据；不要在聊天中粘贴其内容。
export WORKBENCH_PROVIDER_TOKEN="$(python3 -c 'import secrets; print(secrets.token_urlsafe(32))')"
python3 examples/workbench-provider/server.py --port 8091 &
pid=$!
printf 'Authorization: Bearer %s\n' "$WORKBENCH_PROVIDER_TOKEN" | \
  curl --retry 4 --retry-connrefused --retry-delay 1 --fail-with-body -sS http://127.0.0.1:8091/workbench/v1/work \
  -H @- -H 'Content-Type: application/json' \
  --data '{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["sample","ops"],"limit":1,"cursor":""}'
kill "$pid"
```

这里应只返回一条自己的工作和下一页游标。参考代码中的 `demo-*` 不是实际账号；真正接入需配置本地项目与真实身份映射。`go test ./internal/workbenchapi ./internal/intake` 包含真实回环 HTTP 与查询边界测试；不接生产租户。机器可读契约见 [workbench-v1.openapi.json](workbench-v1.openapi.json)。

要同时联调 Bot 命令、项目路由和两家模拟工作台，不用申请飞书权限，见[本机 Bot 调试入口](debug-bot.zh-CN.md)。
