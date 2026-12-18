# 可替换工作台查询接口：Workbench v1

Human Harness **作为调用方**；自建工单系统、表格后台或任意语言编写的工作台**作为查询服务**。Bot 不打开对方的页面，不要求对方使用本仓的数据库、Go 或前端。不做集中式内置面板。当前契约仅提供项目和个人工作两项只读查询，不建单、不更新状态、不让模型选地址。原网页和 `/ticket` 草稿确认流程均不变。

## 三步接入

1. 按下表实现两个固定端点。可直接运行[独立 Python 标准库模板](../examples/workbench-provider/server.py)，只需替换其中的身份映射、项目权限和工作查询。模板绑定 `127.0.0.1`，数据均为示例；正式部署需自备 HTTPS 入口、认证管理、限流与运维。
2. 在已有 Bot 配置中加入 `"workbench_provider": {"origin": "https://work.example.org", "projects": ["sample", "ops"]}`；两个标识必须同时存在于本地 `projects`。`origin` 只接受 HTTPS 根地址，调试可用数字回环 HTTP；容器内的 `127.0.0.1` 指容器本身。在 Bot 和服务分别设置专用 `WORKBENCH_PROVIDER_TOKEN`（至少 32 位、随机、无空格，生产由密钥管理器分发；Bot 也支持 `_FILE`）。不复用会话或飞书密钥；不把 token 放配置、聊天或前端。默认不配置，不对外查询。一个部署对应一个受信服务，可替换，不做动态发现。
3. 用户在与 Bot 的飞书私聊里发 `/projects` 或 `/work`，有下一页时按提示带游标继续。工作包括已完成项；只显示指派给该账号的工作。项目群仅得到私聊提示，未绑定群不响应。消息没有 `actor`、`project`、URL 或任意方法参数；带入的游标不构成授权。

## HTTP 契约

| 只读操作 | 固定路径 | `items` 元素 |
|---|---|---|
| 查询当前账号可见项目 | `POST /workbench/v1/projects` | `{"id":"sample","name":"示例项目"}` |
| 查询指派给当前账号的工作 | `POST /workbench/v1/work` | `{"id":"10","project_id":"sample","title":"核对需求","assignee":"ou_demo","status":"todo"}` |

POST 只为把身份与范围放在请求体而不是 URL；两个端点必须无副作用。每次请求头为 `Authorization: Bearer <专用令牌>`、`Content-Type: application/json`、`Accept: application/json`。请求体示例：

```json
{"subject":{"tenant":"demo-tenant","app_id":"demo-app","open_id":"ou_demo"},"project_ids":["sample","ops"],"limit":10,"cursor":""}
```

服务先验证 Bot 凭据，再按 `(tenant, app_id, open_id)` 查自己的真实用户。飞书 `open_id` 不是跨应用通用账号。以自己的实时项目权限与传入项目标识**取交集**，`work` 还需按指派人过滤，最后才分页。不要仅验证服务令牌就开放跨租户或跨项目数据。返回 `200 application/json`，例如：

```json
{"items":[{"id":"10","project_id":"sample","title":"核对需求","assignee":"ou_demo","status":"todo"}],"next_cursor":""}
```

- 无结果返回 `items: []`；`next_cursor` 为空（或省略）表示末页。每页 1–10 条；不重复项目/工作键，不返回无数据但需翻页的页。游标（若有）仅限 1–128 位 `A–Z a–z 0–9 _ -`，不应包含秘密或用作权限凭证。按稳定顺序分页，每页重新校验身份和权限。工作标识只在项目内唯一，可能含点号，不能直接用作游标。模板用项目标识和工作标识共同确定记录，返回不透明游标；切换查询、访问范围变化或上一页末项消失时，旧游标返回 400。重新发送不带游标的原命令，从第一页开始。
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
