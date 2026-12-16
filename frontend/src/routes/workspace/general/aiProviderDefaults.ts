import { AISetting_Provider } from "@/types/proto-es/v1/setting_service_pb";

export interface ProviderModel {
  endpoint: string;
  value: string;
}

const GROQ_CHAT_ENDPOINT = "https://api.groq.com/openai/v1/chat/completions";
const OPENAI_RESPONSES_ENDPOINT = "https://api.openai.com/v1/responses";
const AZURE_OPENAI_RESPONSES_ENDPOINT =
  "https://{resource name}.openai.azure.com/openai/v1/responses";

export const PROVIDER_MODELS: Record<AISetting_Provider, ProviderModel[]> = {
  [AISetting_Provider.OPEN_AI]: [
    { value: "gpt-6.1-sol", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6-astra", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6.1-terra", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6-luna", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-sol", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-terra", endpoint: OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-luna", endpoint: OPENAI_RESPONSES_ENDPOINT },
  ],
  [AISetting_Provider.AZURE_OPENAI]: [
    { value: "gpt-6.1-sol", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6-astra", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6.1-terra", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-6-luna", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-sol", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-terra", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
    { value: "gpt-5.6-luna", endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT },
  ],
  [AISetting_Provider.GEMINI]: [
    {
      value: "gemini-3.8-flash",
      endpoint: "https://generativelanguage.googleapis.com/v1beta",
    },
    {
      value: "gemini-4-argon",
      endpoint: "https://generativelanguage.googleapis.com/v1beta",
    },
    {
      value: "gemini-3.6-flash",
      endpoint: "https://generativelanguage.googleapis.com/v1beta",
    },
    {
      value: "gemini-3.5-flash-lite",
      endpoint: "https://generativelanguage.googleapis.com/v1beta",
    },
  ],
  [AISetting_Provider.CLAUDE]: [
    {
      value: "claude-sonnet-5-5",
      endpoint: "https://api.anthropic.com/v1/messages",
    },
    {
      value: "claude-fable-5-1",
      endpoint: "https://api.anthropic.com/v1/messages",
    },
    {
      value: "claude-opus-5-5",
      endpoint: "https://api.anthropic.com/v1/messages",
    },
    {
      value: "claude-haiku-5-5",
      endpoint: "https://api.anthropic.com/v1/messages",
    },
  ],
  [AISetting_Provider.GROQ]: [
    { value: "openai/gpt-oss-120b", endpoint: GROQ_CHAT_ENDPOINT },
    { value: "openai/gpt-oss-20b", endpoint: GROQ_CHAT_ENDPOINT },
  ],
  [AISetting_Provider.PROVIDER_UNSPECIFIED]: [],
};

export function getModelEndpoint(
  provider: AISetting_Provider,
  currentEndpoint: string,
  model: ProviderModel
): string {
  if (provider !== AISetting_Provider.AZURE_OPENAI) {
    return model.endpoint;
  }
  if (
    currentEndpoint.includes("{resource name}") ||
    currentEndpoint.includes("{resource%20name}")
  ) {
    return model.endpoint;
  }
  try {
    const endpoint = new URL(currentEndpoint);
    const modelEndpoint = new URL(
      model.endpoint.replace("{resource name}", "resource")
    );
    endpoint.pathname = modelEndpoint.pathname;
    endpoint.search = modelEndpoint.search;
    return endpoint.toString();
  } catch {
    return model.endpoint;
  }
}

export const PROVIDER_DEFAULTS: Record<
  AISetting_Provider,
  { apiKeyDoc: string; endpoint: string; model: string }
> = {
  [AISetting_Provider.OPEN_AI]: {
    apiKeyDoc: "https://platform.openai.com/account/api-keys",
    endpoint: OPENAI_RESPONSES_ENDPOINT,
    model: "gpt-6.1-sol",
  },
  [AISetting_Provider.AZURE_OPENAI]: {
    apiKeyDoc: "https://ai.azure.com/",
    endpoint: AZURE_OPENAI_RESPONSES_ENDPOINT,
    model: "gpt-6.1-sol",
  },
  [AISetting_Provider.GEMINI]: {
    apiKeyDoc: "https://ai.google.dev/gemini-api/docs",
    endpoint: "https://generativelanguage.googleapis.com/v1beta",
    model: "gemini-3.8-flash",
  },
  [AISetting_Provider.CLAUDE]: {
    apiKeyDoc: "https://docs.anthropic.com/en/api/getting-started",
    endpoint: "https://api.anthropic.com/v1/messages",
    model: "claude-sonnet-5-5",
  },
  [AISetting_Provider.GROQ]: {
    apiKeyDoc: "https://console.groq.com/keys",
    endpoint: GROQ_CHAT_ENDPOINT,
    model: "openai/gpt-oss-120b",
  },
  [AISetting_Provider.PROVIDER_UNSPECIFIED]: {
    apiKeyDoc: "",
    endpoint: "",
    model: "",
  },
};
