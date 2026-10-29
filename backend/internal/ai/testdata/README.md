Streaming fixtures for the provider adapters.

- `anthropic_tool.sse`: copied from Anthropic's streaming documentation (the "Streaming request with tool use" example), with the
  documented `message_start` usage.
- `openai_tool.sse` and `gemini_tool.sse`: written from the providers' published chunk formats. OpenAI's reference page refused
  automated access and Google's streaming reference is being replaced by a newer API, so these two are NOT copied verbatim from a
  live page. Before relying on either provider in production, run "Test connection" with a real key and read one answer.
