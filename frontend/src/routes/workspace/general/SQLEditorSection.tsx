import { create } from "@bufbuild/protobuf";
import { DurationSchema, FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { isEqual } from "lodash-es";
import { ChevronRight } from "lucide-react";
import {
  forwardRef,
  useCallback,
  useEffect,
  useImperativeHandle,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { FeatureBadge } from "@/components/FeatureBadge";
import {
  BUILTIN_EDITOR_THEMES,
  type EditorThemeOption,
  getAvailableEditorThemes,
} from "@/components/monaco/editorThemes";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Button } from "@/components/ui/button";
import { FormField, FormFieldGroup, FormSection } from "@/components/ui/form";
import { NumberInput } from "@/components/ui/number-input";
import { RadioGroup } from "@/components/ui/radio-group";
import { SwitchField, SwitchList } from "@/components/ui/switch-field";
import {
  usePlanFeature,
  useServerState,
  useWorkspaceResourceName,
} from "@/hooks/useAppState";
import { cn } from "@/lib/utils";
import {
  deriveThemeFromAnchors,
  isDarkTheme,
  type ThemeAnchors,
  themeToAnchors,
} from "@/modules/sql-editor/components/theme/derive";
import {
  DEFAULT_THEME_ID,
  PRESET_BY_ID,
  PRESETS,
} from "@/modules/sql-editor/components/theme/presets";
import type {
  SQLEditorTheme,
  SQLEditorThemeToken,
} from "@/modules/sql-editor/components/theme/types";
import { resolveWorkspaceTheme } from "@/modules/sql-editor/components/theme/useWorkspaceSQLEditorTheme";
import { DEFAULT_MAX_RESULT_SIZE_IN_MB } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  PolicyResourceType,
  PolicyType,
  QueryDataPolicySchema,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { SQLEditorThemeSettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { hasWorkspacePermissionV2, hexToColor } from "@/utils";
import { saveQueryPolicy } from "@/utils/settingsSave";
import { ThemeAnchorEditor } from "./sql-editor-theme/ThemeAnchorEditor";
import { ThemeCard } from "./sql-editor-theme/ThemeCard";
import { ThemePreview } from "./sql-editor-theme/ThemePreview";
import {
  type SavedField,
  type SectionHandle,
  saveProfile,
} from "./useSettingSection";

const CUSTOM_THEME_OPTION = "__custom__";

const toSQLEditorThemeSettingPayload = (theme: SQLEditorTheme) => ({
  id: theme.id,
  name: theme.name,
  monacoBase: theme.monacoBase,
  tokens: Object.fromEntries(
    Object.entries(theme.tokens).map(([key, hex]) => [key, hexToColor(hex)])
  ) as Record<SQLEditorThemeToken, ReturnType<typeof hexToColor>>,
});

interface SQLEditorSectionProps {
  title: string;
  onDirtyChange: () => void;
}

interface LocalState {
  disableCopyData: boolean;
  disableDownload: boolean;
  allowAdminDataSource: boolean;
  // `null` represents an empty input while the user is typing; coerced to a
  // number on save.
  maximumResultSize: number | null;
  maximumResultRows: number | null;
  maxQueryTimeInSeconds: number | null;
}

export const SQLEditorSection = forwardRef<
  SectionHandle,
  SQLEditorSectionProps
>(function SQLEditorSection({ title, onDirtyChange }, ref) {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();

  const resource = useWorkspaceResourceName();
  const hasQueryPolicyFeature = usePlanFeature(
    PlanFeature.FEATURE_QUERY_POLICY
  );
  const hasRestrictCopyingDataFeature = usePlanFeature(
    PlanFeature.FEATURE_RESTRICT_COPYING_DATA
  );

  const queryPolicy = useAppStore((s) =>
    s.getPolicyByParentAndType({
      parentPath: resource,
      policyType: PolicyType.DATA_QUERY,
    })
  );
  const policyPermission =
    queryPolicy?.policy?.case === "queryDataPolicy"
      ? "bb.policies.update"
      : "bb.policies.create";
  const canUpdatePolicy =
    !!queryPolicy && hasWorkspacePermissionV2(policyPermission);
  const canSetWorkspaceProfile = hasWorkspacePermissionV2(
    "bb.settings.setWorkspaceProfile"
  );
  const canGetWorkspaceProfile = hasWorkspacePermissionV2(
    "bb.settings.getWorkspaceProfile"
  );

  // Fetch the policy on mount
  const fetchedRef = useRef(false);
  useEffect(() => {
    if (!resource || fetchedRef.current) return;
    fetchedRef.current = true;
    useAppStore.getState().getOrFetchPolicyByParentAndType({
      parentPath: resource,
      policyType: PolicyType.DATA_QUERY,
    });
  }, [resource]);

  // The editor color themes registered with the VSCode theme service, for the
  // custom-theme "Editor syntax" picker. Falls back to the built-ins. Dev-only.
  const [editorThemes, setEditorThemes] = useState<EditorThemeOption[]>(
    BUILTIN_EDITOR_THEMES
  );
  useEffect(() => {
    let active = true;
    void getAvailableEditorThemes().then((themes) => {
      if (active) setEditorThemes(themes);
    });
    return () => {
      active = false;
    };
  }, []);

  const policyPayload = useAppStore((s) =>
    s.getQueryDataPolicyByParent(resource)
  );

  const workspaceProfile = useAppStore((s) => s.getWorkspaceProfile());

  const getInitialState = useCallback((): LocalState => {
    let size = workspaceProfile.sqlResultSize;
    if (size <= 0) {
      size = BigInt(DEFAULT_MAX_RESULT_SIZE_IN_MB * 1024 * 1024);
    }
    let rows = Number(policyPayload.maximumResultRows);
    if (rows < 0) {
      rows = 0;
    }
    return {
      disableCopyData: policyPayload.disableCopyData,
      disableDownload: policyPayload.disableDownload,
      allowAdminDataSource: policyPayload.allowAdminDataSource,
      maximumResultSize: Math.round(Number(size) / 1024 / 1024),
      maximumResultRows: rows,
      maxQueryTimeInSeconds: Number(
        workspaceProfile.queryTimeout?.seconds ?? 0
      ),
    };
  }, [policyPayload, workspaceProfile]);

  const [state, setState] = useState<LocalState>(getInitialState);

  // Re-sync state when underlying data loads (e.g. after policy fetch on mount).
  const prevInitialRef = useRef<LocalState>(getInitialState());
  useEffect(() => {
    const next = getInitialState();
    if (!isEqual(prevInitialRef.current, next)) {
      const previous = prevInitialRef.current;
      prevInitialRef.current = next;
      // A confirmed write must not replace other, still pending fields.
      setState((draft) => {
        const merged = { ...next };
        for (const key of Object.keys(draft) as (keyof LocalState)[]) {
          if (draft[key] !== previous[key])
            Object.assign(merged, { [key]: draft[key] });
        }
        return merged;
      });
    }
  }, [getInitialState]);

  // --- SQL Editor theme ---
  const getInitialTheme = useCallback((): {
    selectedThemeId: string;
    customDraft: SQLEditorTheme | null;
  } => {
    const custom = workspaceProfile.sqlEditorCustomTheme;
    return {
      // A brand-new workspace has no `sqlEditorThemeId`; default the selector to
      // the default theme (Default Light) so it shows a selected segment, not a
      // blank one. Matches the applied theme — `resolveThemeId("")` is light too.
      selectedThemeId: workspaceProfile.sqlEditorThemeId || DEFAULT_THEME_ID,
      customDraft: custom
        ? resolveWorkspaceTheme({
            sqlEditorThemeId: custom.id,
            sqlEditorCustomTheme: custom,
          })
        : null,
    };
  }, [workspaceProfile]);

  const [selectedThemeId, setSelectedThemeId] = useState<string>(
    () => getInitialTheme().selectedThemeId
  );
  const [customDraft, setCustomDraft] = useState<SQLEditorTheme | null>(
    () => getInitialTheme().customDraft
  );

  const [showThemeDetails, setShowThemeDetails] = useState(false);

  // Re-sync theme state when the profile loads/changes.
  const prevInitialThemeRef = useRef(getInitialTheme());
  useEffect(() => {
    const next = getInitialTheme();
    if (!isEqual(prevInitialThemeRef.current, next)) {
      prevInitialThemeRef.current = next;
      setSelectedThemeId(next.selectedThemeId);
      setCustomDraft(next.customDraft);
    }
  }, [getInitialTheme]);

  const isCustomSelected =
    customDraft !== null && selectedThemeId === customDraft.id;

  const previewTheme: SQLEditorTheme = isCustomSelected
    ? customDraft
    : (PRESET_BY_ID[selectedThemeId] ?? PRESET_BY_ID.light);

  // A custom theme can pair a dark background with a light syntax theme.
  const syntaxOf = (theme: SQLEditorTheme) =>
    editorThemes.find((option) => option.id === theme.monacoBase)?.type ??
    (isDarkTheme(theme) ? "dark" : "light");

  const handleSelectTheme = (value: string) => {
    if (value === CUSTOM_THEME_OPTION) {
      // A new custom theme looks like the theme it copies, so show its colors.
      setShowThemeDetails(true);
      if (customDraft) {
        setSelectedThemeId(customDraft.id);
        return;
      }
      // Seed the custom draft as a FULL copy of the currently-selected theme
      // (all tokens + the editor theme), not a 5-anchor re-derivation — so it
      // starts identical to the built-in. Editing an anchor afterwards
      // re-derives the chrome tokens from the 5 anchors.
      const source = resolveWorkspaceTheme({
        sqlEditorThemeId: selectedThemeId,
        sqlEditorCustomTheme: customDraft ?? undefined,
      });
      const draft: SQLEditorTheme = {
        id: uuidv4(),
        name: t("settings.general.workspace.sql-editor-theme.custom"),
        monacoBase: source.monacoBase,
        tokens: { ...source.tokens },
      };
      setCustomDraft(draft);
      setSelectedThemeId(draft.id);
      return;
    }
    if (isCustomSelected) setShowThemeDetails(false);
    setSelectedThemeId(value);
  };

  const handleAnchorsChange = (nextAnchors: ThemeAnchors) => {
    if (!customDraft) return;
    // Name + the chosen editor base are preserved; only the anchors re-derive
    // the chrome tokens. Passing `customDraft.monacoBase` keeps the admin's
    // explicit light/dark choice from being overwritten by the luminance
    // default on every anchor edit.
    setCustomDraft({
      ...deriveThemeFromAnchors(
        nextAnchors,
        customDraft.name,
        customDraft.monacoBase
      ),
      id: customDraft.id,
    });
  };

  const handleEditorThemeChange = (id: string) => {
    if (!customDraft) return;
    // Only swaps the editor's syntax theme — chrome tokens are unchanged.
    setCustomDraft({ ...customDraft, monacoBase: id });
  };

  // Normalize `null` (transiently empty inputs) to the same defaults used by
  // `update()` so that a cleared-then-saved field doesn't leave the section
  // permanently dirty.
  const normalizeForCompare = useCallback(
    (s: LocalState): LocalState => ({
      ...s,
      maximumResultSize: s.maximumResultSize ?? DEFAULT_MAX_RESULT_SIZE_IN_MB,
      maximumResultRows: s.maximumResultRows ?? 0,
      maxQueryTimeInSeconds: s.maxQueryTimeInSeconds ?? 0,
    }),
    []
  );

  const isThemeDirty = useCallback(() => {
    const init = getInitialTheme();
    return (
      init.selectedThemeId !== selectedThemeId ||
      !isEqual(init.customDraft, customDraft)
    );
  }, [getInitialTheme, selectedThemeId, customDraft]);

  const isPolicyDirty = useCallback(() => {
    const init = getInitialState();
    const maximumResultRows = state.maximumResultRows ?? 0;
    return (
      init.disableCopyData !== state.disableCopyData ||
      init.disableDownload !== state.disableDownload ||
      init.allowAdminDataSource !== state.allowAdminDataSource ||
      init.maximumResultRows !== maximumResultRows
    );
  }, [getInitialState, state]);

  const isDirty = useCallback(
    () =>
      !isEqual(normalizeForCompare(state), getInitialState()) || isThemeDirty(),
    [state, getInitialState, normalizeForCompare, isThemeDirty]
  );

  const revert = useCallback(() => {
    setState(getInitialState());
    const initTheme = getInitialTheme();
    setSelectedThemeId(initTheme.selectedThemeId);
    setCustomDraft(initTheme.customDraft);
    setShowThemeDetails(false);
  }, [getInitialState, getInitialTheme]);

  const update = useCallback(
    async (onSaved?: SavedField) => {
      const init = getInitialState();

      const maxQueryTimeInSeconds = state.maxQueryTimeInSeconds ?? 0;
      const maximumResultSize =
        state.maximumResultSize ?? DEFAULT_MAX_RESULT_SIZE_IN_MB;
      const maximumResultRows = state.maximumResultRows ?? 0;

      // Update query timeout if changed
      if (init.maxQueryTimeInSeconds !== maxQueryTimeInSeconds) {
        await saveProfile({
          report: { byCaller: true },
          payload: {
            queryTimeout: create(DurationSchema, {
              seconds: BigInt(maxQueryTimeInSeconds),
            }),
          },
          updateMask: create(FieldMaskSchema, {
            paths: ["value.workspace_profile.query_timeout"],
          }),
        });
        onSaved?.(
          t("settings.general.workspace.query-data-policy.timeout.self")
        );
      }

      // Update result size if changed
      if (init.maximumResultSize !== maximumResultSize) {
        await saveProfile({
          report: { byCaller: true },
          payload: {
            sqlResultSize: BigInt(maximumResultSize * 1024 * 1024),
          },
          updateMask: create(FieldMaskSchema, {
            paths: ["value.workspace_profile.sql_result_size"],
          }),
        });
        onSaved?.(t("settings.general.workspace.maximum-sql-result.size.self"));
      }

      // Update policy (toggles + rows)
      if (isPolicyDirty()) {
        await saveQueryPolicy(useAppStore.getState(), {
          report: { byCaller: true },
          parentPath: resource,
          policy: {
            type: PolicyType.DATA_QUERY,
            resourceType: PolicyResourceType.WORKSPACE,
            policy: {
              case: "queryDataPolicy",
              value: create(QueryDataPolicySchema, {
                ...policyPayload,
                disableCopyData: state.disableCopyData,
                disableDownload: state.disableDownload,
                allowAdminDataSource: state.allowAdminDataSource,
                maximumResultRows,
              }),
            },
          },
        });
        if (init.disableDownload !== state.disableDownload)
          onSaved?.(t("settings.general.workspace.allow-download.self"));
        if (init.disableCopyData !== state.disableCopyData)
          onSaved?.(t("settings.general.workspace.data-copy"));
        if (init.allowAdminDataSource !== state.allowAdminDataSource)
          onSaved?.(
            t("settings.general.workspace.allow-admin-data-source.self")
          );
        if (init.maximumResultRows !== maximumResultRows)
          onSaved?.(
            t("settings.general.workspace.maximum-sql-result.rows.self")
          );
      }

      // Update SQL Editor theme if changed.
      if (isThemeDirty()) {
        await saveProfile({
          report: { byCaller: true },
          payload: {
            sqlEditorThemeId: selectedThemeId,
            // `undefined` clears the custom theme when a built-in is selected.
            sqlEditorCustomTheme: customDraft
              ? create(
                  SQLEditorThemeSettingSchema,
                  toSQLEditorThemeSettingPayload(customDraft)
                )
              : undefined,
          },
          updateMask: create(FieldMaskSchema, {
            paths: [
              "value.workspace_profile.sql_editor_theme_id",
              "value.workspace_profile.sql_editor_custom_theme",
            ],
          }),
        });
      }
    },
    [
      state,
      resource,
      t,
      policyPayload,
      getInitialState,
      isPolicyDirty,
      isThemeDirty,
      selectedThemeId,
      customDraft,
    ]
  );

  useImperativeHandle(ref, () => ({ isDirty, revert, update }));

  // Notify parent of dirty changes
  useLayoutEffect(() => {
    onDirtyChange();
  }, [state, selectedThemeId, customDraft, onDirtyChange]);

  const handleToggle = (
    field: "disableCopyData" | "disableDownload" | "allowAdminDataSource",
    value: boolean
  ) => {
    setState((prev) => ({ ...prev, [field]: value }));
  };

  const handleNumberInput = (
    field: "maximumResultSize" | "maximumResultRows" | "maxQueryTimeInSeconds",
    value: number | null
  ) => {
    setState((prev) => ({ ...prev, [field]: value }));
  };

  return (
    <FormSection id="security" title={title}>
      <FormFieldGroup>
        <SwitchList>
          <PermissionGuard permissions={[policyPermission]} display="block">
            <SwitchField
              label={t("settings.general.workspace.allow-download.self")}
              checked={!state.disableDownload}
              disabled={!canUpdatePolicy || !hasQueryPolicyFeature}
              onCheckedChange={(checked) =>
                handleToggle("disableDownload", !checked)
              }
              description={t(
                "settings.general.workspace.allow-download.description"
              )}
              extra={
                <FeatureBadge feature={PlanFeature.FEATURE_QUERY_POLICY} />
              }
            />
          </PermissionGuard>

          <PermissionGuard permissions={[policyPermission]} display="block">
            <SwitchField
              label={t("settings.general.workspace.data-copy")}
              checked={!state.disableCopyData}
              disabled={!canUpdatePolicy || !hasRestrictCopyingDataFeature}
              onCheckedChange={(checked) =>
                handleToggle("disableCopyData", !checked)
              }
              extra={
                <FeatureBadge
                  feature={PlanFeature.FEATURE_RESTRICT_COPYING_DATA}
                />
              }
            />
          </PermissionGuard>

          <PermissionGuard permissions={[policyPermission]} display="block">
            <SwitchField
              label={t(
                "settings.general.workspace.allow-admin-data-source.self"
              )}
              checked={state.allowAdminDataSource}
              disabled={!canUpdatePolicy || !hasQueryPolicyFeature}
              onCheckedChange={(checked) =>
                handleToggle("allowAdminDataSource", checked)
              }
              description={t(
                "settings.general.workspace.allow-admin-data-source.description"
              )}
              extra={
                <FeatureBadge feature={PlanFeature.FEATURE_QUERY_POLICY} />
              }
            />
          </PermissionGuard>
        </SwitchList>

        {/* Maximum SQL Result Size (MB), fixed on Bytebase Cloud. */}
        {canGetWorkspaceProfile && !isSaaSMode && (
          <PermissionGuard
            permissions={["bb.settings.setWorkspaceProfile"]}
            display="block"
          >
            <FormField
              title={
                <span className="flex flex-row justify-start items-center gap-x-2">
                  {t("settings.general.workspace.maximum-sql-result.size.self")}
                  <FeatureBadge feature={PlanFeature.FEATURE_QUERY_POLICY} />
                </span>
              }
              description={
                <>
                  {t(
                    "settings.general.workspace.maximum-sql-result.size.description"
                  )}{" "}
                  <span className="font-semibold! textinfolabel">
                    {t(
                      "settings.general.workspace.maximum-sql-result.size.default",
                      { limit: DEFAULT_MAX_RESULT_SIZE_IN_MB }
                    )}
                  </span>
                </>
              }
            >
              <div className="w-full flex flex-row justify-start items-center gap-4">
                <NumberInput
                  className="w-60"
                  value={state.maximumResultSize}
                  min={1}
                  disabled={!hasQueryPolicyFeature || !canSetWorkspaceProfile}
                  onValueChange={(v) =>
                    handleNumberInput("maximumResultSize", v)
                  }
                  suffix="MB"
                />
              </div>
            </FormField>
          </PermissionGuard>
        )}

        {/* Maximum SQL Result Rows */}
        <PermissionGuard permissions={[policyPermission]} display="block">
          <FormField
            title={
              <span className="flex flex-row justify-start items-center gap-x-2">
                {t("settings.general.workspace.maximum-sql-result.rows.self")}
                <FeatureBadge feature={PlanFeature.FEATURE_QUERY_POLICY} />
              </span>
            }
            description={
              <>
                {t(
                  "settings.general.workspace.maximum-sql-result.rows.description"
                )}{" "}
                <span className="font-semibold! textinfolabel">
                  {t("settings.general.workspace.no-limit")}
                </span>
              </>
            }
          >
            <div className="w-full flex flex-row justify-start items-center gap-4">
              <NumberInput
                className="w-60"
                value={state.maximumResultRows}
                min={0}
                disabled={!hasQueryPolicyFeature || !canUpdatePolicy}
                onValueChange={(v) => handleNumberInput("maximumResultRows", v)}
                inputClassName="pr-16"
                suffix={t(
                  "settings.general.workspace.maximum-sql-result.rows.rows"
                )}
              />
            </div>
          </FormField>
        </PermissionGuard>

        {/* Query Timeout (seconds) */}
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <FormField
            title={
              <span className="flex flex-row justify-start items-center gap-x-2">
                {t("settings.general.workspace.query-data-policy.timeout.self")}
                <FeatureBadge feature={PlanFeature.FEATURE_QUERY_POLICY} />
              </span>
            }
            description={
              <>
                {t(
                  "settings.general.workspace.query-data-policy.timeout.description"
                )}{" "}
                <span className="font-semibold! textinfolabel">
                  {t("settings.general.workspace.no-limit")}
                </span>
              </>
            }
          >
            <div className="w-full flex flex-row justify-start items-center gap-4">
              <NumberInput
                className="w-60"
                value={state.maxQueryTimeInSeconds}
                min={0}
                disabled={!hasQueryPolicyFeature || !canSetWorkspaceProfile}
                onValueChange={(v) =>
                  handleNumberInput("maxQueryTimeInSeconds", v)
                }
                inputClassName="pr-20"
                suffix={t(
                  "settings.general.workspace.query-data-policy.seconds"
                )}
              />
            </div>
          </FormField>
        </PermissionGuard>

        {/* SQL Editor theme — dev-only until the feature ships. */}
        <PermissionGuard
          permissions={["bb.settings.setWorkspaceProfile"]}
          display="block"
        >
          <FormField
            title={t("settings.general.workspace.sql-editor-theme.self")}
            description={t(
              "settings.general.workspace.sql-editor-theme.description"
            )}
          >
            <RadioGroup
              aria-label={t("settings.general.workspace.sql-editor-theme.self")}
              className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-4"
              disabled={!canSetWorkspaceProfile}
              value={isCustomSelected ? CUSTOM_THEME_OPTION : previewTheme.id}
              onValueChange={(value) => handleSelectTheme(value as string)}
            >
              {PRESETS.map((preset) => (
                <ThemeCard
                  key={preset.id}
                  value={preset.id}
                  title={preset.name}
                  theme={preset}
                  syntax={syntaxOf(preset)}
                />
              ))}
              <ThemeCard
                value={CUSTOM_THEME_OPTION}
                title={t("settings.general.workspace.sql-editor-theme.custom")}
                theme={customDraft ?? previewTheme}
                syntax={syntaxOf(customDraft ?? previewTheme)}
              />
            </RadioGroup>

            <Button
              type="button"
              appearance="outline"
              size="sm"
              className="self-start"
              aria-expanded={showThemeDetails}
              aria-controls={
                showThemeDetails ? "sql-editor-theme-details" : undefined
              }
              onClick={() => setShowThemeDetails((shown) => !shown)}
            >
              <ChevronRight
                className={cn(
                  "size-4 transition-transform",
                  showThemeDetails && "rotate-90"
                )}
              />
              {isCustomSelected
                ? t(
                    "settings.general.workspace.sql-editor-theme.colors-and-preview"
                  )
                : t("common.preview")}
            </Button>

            {showThemeDetails && (
              <div
                id="sql-editor-theme-details"
                className="flex flex-col gap-6 xl:flex-row xl:items-start"
              >
                {isCustomSelected && (
                  <div className="shrink-0">
                    <ThemeAnchorEditor
                      value={themeToAnchors(customDraft)}
                      editorTheme={customDraft.monacoBase}
                      editorThemes={editorThemes}
                      disabled={!canSetWorkspaceProfile}
                      onChange={handleAnchorsChange}
                      onEditorThemeChange={handleEditorThemeChange}
                    />
                  </div>
                )}
                <div className="min-w-0 max-w-xl flex-1">
                  <ThemePreview theme={previewTheme} />
                </div>
              </div>
            )}
          </FormField>
        </PermissionGuard>
      </FormFieldGroup>
    </FormSection>
  );
});
