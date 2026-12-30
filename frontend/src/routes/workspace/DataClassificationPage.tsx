import { create } from "@bufbuild/protobuf";
import { ConnectError } from "@connectrpc/connect";
import type { TFunction } from "i18next";
import { isPlainObject } from "lodash-es";
import { Pencil, Trash2, Undo2, X } from "lucide-react";
import type { editor } from "monaco-editor";
import {
  type RefObject,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { ClassificationTree } from "@/components/ClassificationTree";
import { FeatureAttention } from "@/components/FeatureAttention";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FormError } from "@/components/ui/form";
import {
  WorkspacePageInfo,
  WorkspacePageLayout,
  WorkspacePageToolbar,
} from "@/components/WorkspacePageLayout";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import classificationExample from "@/lib/sensitive-data/classification-example.json";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import type { DataClassificationSetting_DataClassificationConfig } from "@/types/proto-es/v1/setting_service_pb";
import {
  DataClassificationSetting_DataClassificationConfig_DataClassificationSchema,
  DataClassificationSetting_DataClassificationConfig_LevelSchema,
  DataClassificationSetting_DataClassificationConfigSchema,
  DataClassificationSettingSchema,
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2 } from "@/utils";
import { isUnconfirmed } from "@/utils/settingsSave";

interface ClassificationJSON {
  title: string;
  levels: { title: string; level: number }[];
  classification: {
    [key: string]: { id: string; title: string; level?: number };
  };
}

function parseClassification(
  content: string,
  t: TFunction
): ClassificationJSON | string {
  let data: ClassificationJSON;
  try {
    data = JSON.parse(content);
  } catch {
    return t("settings.sensitive-data.classification.invalid-json");
  }
  if (!isPlainObject(data) || !isPlainObject(data.classification)) {
    return t("settings.sensitive-data.classification.missing-classification");
  }
  const entries = Object.values(data.classification);
  if (!entries.length) {
    return t("settings.sensitive-data.classification.empty-classification");
  }
  if (!Array.isArray(data.levels) || !data.levels.length) {
    return t("settings.sensitive-data.classification.missing-levels");
  }
  const validLevel = (level: number) =>
    Number.isInteger(level) && level >= 1 && level <= data.levels.length;
  if (
    data.levels.some((l) => !validLevel(l?.level)) ||
    new Set(data.levels.map((l) => l.level)).size !== data.levels.length
  ) {
    return t("settings.sensitive-data.classification.invalid-levels");
  }
  if (
    entries.some(
      (item) =>
        typeof item?.id !== "string" ||
        !item.id.trim() ||
        (item.level !== undefined && !validLevel(item.level))
    ) ||
    new Set(entries.map((item) => item.id)).size !== entries.length
  ) {
    return t("settings.sensitive-data.classification.invalid-category");
  }
  if (
    [data, ...data.levels, ...entries].some(
      (item) => item.title !== undefined && typeof item.title !== "string"
    )
  ) {
    return t("settings.sensitive-data.classification.invalid-title");
  }
  return data;
}

function configToJSON(
  config: DataClassificationSetting_DataClassificationConfig
): string {
  const data: ClassificationJSON = {
    title: config.title,
    levels: config.levels.map((l) => ({
      title: l.title,
      level: l.level,
    })),
    classification: {},
  };
  for (const [key, val] of Object.entries(config.classification)) {
    const entry: ClassificationJSON["classification"][string] = {
      id: val.id,
      title: val.title,
    };
    if (val.level !== undefined && val.level !== 0) {
      entry.level = val.level;
    }
    data.classification[key] = entry;
  }
  return JSON.stringify(data, null, 2);
}

// --- Monaco Editor wrapper (lazy-loaded) ---

