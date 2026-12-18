# Workbench v1 对接清单

[English](workbench-v1.md) · 简体中文

完整定义见[工作台协议](../../../docs/workbench-v1.zh-CN.md)、[OpenAPI](../../../docs/workbench-v1.openapi.json)和[双工作台配置](../../../docs/workbench-v1.multi.example.json)。

- 默认两条只读 JSON POST：`/workbench/v1/projects` 和 `/workbench/v1/work`。用独立 bearer token，按完整 `tenant / app_id / open_id` 查实际用户，再和传入的项目范围取交集；查工作时还要过滤指派人，最后翻页。
- 返回 `items`，末页省略 `next_cursor` 或设为空。不向 Bot 回传诊断原文或秘密。游标绑定账号、操作和项目范围，每页重检权限。
- 每个 provider 配 HTTPS `origin`、专用 `token_env`，可选 `path_prefix` 和 `paths`。项目绑定 `workbench_provider_id`，远端 ID 不同时加 `workbench_project_id`，用 `description` 区分本地项目。令牌只经环境变量或 `_FILE` 注入，不混用新旧配置。
- 对每个操作列现有与目标路径、身份和权限证据、字段或游标转换、改动落在哪一层。分别报告已通过、失败、未跑和阻塞。

示例：Alice 查询 Android 的工作。预期只返回她的 Android 任务、不请求 Ops；Mock 实测返回一条，Android 请求一次，Ops 零次。本地通过，真实租户未测。
