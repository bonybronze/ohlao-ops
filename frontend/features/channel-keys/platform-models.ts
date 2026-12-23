// Platform presets: Sub2API useModelWhitelist.getModelsByPlatform (39221fd8).
// These are not an account’s live upstream model list.
const presets: Record<string, readonly string[]> = {
  openai: [
    "gpt-5.2", "gpt-5.2-2025-12-11", "gpt-5.2-chat-latest", "gpt-5.2-pro", "gpt-5.2-pro-2025-12-11",
    "gpt-5.6", "gpt-5.6-sol", "gpt-5.6-terra", "gpt-5.6-luna", "gpt-6", "gpt-6-astra", "gpt-6.3-astra",
    "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-sol", "gpt-6.1-terra", "gpt-6-sol", "gpt-6-luna", "gpt-5.5",
    "gpt-5.4", "gpt-5.4-mini", "gpt-5.4-2026-03-05", "gpt-5.3-codex-spark", "codex-auto-review",
    "gpt-4o-audio-preview", "gpt-4o-realtime-preview", "gpt-image-1", "gpt-image-1.5", "gpt-image-2",
    "gpt-image-2.5-flare", "gpt-image-2.5-sunburst", "gpt-image-2.6-flare", "gpt-image-2.6-sunburst",
  ],
  claude: [
    "claude-3-5-sonnet-20241022", "claude-3-5-sonnet-20240620", "claude-3-5-haiku-20241022",
    "claude-3-7-sonnet-20250219", "claude-sonnet-4-20250514", "claude-opus-4-20250514",
    "claude-opus-4-1-20250805", "claude-sonnet-4-5-20250929", "claude-haiku-4-5-20251001",
    "claude-opus-4-5-20251101", "claude-opus-4-6", "claude-opus-4-7", "claude-opus-4-8", "claude-opus-5-5",
    "claude-opus-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-sonnet-5", "claude-sonnet-4-6",
    "claude-fable-5-2", "claude-mythos-5-2", "claude-fable-5-1", "claude-fable-5",
  ],
  gemini: [
    "gemini-3.1-flash-image", "gemini-3.1-flash-image-preview", "gemini-3.1-flash-lite-image",
    "gemini-3-pro-image", "gemini-3-pro-image-preview", "gemini-3-flash", "gemini-3-flash-preview",
    "gemini-3.1-pro-preview", "gemini-3.1-pro-preview-customtools", "gemini-3.1-flash-lite",
    "gemini-3.1-flash-lite-preview", "gemini-3.5-flash", "gemini-3.5-flash-lite", "gemini-3.6-flash",
    "gemini-3.7-flash", "gemini-3.8-flash", "gemini-4-argon", "gemini-4-carbon",
  ],
  antigravity: [
    "claude-fable-5-1", "claude-fable-5", "claude-opus-5-5-high", "claude-opus-5-5-medium",
    "claude-opus-5-5-low", "claude-sonnet-5-5-high", "claude-sonnet-5-5-medium", "claude-sonnet-5-5-low",
    "claude-opus-4-6", "claude-opus-4-6-thinking", "claude-opus-4-7", "claude-opus-4-8",
    "claude-opus-4-5-thinking", "claude-sonnet-4-6", "claude-sonnet-4-5", "claude-sonnet-4-5-thinking",
    "gemini-3.1-flash-image", "gemini-2.5-flash-image", "gemini-2.5-flash", "gemini-2.5-flash-lite",
    "gemini-2.5-flash-thinking", "gemini-2.5-pro", "gemini-3-flash", "gemini-3-pro-high",
    "gemini-3-pro-low", "gemini-3.1-pro", "gemini-3.1-pro-high", "gemini-3.1-pro-low", "gemini-pro-agent",
    "gemini-3-pro-image", "gemini-3.6-flash", "gemini-3.6-flash-low", "gemini-3.6-flash-medium",
    "gemini-3.6-flash-high", "gemini-3.6-flash-tiered", "gemini-3.7-flash", "gemini-3.7-flash-low",
    "gemini-3.7-flash-medium", "gemini-3.7-flash-high", "gemini-3.7-flash-tiered", "gemini-3.8-flash",
    "gemini-3.8-flash-low", "gemini-3.8-flash-medium", "gemini-3.8-flash-high", "gemini-3.8-flash-tiered",
    "gemini-4-carbon", "gemini-4-argon-low", "gemini-4-argon-medium", "gemini-4-argon-high",
    "gpt-oss-120b-medium", "tab_flash_lite_preview",
  ],
  zhipu: [
    "glm-4", "glm-4v", "glm-4-plus", "glm-4-0520", "glm-4-air", "glm-4-airx", "glm-4-long", "glm-4-flash",
    "glm-4v-plus", "glm-4.5", "glm-4.5-x", "glm-4.5-air", "glm-4.5-flash", "glm-4.6", "glm-4.7",
    "glm-4.7-flash", "glm-4.7-flashx", "glm-5", "glm-5-turbo", "glm-5.1", "glm-5.2", "glm-5.3",
    "glm-5.3-flash", "glm-3-turbo", "glm-4-alltools", "chatglm_turbo", "chatglm_pro", "chatglm_std",
    "chatglm_lite", "cogview-3", "cogvideo",
  ],
  qwen: [
    "qwen-turbo", "qwen-plus", "qwen-max", "qwen-max-longcontext", "qwen-long", "qwen2-72b-instruct",
    "qwen2-57b-a14b-instruct", "qwen2-7b-instruct", "qwen2.5-72b-instruct", "qwen2.5-32b-instruct",
    "qwen2.5-14b-instruct", "qwen2.5-7b-instruct", "qwen2.5-3b-instruct", "qwen2.5-1.5b-instruct",
    "qwen2.5-coder-32b-instruct", "qwen2.5-coder-14b-instruct", "qwen2.5-coder-7b-instruct",
    "qwen3-235b-a22b", "qwq-32b", "qwq-32b-preview",
  ],
  deepseek: [
    "deepseek-v4-pro", "deepseek-v4-flash", "deepseek-v4-flash-vision-exp", "deepseek-flash",
    "deepseek-coder", "deepseek-v3", "deepseek-v3-0324", "deepseek-r1", "deepseek-r1-0528",
    "deepseek-r1-distill-qwen-32b", "deepseek-r1-distill-qwen-14b", "deepseek-r1-distill-qwen-7b",
    "deepseek-r1-distill-llama-70b", "deepseek-r1-distill-llama-8b",
  ],
  mistral: [
    "mistral-small-latest", "mistral-medium-latest", "mistral-large-latest", "open-mistral-7b",
    "open-mixtral-8x7b", "open-mixtral-8x22b", "codestral-latest", "codestral-mamba", "pixtral-12b-2409",
    "pixtral-large-latest",
  ],
  meta: [
    "llama-3.3-70b-instruct", "llama-3.2-90b-vision-instruct", "llama-3.2-11b-vision-instruct",
    "llama-3.2-3b-instruct", "llama-3.2-1b-instruct", "llama-3.1-405b-instruct", "llama-3.1-70b-instruct",
    "llama-3.1-8b-instruct", "llama-3-70b-instruct", "llama-3-8b-instruct", "codellama-70b-instruct",
    "codellama-34b-instruct", "codellama-13b-instruct",
  ],
  xai: [
    "grok-4.7", "grok-4.6", "grok-4.5", "grok-4.3", "grok-build-0.1", "grok-composer-2.5-fast",
    "grok-4.20-0309-reasoning", "grok-4.20-0309-non-reasoning", "grok-4.20-multi-agent-0309",
    "grok-4.20-multi-agent", "grok-4.20-multi-agent-latest", "grok-4.3-latest", "grok-latest",
    "grok-4.6-latest", "grok-4.5-latest", "grok-build-latest", "composer-2.5", "grok-4.20-reasoning",
    "grok-4.20-non-reasoning", "grok-imagine", "grok-imagine-image-quality", "grok-imagine-image",
    "grok-imagine-image-2.0", "grok-imagine-video", "grok-imagine-video-1.5",
  ],
  cohere: [
    "command-a-03-2025", "command-r", "command-r-plus", "command-r-08-2024", "command-r-plus-08-2024",
    "c4ai-aya-23-35b", "c4ai-aya-23-8b", "command", "command-light",
  ],
  yi: [
    "yi-large", "yi-large-turbo", "yi-large-rag", "yi-medium", "yi-medium-200k", "yi-spark", "yi-vision",
    "yi-1.5-34b-chat", "yi-1.5-9b-chat", "yi-1.5-6b-chat",
  ],
  moonshot: [
    "k3.1-pro", "k3.1-pro-highspeed", "moonshot-v1-8k", "moonshot-v1-32k", "moonshot-v1-128k",
    "kimi-latest", "kimi-for-coding", "kimi-k2",
  ],
  doubao: [
    "doubao-pro-256k", "doubao-pro-128k", "doubao-pro-32k", "doubao-pro-4k", "doubao-lite-128k",
    "doubao-lite-32k", "doubao-lite-4k", "doubao-vision-pro-32k", "doubao-vision-lite-32k",
    "doubao-1.5-pro-256k", "doubao-1.5-pro-32k", "doubao-1.5-lite-32k", "doubao-1.5-pro-vision-32k",
    "doubao-1.5-thinking-pro",
  ],
  minimax: [
    "MiniMax-M3", "MiniMax-M2.7", "MiniMax-M2.7-highspeed", "MiniMax-M2.5", "MiniMax-M2.5-highspeed",
    "MiniMax-M2.1", "MiniMax-M2.1-highspeed", "MiniMax-M2", "abab6.5-chat", "abab6.5s-chat",
    "abab6.5s-chat-pro", "abab6-chat", "abab5.5-chat", "abab5.5s-chat",
  ],
  baidu: [
    "ernie-4.0-8k-latest", "ernie-4.0-8k", "ernie-4.0-turbo-8k", "ernie-3.5-8k", "ernie-3.5-128k",
    "ernie-speed-8k", "ernie-speed-128k", "ernie-speed-pro-128k", "ernie-lite-8k", "ernie-lite-pro-128k",
    "ernie-tiny-8k",
  ],
  spark: [
    "spark-desk", "spark-desk-v1.1", "spark-desk-v2.1", "spark-desk-v3.1", "spark-desk-v3.5",
    "spark-desk-v4.0", "spark-lite", "spark-pro", "spark-max", "spark-ultra",
  ],
  hunyuan: [
    "hunyuan-lite", "hunyuan-standard", "hunyuan-standard-256k", "hunyuan-pro", "hunyuan-turbo",
    "hunyuan-large", "hunyuan-vision", "hunyuan-code",
  ],
  perplexity: [
    "sonar", "sonar-pro", "sonar-reasoning", "llama-3-sonar-small-32k-online",
    "llama-3-sonar-large-32k-online", "llama-3-sonar-small-32k-chat", "llama-3-sonar-large-32k-chat",
  ],
  opencode_go: [
    "grok-4.7", "grok-4.6", "gpt-5.6-luna", "glm-5.3-flash", "glm-5.3", "glm-5.2", "glm-5.1", "kimi-k3",
    "kimi-k2.7-code", "kimi-k2.6", "longcat-2.0", "deepseek-v4-pro", "deepseek-v4-flash",
    "deepseek-v4-flash-vision-exp", "mimo-v2.5", "mimo-v2.5-pro", "minimax-m3", "minimax-m2.7",
    "minimax-m2.5", "muse-spark-1.3-contributor", "muse-spark-1.2-contributor", "qwen3.8-max",
    "qwen3.8-flash", "qwen3.7-max", "qwen3.7-plus", "qwen3.6-plus", "hy4-preview", "hy3", "omen-alpha",
  ],
  typesafe: [
    "jev-latest",
  ],
  ollama_cloud: [
    "nemotron-3-super", "glm-5.3", "gpt-oss:120b", "glm-5.3-flash", "kimi-k2.6", "kimi-k3",
    "deepseek-v4.1-flash", "minimax-m2.7", "mistral-large-3:675b", "glm-5.1", "glm-5.2", "gpt-oss:20b",
    "qwen3.5:397b", "kimi-k2.7-code", "nemotron-3-nano:30b", "minimax-m3", "gemma4:31b",
    "nemotron-3-ultra", "deepseek-v4-flash:0731", "deepseek-v4-pro:0813",
  ],
}

export function platformModels(platform: string): readonly string[] {
  const norm = (platform || "").trim().toLowerCase()
  const key = norm === "anthropic" ? "claude" : norm === "grok" ? "xai" : norm === "kimi" ? "moonshot" : norm
  return Object.hasOwn(presets, key) ? presets[key] : []
}
