import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCPModeBadge } from "@/components/mcp/MCPModeBadge";
import type { MCPMode } from "@/components/mcp/mcpPolicy";
import {
  isMCPMode,
  isServingMode,
  MCP_CAPABILITY_CHOICES,
  MCP_MODE_PRESENTATION,
  mcpModeKey,
} from "@/components/mcp/mcpPolicy";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Separator } from "@/components/ui/separator";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { settingNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  MCPSetting_Capability,
  MCPSetting_ProjectScope,
  MCPSettingSchema,
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { extractProjectResourceName } from "@/utils";
import { MCPCapabilityLadder } from "./MCPCapabilityLadder";
import {
  defaultProjectLast,
  type MCPProjectScope,
  MCPProjectScopeField,
} from "./MCPProjectScopeField";

// readStoredScope reads the project list, which actuator info leaves out.
// Undefined means it could not be read.
const readStoredScope = async (): Promise<MCPProjectScope | undefined> => {
  const setting = await useAppStore
    .getState()
    .getOrFetchSettingByName(Setting_SettingName.MCP, true)
    .catch(() => undefined);
  const value = setting?.value?.value;
  if (value?.case !== "mcp") return undefined;
  const selected =
    value.value.projectScope === MCPSetting_ProjectScope.SELECTED_PROJECTS;
  return {
    allProjects: !selected,
    projects: selected ? [...value.value.allowedProjects] : [],
  };
};

const sameScope = (a: MCPProjectScope, b: MCPProjectScope) =>
  a.allProjects === b.allProjects &&
  (a.allProjects ||
    (a.projects.length === b.projects.length &&
      a.projects.every((name) => b.projects.includes(name))));

export function MCPAccessPolicySection() {
  const { t } = useTranslation();

  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pick, setPick] = useState<MCPMode | undefined>(undefined);
  const [readSettled, setReadSettled] = useState(false);
  // Held here rather than in the ladder so the open state carries from the view
  // into the editor, which renders the ladder in a different place.
  const [ladderOpen, setLadderOpen] = useState(false);
  // The scope as read when editing opened, and the admin's draft of it.
  const [storedScope, setStoredScope] = useState<MCPProjectScope>();
  const [scope, setScope] = useState<MCPProjectScope>();
  // Titles of the listed projects for the view; undefined until read, or when
  // the reader may not read settings.
  const [viewProjects, setViewProjects] = useState<string[]>();
  const serverInfo = useAppStore((state) => state.serverInfo);
  const loadServerInfo = useAppStore((state) => state.loadServerInfo);
  const refreshServerInfo = useAppStore((state) => state.refreshServerInfo);

  useEffect(() => {
    void loadServerInfo().then(() => setReadSettled(true));
  }, [loadServerInfo]);

  const storedCapability = serverInfo?.mcpSetting?.capability;
  const storedMode =
    storedCapability !== undefined && isMCPMode(storedCapability)
      ? storedCapability
      : undefined;
  const unreadable =
    storedCapability === MCPSetting_Capability.CAPABILITY_UNSPECIFIED;
  const selectedProjects =
    serverInfo?.mcpSetting?.projectScope ===
    MCPSetting_ProjectScope.SELECTED_PROJECTS;
  // A save replaces the cached setting, so the view follows it.
  const cachedSetting = useAppStore(
    (state) => state.settingsByName[`${settingNamePrefix}MCP`]
  );

  useEffect(() => {
    if (!selectedProjects) return;
    let cancelled = false;
    void (async () => {
      const stored = await readStoredScope();
      if (!stored || stored.allProjects) return;
      await useAppStore
        .getState()
        .batchGetOrFetchProjects(stored.projects)
        .catch(() => []);
      if (cancelled) return;
      setViewProjects(
        defaultProjectLast(
          stored.projects,
          useAppStore.getState().serverInfo?.defaultProject ?? ""
        ).map(
          (name) =>
            useAppStore.getState().getProjectByName(name).title ||
            extractProjectResourceName(name)
        )
      );
    })();
    return () => {
      cancelled = true;
    };
  }, [selectedProjects, cachedSetting]);

  // The form is seeded when editing opens, not on every store change: the
  // stored value only moves under an open form when someone else saved, and
  // replacing an admin's unsaved pick is worse than showing it stale.
  const startEditing = async () => {
    const stored = await readStoredScope();
    setStoredScope(stored);
    setScope(stored);
    setPick(storedMode);
    setEditing(true);
  };

  // Disabled has no projects to limit, so its save keeps the stored list.
  const scopeShown =
    pick !== undefined && isServingMode(pick) && scope !== undefined;
  const scopeDirty =
    scopeShown &&
    storedScope !== undefined &&
    scope !== undefined &&
    !sameScope(scope, storedScope);
  const modeDirty = pick !== storedMode;
  const isDirty = editing && (modeDirty || scopeDirty);
  useUnsavedChangesGuard(isDirty);
  // Blocks only a save that sends the list. The stored one can be empty, once
  // its projects are purged, and a save of the mode alone keeps it.
  const savesEmptyList =
    scopeDirty && !scope.allProjects && scope.projects.length === 0;
  // A row nobody can read is repaired only by naming a capability, so Save
  // waits for a pick.
  const canSave = isDirty && pick !== undefined && !savesEmptyList;

  const modeLabel = (capability: MCPMode): string =>
    t(mcpModeKey(capability, "title"));

  const save = async () => {
    if (pick === undefined) {
      return;
    }
    setSaving(true);
    const paths: string[] = [];
    if (modeDirty) paths.push("value.mcp.capability");
    const allProjects = scope?.allProjects ?? true;
    if (scopeDirty) {
      paths.push("value.mcp.project_scope");
      // The server refuses a list sent with all projects.
      if (!allProjects) paths.push("value.mcp.allowed_projects");
    }
    try {
      await useAppStore.getState().upsertSetting({
        name: Setting_SettingName.MCP,
        value: create(SettingValueSchema, {
          value: {
            case: "mcp",
            value: create(MCPSettingSchema, {
              capability: pick,
              projectScope: allProjects
                ? MCPSetting_ProjectScope.ALL_PROJECTS
                : MCPSetting_ProjectScope.SELECTED_PROJECTS,
              allowedProjects: allProjects ? [] : scope?.projects,
            }),
          },
        }),
        updateMask: create(FieldMaskSchema, { paths }),
      });
      // Re-read before leaving the editor. refreshServerInfo throws without
      // clearing what it holds, so closing first would present the pre-save
      // policy as current; staying in the editor keeps the pick the admin made,
      // and saving again is the same write.
      await refreshServerInfo();
      setEditing(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("settings.mcp.policy.saved", { mode: modeLabel(pick) }),
      });
    } catch {
      // The response interceptor reports both failures; there is nothing to add
      // and nothing to undo, and an unhandled rejection would escape onClick.
    } finally {
      setSaving(false);
    }
  };

  // Disabled has no list, so it says its one sentence instead.
  const disclosure = (mode: MCPMode) => {
    if (!isServingMode(mode)) {
      return editing ? (
        <Alert
          role="note"
          variant="error"
          description={t("settings.mcp.ladder.disabled")}
        />
      ) : (
        <p className="textinfolabel">
          {t("settings.mcp.policy.mode.disabled.description")}
        </p>
      );
    }
    return (
      <MCPCapabilityLadder
        mode={mode}
        expanded={ladderOpen}
        onExpandedChange={setLadderOpen}
      />
    );
  };

  // The footer names the change while the form is dirty, so an admin reads the
  // transition they are about to apply rather than a general rule. A repair of
  // an unreadable row has no "from" to name, so it keeps the plain sentence.
  const scopeLabel = (value: MCPProjectScope) =>
    value.allProjects
      ? t("settings.mcp.policy.projects.all")
      : t("settings.mcp.policy.projects.some", {
          count: value.projects.length,
        });
  const from: string[] = [];
  const to: string[] = [];
  if (pick !== undefined && storedMode !== undefined && modeDirty) {
    from.push(modeLabel(storedMode));
    to.push(modeLabel(pick));
  }
  if (scopeDirty && storedScope && scope) {
    from.push(scopeLabel(storedScope));
    to.push(scopeLabel(scope));
  }
  const footerSentence =
    from.length > 0
      ? t("settings.mcp.policy.tightening-change", {
          from: from.join(", "),
          to: to.join(", "),
        })
      : t("settings.mcp.policy.tightening");

  const scopeViewText = () => {
    if (!viewProjects) {
      return t("settings.mcp.policy.projects.view-selected-unlisted");
    }
    if (viewProjects.length === 0) {
      return t("settings.mcp.policy.projects.none-left");
    }
    return t("settings.mcp.policy.projects.view-selected", {
      projects: viewProjects.join(", "),
    });
  };
  const scopeView =
    storedMode !== undefined &&
    isServingMode(storedMode) &&
    (selectedProjects ? (
      <p className="textinfolabel">{scopeViewText()}</p>
    ) : (
      <p className="textinfolabel">
        {t("settings.mcp.policy.projects.view-all")}
      </p>
    ));

  // Three states share this slot and only the last renders a policy. Early
  // returns rather than a ternary chain, so each state is named where it is
  // decided and the card reads as the ordinary case it is.
  const policyBody = () => {
    if (!readSettled) {
      return (
        <p className="textinfolabel">{t("settings.mcp.policy.loading")}</p>
      );
    }
    // A settled read with no setting is a failed one: loadServerInfo resolves
    // with what it stored, and a refresh that comes back without the setting
    // has to land here rather than on a spinner that never clears.
    if (storedCapability === undefined) {
      return (
        <Alert
          variant="error"
          title={t("settings.mcp.policy.read-failed.title")}
          description={t("settings.mcp.policy.read-failed.description")}
        />
      );
    }
    const editButton = (
      <PermissionGuard permissions={["bb.settings.set"]}>
        {({ disabled }) => (
          <Button
            appearance="outline"
            size="sm"
            className={
              storedMode === undefined
                ? "h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                : undefined
            }
            disabled={disabled}
            onClick={() => void startEditing()}
          >
            {t("settings.mcp.policy.edit")}
          </Button>
        )}
      </PermissionGuard>
    );
    const warning = storedMode === undefined && (
      <Alert
        variant="warning"
        title={t(
          unreadable
            ? "settings.mcp.policy.unreadable.title"
            : "settings.mcp.policy.unserved.title"
        )}
        description={
          unreadable
            ? t("settings.mcp.policy.unreadable.description")
            : t("settings.mcp.policy.unserved.description", {
                stored: String(storedCapability),
              })
        }
        actions={!editing && <AlertActions>{editButton}</AlertActions>}
      />
    );
    if (!editing && warning) return warning;

    return (
      <div className="rounded-sm border border-control-border p-4 flex flex-col gap-y-4">
        {!editing && storedMode !== undefined && (
          <div className="flex items-start justify-between gap-x-2">
            <MCPModeBadge
              mode={storedMode}
              describedAs={t("settings.mcp.policy.current", {
                mode: modeLabel(storedMode),
              })}
            />
            {editButton}
          </div>
        )}
        {warning}

        {editing ? (
          <>
            {/* Locked while the save is out: the request already captured
                this draft, so a later edit would change what is on screen and
                nothing else, then vanish when the editor closes. */}
            <RadioGroup
              aria-label={t("settings.mcp.policy.title")}
              className="grid grid-cols-1 items-stretch gap-2 sm:grid-cols-3"
              disabled={saving}
              value={pick === undefined ? "" : String(pick)}
              onValueChange={(value) => {
                const capability = Number(value) as MCPSetting_Capability;
                if (isMCPMode(capability)) {
                  setPick(capability);
                }
              }}
            >
              {MCP_CAPABILITY_CHOICES.map((capability) => {
                const { icon: Icon } = MCP_MODE_PRESENTATION[capability];
                const picked = pick === capability;
                return (
                  <RadioGroupItem
                    key={capability}
                    value={String(capability)}
                    // The item wraps the whole card in a label, so without this
                    // the radio's name absorbs the caption too.
                    aria-label={modeLabel(capability)}
                    className={cn(
                      "h-full rounded-sm border px-3 py-2",
                      "has-[:focus-visible]:outline-hidden has-[:focus-visible]:ring-2 has-[:focus-visible]:ring-accent has-[:focus-visible]:ring-offset-2",
                      picked
                        ? // Border, tint and ring are all color, and forced
                          // colors resolves every one of them to the same
                          // system value; the outline is what still separates
                          // the selected card from the other two.
                          "border-accent bg-accent/5 ring-1 ring-accent forced-colors:outline-2"
                        : "border-control-border",
                      !picked &&
                        !saving &&
                        "hover:border-accent/50 hover:bg-control-bg"
                    )}
                    contentClassName="flex min-w-0 items-center gap-x-2"
                    // Hidden rather than placed: the card is the control, and
                    // the label carries the focus ring for it.
                    radioClassName="sr-only"
                  >
                    <Icon
                      className={cn(
                        "size-5 shrink-0",
                        picked ? "text-accent" : "text-control-light"
                      )}
                    />
                    <span className="flex min-w-0 flex-col">
                      <span className="text-sm font-medium text-main">
                        {modeLabel(capability)}
                      </span>
                      <span className="text-xs text-control-light">
                        {t(mcpModeKey(capability, "caption"))}
                      </span>
                    </span>
                  </RadioGroupItem>
                );
              })}
            </RadioGroup>

            {pick === undefined ? (
              <p className="textinfolabel">
                {t("settings.mcp.policy.unreadable.pick")}
              </p>
            ) : (
              <>
                <p className="textinfolabel">
                  {t(mcpModeKey(pick, "best-for"))}
                </p>
                {disclosure(pick)}
                {scopeShown && (
                  <MCPProjectScopeField
                    allProjects={scope.allProjects}
                    projects={scope.projects}
                    disabled={saving}
                    emptyStored={
                      storedScope?.allProjects === false &&
                      storedScope.projects.length === 0
                    }
                    onChange={setScope}
                  />
                )}
              </>
            )}

            <Separator />
            <div className="flex flex-wrap items-center justify-between gap-4">
              <p className="textinfolabel">{footerSentence}</p>
              <div className="flex shrink-0 gap-x-2">
                <Button
                  appearance="outline"
                  disabled={saving}
                  onClick={() => setEditing(false)}
                >
                  {t("common.cancel")}
                </Button>
                <Button disabled={!canSave || saving} onClick={save}>
                  {t("settings.mcp.policy.save")}
                </Button>
              </div>
            </div>
          </>
        ) : (
          storedMode !== undefined && (
            <>
              {disclosure(storedMode)}
              {scopeView}
            </>
          )
        )}
      </div>
    );
  };

  return (
    <div className="flex flex-col gap-y-3">
      <div className="flex flex-col gap-y-1">
        <h3 className="text-lg font-semibold">
          {t("settings.mcp.policy.title")}
        </h3>
        <p className="textinfolabel">
          {t("settings.mcp.policy.description", {
            bound: t("settings.mcp.policy.bound"),
            audit: t("settings.mcp.policy.audit"),
          })}
        </p>
      </div>

      {policyBody()}
    </div>
  );
}
