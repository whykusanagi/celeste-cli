# Provider capabilities in 2.1

Celeste supports 9 chat providers. This table describes the integration in
the CLI. Actual availability depends on the active endpoint, account and model.
Check `/limits` for the selected model or use `/limits refresh` to query
the provider again. A model ID alone cannot establish a response limit.

| Provider | Fn Calling | What to check |
| --- | --- | --- |
| Sakana | Supported | Fugu is the default. The official Fugu endpoint has an image fallback when the catalog omits that field. An explicit rejection takes precedence. |
| Grok/xAI | Supported | Model context and language-model metadata can come from separate listings. Collections require separate configuration. |
| OpenAI | Model-dependent | Check the source of each limit. In 2.1.1, [Astra defaults](LLM_PROVIDERS.md#gpt-6-astra) fill missing fields on the OpenAI endpoint. Responses compaction requires an eligible model and opt-in. |
| Anthropic | Supported | Model metadata can include input and output limits. Native compaction is opt-in. |
| Gemini | Supported | Inspect input and output limits separately. |
| Venice | Per model | Look up the exact model ID for tools, images and response limits. A different DeepSeek variant can have different capabilities. |
| Vertex AI | Supported | Check the deployed model and region. The default `gemini-2.0-flash` remains unverified. |
| OpenRouter | Model-dependent | Check the selected model and route restrictions. |
| Local | Server-dependent | Select the loaded chat model. Supported local servers can report a window independently of the model list. |

## Reproduce a lookup

```sh
celeste -config venice config --limits deepseek-v4-1-flash
```

Use a configured profile and substitute its model ID. Record the source of
each limit when comparing results. Test a real turn separately to confirm
image delivery or tool execution. See [provider configuration](LLM_PROVIDERS.md)
and [the Windows validation steps](WINDOWS-2.1-TEST.md).
