# 用本地 WB2API 提取工单草稿

给配置添加 `"wb2api": {"base":"http://127.0.0.1:8788/v1","model":"deepseek-v4.1-flash"}`，并用环境变量、或 `WB2API_API_KEY_FILE` 提供现有网关令牌。配置该对象时使用 WB2API，不回退到 Claude。没配时原 Claude 配置照旧。

适配器调用同机 `/v1/chat/completions` 的 JSON 模式，不跟随重定向，不使用环境代理。回环连接不等于离线，网关可能把经过既有规则脱敏的输入转给上游；测试前先留在独立项目，用虚拟数据。设置 `no_external_model: true` 的项目不会调用模型。模型只产草稿，不代表同意建单、追加或执行任何操作。

本地 HTTP 界面不需要给外网开端口。飞书测试优先用独立应用和测试群；尚未取得真实测试租户时关闭 `feishu.enable_bot`。不要把令牌或 App Secret 放进配置 JSON、源码或群聊。
