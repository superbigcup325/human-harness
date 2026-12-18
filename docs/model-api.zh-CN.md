# 可选的模型 API 配置

[English](model-api.md) · 简体中文

可使用 Claude 或 OpenAI 兼容的 Chat Completions API 提取工单字段、为总结挑选摘录。模型不能直接写工单。项目设为 `no_external_model: true` 后不会把文本交给任一外部模型。

```json
{
  "openai_compatible": {
    "base": "https://models.example.invalid/v1",
    "model": "your-model-id",
    "redact": []
  }
}
```

替换地址和模型名，在版本库外设置 `OPENAI_COMPATIBLE_API_KEY` 或 `OPENAI_COMPATIBLE_API_KEY_FILE`。服务调用 `POST /v1/chat/completions`，要求 JSON object 响应模式。地址用 HTTPS，本机测试可用数字回环 HTTP。客户端不跟随跳转、不使用环境代理。

不配置此对象时保留原有 Claude 配置。两种都不配置时可用网页手动录入；如果网页没开启，该路径也不可用。回环地址不代表离线，本机模型服务仍可能转发上游。
