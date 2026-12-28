import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useMemo,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { ComponentPermissionGuard } from "@/components/ComponentPermissionGuard";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { PermissionGuard } from "@/components/PermissionGuard";
import { SecretInput } from "@/components/SecretInput";
import { Alert } from "@/components/ui/alert";
import {
  FormError,
  FormField,
  FormFieldGroup,
  FormLabel,
  FormSection,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { SwitchField } from "@/components/ui/switch-field";
import { useServerState } from "@/hooks/useAppState";
import {
  AI_ASSISTANT_PRODUCT_INTRO,
  useProductIntro,
} from "@/lib/productIntro";
import { useAppStore } from "@/stores/app";
import {
  AISetting_Provider,
  AISettingSchema,
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import {
  getModelEndpoint,
  PROVIDER_DEFAULTS,
  PROVIDER_MODELS,
} from "./aiProviderDefaults";
import { FieldError, type SectionHandle } from "./useSettingSection";

interface AIAugmentationSectionProps {
  title: string;
  onDirtyChange: () => void;
}

interface AIState {
  enabled: boolean;
  apiKey: string;
  endpoint: string;
  model: string;
  provider: AISetting_Provider;
}

const PROVIDER_OPTIONS = [
  AISetting_Provider.OPEN_AI,
  AISetting_Provider.AZURE_OPENAI,
  AISetting_Provider.GEMINI,
  AISetting_Provider.CLAUDE,
] as const;

const CUSTOM_MODEL = "__custom__";

function getSelectedModel(state: AIState): string {
  return (
    (PROVIDER_MODELS[state.provider] ?? []).find(
      (model) =>
        model.value === state.model && model.endpoint === state.endpoint
    )?.value ?? CUSTOM_MODEL
  );
}

export const AIAugmentationSection = forwardRef<
  SectionHandle,
  AIAugmentationSectionProps
>(function AIAugmentationSection({ title, onDirtyChange }, ref) {
  const { t } = useTranslation();

  const { isSaaSMode } = useServerState();
  const aiEnabled = useAppStore((s) => s.serverInfo?.aiEnabled);
  const canEdit = hasWorkspacePermissionV2("bb.settings.set") && !isSaaSMode;

  const aiSetting = useAppStore((s) => {
    const value = s.getSettingByName(Setting_SettingName.AI)?.value?.value;
    return value?.case === "ai" ? value.value : undefined;
  });

  const getInitialState = useCallback((): AIState => {
    return {
      enabled: aiSetting?.enabled ?? false,
      apiKey: "",
      endpoint: aiSetting?.endpoint ?? "",
      model: aiSetting?.model ?? "",
      provider: aiSetting?.provider || AISetting_Provider.OPEN_AI,
    };
  }, [aiSetting]);

  // Overlay only user edits so a late load can supply the saved provider and model.
  const [draft, setDraft] = useState<Partial<AIState>>({});
  const [keyRejected, setKeyRejected] = useState(false);
  const [apiKeyResetKey, setApiKeyResetKey] = useState(0);
  const [modelChoice, setSelectedModel] = useState<string>();
  const loading = useAppStore((s) => !!s.settingRequests["settings/AI"]);
  const state = useMemo(() => {
    const initial = getInitialState();
    if (draft.enabled && !initial.enabled) {
      const defaults =
        PROVIDER_DEFAULTS[initial.provider] ??
        PROVIDER_DEFAULTS[AISetting_Provider.OPEN_AI];
      initial.endpoint ||= defaults.endpoint;
      initial.model ||= defaults.model;
    }
    return { ...initial, ...draft };
  }, [draft, getInitialState]);
  const selectedModel = modelChoice ?? getSelectedModel(state);
  const [touched, setTouched] = useState({ model: false, endpoint: false });
  const missingModel = state.enabled && !state.model.trim();
  const missingEndpoint = state.enabled && !state.endpoint.trim();
  const invalidKey = state.enabled && keyRejected && !state.apiKey.trim();

  // Fetch setting on mount.
  useEffect(() => {
    useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.AI, true);
  }, []);

  useProductIntro({
    id: AI_ASSISTANT_PRODUCT_INTRO,
    title: t("settings.general.workspace.ai-assistant.self"),
    description: t("settings.general.workspace.ai-assistant.description"),
  });

  const providerDefault =
    PROVIDER_DEFAULTS[state.provider] ??
    PROVIDER_DEFAULTS[AISetting_Provider.OPEN_AI];

  const isDirty = useCallback(() => {
    const init = getInitialState();
    return (
      state.enabled !== init.enabled ||
      state.provider !== init.provider ||
      !!state.apiKey ||
      state.endpoint !== init.endpoint ||
      state.model !== init.model
    );
  }, [state, getInitialState]);

  const revert = useCallback(() => {
    setDraft({});
    setTouched({ model: false, endpoint: false });
    setKeyRejected(false);
    setSelectedModel(undefined);
    setApiKeyResetKey((key) => key + 1);
  }, []);

  const update = useCallback(async () => {
    const init = getInitialState();
    const paths: string[] = [];
    if (state.enabled !== init.enabled) paths.push("value.ai.enabled");
    if (!aiSetting?.provider || state.provider !== init.provider)
      paths.push("value.ai.provider");
    if (state.endpoint !== init.endpoint) paths.push("value.ai.endpoint");
    if (state.model !== init.model) paths.push("value.ai.model");
    if (state.apiKey || state.provider !== init.provider)
      paths.push("value.ai.api_key");

    try {
      await useAppStore.getState().upsertSetting({
        verifyAI: true,
        report: { byCaller: true },
        name: Setting_SettingName.AI,
        value: create(SettingValueSchema, {
          value: {
            case: "ai",
            value: create(AISettingSchema, {
              enabled: state.enabled,
              apiKey: state.apiKey,
              endpoint: state.endpoint,
              model: state.model,
              provider: state.provider,
              version: aiSetting?.version ?? "",
            }),
          },
        }),
        updateMask: create(FieldMaskSchema, { paths }),
      });
    } catch (error) {
      if (
        error instanceof ConnectError &&
        error.code === Code.InvalidArgument &&
        error.rawMessage === "API key is required"
      ) {
        setKeyRejected(true);
        throw new FieldError(
          t("settings.general.workspace.ai-assistant.api-key.self"),
          "ai-api-key"
        );
      }
      throw error;
    }
    revert();
  }, [state, getInitialState, aiSetting, revert, t]);

  useImperativeHandle(ref, () => ({
    isDirty,
    revert,
    update,
    isPending: () => loading && isDirty(),
    isInvalid: () =>
      invalidKey || (isDirty() && (missingModel || missingEndpoint)),
    revealErrors: () =>
      setTouched({ model: missingModel, endpoint: missingEndpoint }),
  }));

  useLayoutEffect(() => {
    onDirtyChange();
  }, [state, loading, invalidKey, onDirtyChange]);

  const onProviderChange = (provider: AISetting_Provider) => {
    const defaults = PROVIDER_DEFAULTS[provider];
    setKeyRejected(false);
    setTouched({ model: false, endpoint: false });
    setSelectedModel(defaults.model);
    setDraft((s) => ({
      ...s,
      provider,
      apiKey: "",
      endpoint: defaults.endpoint,
      model: defaults.model,
    }));
  };

  const onModelChange = (modelName: string | null) => {
    if (!modelName) {
      return;
    }
    setSelectedModel(modelName);
    if (modelName === CUSTOM_MODEL) {
      return;
    }
    const model = (PROVIDER_MODELS[state.provider] ?? []).find(
      (model) => model.value === modelName
    );
    if (!model) {
      return;
    }
    setDraft((s) => ({
      ...s,
      endpoint: getModelEndpoint(state.provider, state.endpoint, model),
      model: model.value,
    }));
  };

  const toggleEnabled = (enabled: boolean) => {
    setDraft((s) => ({ ...s, enabled }));
  };

  const isCustomModel = selectedModel === CUSTOM_MODEL;
  const isAzureOpenAI = state.provider === AISetting_Provider.AZURE_OPENAI;
  const isOpenAICompatible =
    state.provider === AISetting_Provider.OPEN_AI || isAzureOpenAI;

  const providerLabel = (provider: AISetting_Provider) => {
    switch (provider) {
      case AISetting_Provider.OPEN_AI:
        return t("settings.general.workspace.ai-assistant.provider.open_ai");
      case AISetting_Provider.AZURE_OPENAI:
        return t(
          "settings.general.workspace.ai-assistant.provider.azure_open_ai"
        );
      case AISetting_Provider.GEMINI:
        return t("settings.general.workspace.ai-assistant.provider.gemini");
      case AISetting_Provider.CLAUDE:
        return t("settings.general.workspace.ai-assistant.provider.claude");
      default:
        return "";
    }
  };

  return (
    <FormSection
      id={AI_ASSISTANT_PRODUCT_INTRO}
      title={title}
      data-product-intro-target={AI_ASSISTANT_PRODUCT_INTRO}
    >
      <ComponentPermissionGuard permissions={["bb.settings.get"]}>
        <PermissionGuard permissions={["bb.settings.set"]} display="block">
          <FormFieldGroup>
            {isSaaSMode ? (
              aiEnabled !== undefined && (
                <Alert
                  variant="info"
                  description={
                    aiEnabled
                      ? t(
                          "settings.general.workspace.ai-assistant.available-in-saas"
                        )
                      : t(
                          "settings.general.workspace.ai-assistant.unavailable-in-saas"
                        )
                  }
                />
              )
            ) : (
              <>
                {/* Enable toggle */}
                <SwitchField
                  label={t(
                    "settings.general.workspace.ai-assistant.enable-ai-assistant"
                  )}
                  checked={state.enabled}
                  disabled={!canEdit}
                  onCheckedChange={(checked) => toggleEnabled(checked)}
                  description={
                    <>
                      {t("settings.general.workspace.ai-assistant.description")}{" "}
                      <LearnMoreLink href="https://docs.bytebase.com/ai-assistant?source=console" />
                    </>
                  }
                />

                {/* Collapsible fields when enabled */}
                {state.enabled && (
                  <>
                    {/* Provider */}
                    <FormField
                      title={t(
                        "settings.general.workspace.ai-assistant.provider.self"
                      )}
                    >
                      <Select
                        value={String(state.provider)}
                        disabled={!canEdit || loading}
                        onValueChange={(value) =>
                          onProviderChange(Number(value) as AISetting_Provider)
                        }
                      >
                        <SelectTrigger className="w-48">
                          <SelectValue>
                            {providerLabel(state.provider)}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          {PROVIDER_OPTIONS.map((provider) => (
                            <SelectItem key={provider} value={String(provider)}>
                              {providerLabel(provider)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </FormField>

                    {/* API Key */}
                    <FormField
                      title={
                        <FormLabel htmlFor="ai-api-key">
                          {t(
                            "settings.general.workspace.ai-assistant.api-key.self"
                          )}
                        </FormLabel>
                      }
                      description={t(
                        "settings.general.workspace.ai-assistant.api-key.description",
                        {
                          viewDoc: "__LINK__",
                          interpolation: { escapeValue: false },
                        }
                      )
                        .split("__LINK__")
                        .map((part, i) => (
                          <span key={i}>
                            {part}
                            {i === 0 && (
                              <a
                                href={providerDefault.apiKeyDoc}
                                className="normal-link"
                                target="_blank"
                                rel="noopener noreferrer"
                              >
                                {t(
                                  "settings.general.workspace.ai-assistant.api-key.find-my-key"
                                )}
                              </a>
                            )}
                          </span>
                        ))}
                    >
                      <SecretInput
                        id="ai-api-key"
                        aria-invalid={invalidKey}
                        aria-describedby={
                          invalidKey ? "ai-api-key-error" : undefined
                        }
                        value={state.apiKey}
                        disabled={!canEdit || loading}
                        resetKey={`${state.provider}:${apiKeyResetKey}`}
                        placeholder={t("common.sensitive-placeholder")}
                        onValueChange={(apiKey) =>
                          setDraft((s) => ({ ...s, apiKey }))
                        }
                      />
                      {invalidKey && (
                        <FormError id="ai-api-key-error">
                          {t(
                            "settings.general.workspace.ai-assistant.api-key.required"
                          )}
                        </FormError>
                      )}
                    </FormField>

                    <FormField
                      title={t(
                        "settings.general.workspace.ai-assistant.model.self"
                      )}
                      description={t(
                        "settings.general.workspace.ai-assistant.model.description"
                      )}
                    >
                      <Select
                        value={selectedModel}
                        disabled={!canEdit || loading}
                        onValueChange={onModelChange}
                      >
                        <SelectTrigger className="w-48">
                          <SelectValue>
                            {selectedModel === CUSTOM_MODEL
                              ? t(
                                  "settings.general.workspace.ai-assistant.model.custom"
                                )
                              : selectedModel}
                          </SelectValue>
                        </SelectTrigger>
                        <SelectContent>
                          {(PROVIDER_MODELS[state.provider] ?? []).map(
                            (model) => (
                              <SelectItem key={model.value} value={model.value}>
                                {model.value}
                              </SelectItem>
                            )
                          )}
                          <SelectItem value={CUSTOM_MODEL}>
                            {t(
                              "settings.general.workspace.ai-assistant.model.custom"
                            )}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    </FormField>

                    {isCustomModel && (
                      <FormField
                        title={
                          <FormLabel htmlFor="ai-model">
                            {isAzureOpenAI
                              ? t(
                                  "settings.general.workspace.ai-assistant.model.deployment"
                                )
                              : t(
                                  "settings.general.workspace.ai-assistant.model.name"
                                )}
                          </FormLabel>
                        }
                        description={
                          isAzureOpenAI
                            ? t(
                                "settings.general.workspace.ai-assistant.model.deployment-description"
                              )
                            : undefined
                        }
                      >
                        <Input
                          id="ai-model"
                          aria-invalid={missingModel && touched.model}
                          aria-describedby={
                            missingModel && touched.model
                              ? "ai-model-error"
                              : undefined
                          }
                          onBlur={() =>
                            setTouched((previous) => ({
                              ...previous,
                              model: true,
                            }))
                          }
                          value={state.model}
                          required
                          disabled={!canEdit || loading}
                          onChange={(e) =>
                            setDraft((s) => ({ ...s, model: e.target.value }))
                          }
                        />
                        {missingModel && touched.model && (
                          <FormError id="ai-model-error">
                            {t(
                              "settings.general.workspace.ai-assistant.model.required"
                            )}
                          </FormError>
                        )}
                      </FormField>
                    )}

                    {(isCustomModel || isAzureOpenAI) && (
                      <FormField
                        title={
                          <FormLabel htmlFor="ai-endpoint">
                            {t(
                              "settings.general.workspace.ai-assistant.endpoint.self"
                            )}
                          </FormLabel>
                        }
                        description={
                          isOpenAICompatible
                            ? t(
                                "settings.general.workspace.ai-assistant.endpoint.openai-description"
                              )
                            : t(
                                "settings.general.workspace.ai-assistant.endpoint.description"
                              )
                        }
                      >
                        <Input
                          id="ai-endpoint"
                          aria-invalid={missingEndpoint && touched.endpoint}
                          aria-describedby={
                            missingEndpoint && touched.endpoint
                              ? "ai-endpoint-error"
                              : undefined
                          }
                          onBlur={() =>
                            setTouched((previous) => ({
                              ...previous,
                              endpoint: true,
                            }))
                          }
                          value={state.endpoint}
                          required
                          disabled={!canEdit || loading}
                          placeholder={providerDefault.endpoint}
                          onChange={(e) =>
                            setDraft((s) => ({
                              ...s,
                              endpoint: e.target.value,
                            }))
                          }
                        />
                        {missingEndpoint && touched.endpoint && (
                          <FormError id="ai-endpoint-error">
                            {t(
                              "settings.general.workspace.ai-assistant.endpoint.required"
                            )}
                          </FormError>
                        )}
                      </FormField>
                    )}
                  </>
                )}
              </>
            )}
          </FormFieldGroup>
        </PermissionGuard>
      </ComponentPermissionGuard>
    </FormSection>
  );
});
