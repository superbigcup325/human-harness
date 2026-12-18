# Optional model API configuration

English · [简体中文](model-api.zh-CN.md)

Human Harness can extract ticket fields and select excerpts for discussion summaries through Claude or an OpenAI-compatible Chat Completions endpoint. A model does not create or modify tickets on its own. Projects with `no_external_model: true` do not send text to either provider.

To select a compatible endpoint, add this optional object to your deployment configuration:

```json
{
  "openai_compatible": {
    "base": "https://models.example.invalid/v1",
    "model": "your-model-id",
    "redact": []
  }
}
```

Replace the example values with your own endpoint and model. Set `OPENAI_COMPATIBLE_API_KEY` or `OPENAI_COMPATIBLE_API_KEY_FILE` outside version control. The service calls `POST /v1/chat/completions` and requires JSON-object response mode. Use HTTPS, or a numeric loopback HTTP address for local testing. The client does not follow redirects or use an environment proxy.

Without this object, existing Claude configuration is unchanged. If neither model is configured, use the web form for manual ticket intake. A loopback address does not guarantee offline processing: a local service may forward requests to its own upstream.