function MonacoJSONEditor({
  editorRef,
  value,
  readonly,
  onChange,
}: {
  editorRef: RefObject<editor.IStandaloneCodeEditor | null>;
  value: string;
  readonly: boolean;
  onChange: (v: string) => void;
}) {
  const containerRef = useRef<HTMLDivElement>(null);
  const { t } = useTranslation();
  const onChangeRef = useRef(onChange);
  onChangeRef.current = onChange;

  useEffect(() => {
    let disposed = false;
    (async () => {
      const { createMonacoEditor } = await import("@/components/monaco/core");
      if (disposed || !containerRef.current) return;
      const editor = await createMonacoEditor({
        container: containerRef.current,
        options: {
          language: "json",
          ariaLabel: t("settings.sidebar.data-classification"),
          value,
          readOnly: readonly,
        },
      });
      if (disposed) {
        editor.dispose();
        return;
      }
      editorRef.current = editor;
      editor.onDidChangeModelContent(() => {
        onChangeRef.current(editor.getValue());
      });
    })();
    return () => {
      disposed = true;
      editorRef.current?.dispose();
      editorRef.current = null;
    };
    // Only run on mount — editor is created once and updated via separate effects
  }, []);

  // Sync value from outside (revert / cancel)
  useEffect(() => {
    const editor = editorRef.current;
    if (editor && editor.getValue() !== value) {
      editor.setValue(value);
    }
  }, [value]);

  // Sync readonly
  useEffect(() => {
    editorRef.current?.updateOptions({ readOnly: readonly });
  }, [readonly]);

  return <div ref={containerRef} className="w-full h-full" />;
}

// --- Main page ---

export function DataClassificationPage() {
  const { t } = useTranslation();

  const hasClassificationFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_CLASSIFICATION)
  );
  const allowEdit = hasWorkspacePermissionV2("bb.settings.set");

  const settingsByName = useAppStore((s) => s.settingsByName);
  const classificationConfigs = useMemo(
    () => useAppStore.getState().classification(),
    [settingsByName]
  );

  const [loaded, setLoaded] = useState(false);
  const [editing, setEditing] = useState(false);
  const [editorContent, setEditorContent] = useState("");
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);
  const [validationError, setValidationError] = useState("");
  const [saveError, setSaveError] = useState("");
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [showClearConfirm, setShowClearConfirm] = useState(false);

  // The effective config from the store
  const configId = useRef(uuidv4());
  const formerConfig = useMemo(() => {
    const first = classificationConfigs?.[0];
    return create(DataClassificationSetting_DataClassificationConfigSchema, {
      id: first?.id || configId.current,
      title: first?.title || "",
      levels: first?.levels || [],
      classification: first?.classification || {},
    });
  }, [classificationConfigs]);

  const emptyConfig = Object.keys(formerConfig.classification).length === 0;

  const savedContent = useMemo(() => {
    if (emptyConfig) {
      return JSON.stringify(classificationExample, null, 2);
    }
    return configToJSON(formerConfig);
  }, [emptyConfig, formerConfig]);

  // Fetch setting on mount
  useEffect(() => {
    useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.DATA_CLASSIFICATION)
      .then(() => setLoaded(true));
  }, []);

  // Sync editor content when not editing
  useEffect(() => {
    if (!editing) {
      setEditorContent(savedContent);
    }
  }, [editing, savedContent]);

  const editorDirty = editorContent !== savedContent;
  useUnsavedChangesGuard(editing && (editorDirty || saving));

  const onRevert = () => {
    setValidationError("");
    setSaveError("");
    setEditorContent(savedContent);
  };
  const onCancelEdit = () => {
    onRevert();
    setEditing(false);
  };

  const upsertSetting = useCallback(
    async (configs: DataClassificationSetting_DataClassificationConfig[]) => {
      await useAppStore.getState().upsertSetting({
        name: Setting_SettingName.DATA_CLASSIFICATION,
        report: { byCaller: true },
        value: create(SettingValueSchema, {
          value: {
            case: "dataClassification",
            value: create(DataClassificationSettingSchema, {
              configs,
            }),
          },
        }),
      });
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("common.updated"),
      });
    },
    [t]
  );

  const onSave = async () => {
    if (savingRef.current) return;
    setSaveError("");
    const data = parseClassification(editorContent, t);
    if (typeof data === "string") {
      setValidationError(data);
      editorRef.current?.focus();
      requestAnimationFrame(() =>
        document
          .getElementById("classification-error")
          ?.scrollIntoView({ block: "nearest" })
      );
      return;
    }

    const config = create(
      DataClassificationSetting_DataClassificationConfigSchema,
      {
        id: formerConfig.id || uuidv4(),
        title: data.title || "",
        levels: data.levels.map((level) =>
          create(
            DataClassificationSetting_DataClassificationConfig_LevelSchema,
            level
          )
        ),
        classification: Object.fromEntries(
          Object.values(data.classification).map((item) => [
            item.id,
            create(
              DataClassificationSetting_DataClassificationConfig_DataClassificationSchema,
              item
            ),
          ])
        ),
      }
    );

    savingRef.current = true;
    setSaving(true);
    try {
      await upsertSetting([config]);
      setEditing(false);
    } catch (error) {
      const title = t("settings.sidebar.data-classification");
      const detail =
        error instanceof ConnectError ? error.rawMessage.trim() : "";
      setSaveError(
        isUnconfirmed(error)
          ? t("settings.general.workspace.save-unconfirmed", { title })
          : t("settings.general.workspace.failed-to-update-setting", {
              title,
            }) + (detail ? `: ${detail}` : "")
      );
    } finally {
      savingRef.current = false;
      setSaving(false);
    }
  };

  const onClear = async () => {
    await upsertSetting([]);
    setShowClearConfirm(false);
  };

  if (!loaded) return null;

  return (
    <WorkspacePageLayout className="gap-y-4">
      {!hasClassificationFeature && (
        <FeatureAttention feature={PlanFeature.FEATURE_DATA_CLASSIFICATION} />
      )}

      <WorkspacePageInfo
        description={
          <>
            {t("database.classification.description")}{" "}
            <LearnMoreLink href="https://docs.bytebase.com/security/data-masking/data-classification?source=console" />
          </>
        }
      />

      {saveError && <Alert variant="error">{saveError}</Alert>}
      <WorkspacePageToolbar align="end">
        <div className="flex min-w-0 max-w-full flex-wrap items-center justify-end gap-2">
          <AgentPageHelpButton />
          {allowEdit && (
            <>
              {editing ? (
                <>
                  <Button
                    appearance="outline"
                    disabled={saving || !editorDirty}
                    onClick={onRevert}
                  >
                    <Undo2 className="w-4 h-4 mr-1" />
                    {t("common.revert")}
                  </Button>
                  <Button
                    appearance="outline"
                    disabled={saving}
                    onClick={onCancelEdit}
                  >
                    <X className="w-4 h-4 mr-1" />
                    {t("common.cancel")}
                  </Button>
                  <Button
                    aria-busy={saving}
                    disabled={
                      saving ||
                      (!editorDirty && !emptyConfig) ||
                      !hasClassificationFeature
                    }
                    onClick={onSave}
                  >
                    {t("common.save")}
                  </Button>
                </>
              ) : (
                <>
                  {!emptyConfig && (
                    <ConfirmationPopover
                      failureTitle={t("common.failed")}
                      open={showClearConfirm}
                      onOpenChange={setShowClearConfirm}
                      title={t(
                        "settings.sensitive-data.classification.clear-title"
                      )}
                      confirmLabel={t("common.clear")}
                      onConfirm={onClear}
                      disabled={!hasClassificationFeature}
                      trigger={
                        <Button
                          appearance="outline"
                          disabled={!hasClassificationFeature}
                        >
                          <Trash2 className="size-4 mr-1" />
                          {t("common.clear")}
                        </Button>
                      }
                    />
                  )}
                  <Button
                    disabled={!hasClassificationFeature}
                    onClick={() => setEditing(true)}
                  >
                    <Pencil />
                    {t("common.edit")}
                  </Button>
                </>
              )}
            </>
          )}
        </div>
      </WorkspacePageToolbar>

      {editing && (
        <>
          <div className="text-sm text-control-light flex flex-col gap-1">
            <p>{t("settings.sensitive-data.classification.guide-intro")}</p>
            <ul className="list-disc list-inside">
              <li>
                {t("settings.sensitive-data.classification.guide-levels")}
              </li>
              <li>
                {t(
                  "settings.sensitive-data.classification.guide-classification"
                )}
              </li>
              <li>
                {t("settings.sensitive-data.classification.guide-hierarchy")}
              </li>
            </ul>
          </div>
          <div
            className="flex flex-col gap-1"
            role="group"
            aria-label={t("settings.sidebar.data-classification")}
            aria-invalid={!!validationError}
            aria-describedby={
              validationError ? "classification-error" : undefined
            }
          >
            {validationError && (
              <FormError id="classification-error">{validationError}</FormError>
            )}
            <div
              className="border rounded-sm overflow-hidden"
              style={{ height: "50vh" }}
            >
              <MonacoJSONEditor
                editorRef={editorRef}
                value={editorContent}
                readonly={saving || !allowEdit || !hasClassificationFeature}
                onChange={(content) => {
                  setEditorContent(content);
                  if (validationError) {
                    const result = parseClassification(content, t);
                    setValidationError(
                      typeof result === "string" ? result : ""
                    );
                  }
                }}
              />
            </div>
          </div>
        </>
      )}

      {!editing && !emptyConfig && <ClassificationTree config={formerConfig} />}
    </WorkspacePageLayout>
  );
}
