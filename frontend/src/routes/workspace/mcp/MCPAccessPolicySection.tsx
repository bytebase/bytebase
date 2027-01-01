import { create } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { Loader2 } from "lucide-react";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCPModeBadge } from "@/components/mcp/MCPModeBadge";
import { MCPEdgeContext } from "@/components/mcp/MCPMotion";
import { mcpProjectTag } from "@/components/mcp/MCPProjectTags";
import {
  MCP_CAPABILITY_ROWS,
  type MCPCapabilityRow,
  servedRows,
} from "@/components/mcp/mcpCapabilityRows";
import type { MCPMode } from "@/components/mcp/mcpPolicy";
import {
  isMCPMode,
  isServingMode,
  MCP_CAPABILITY_CHOICES,
  mcpModeKey,
} from "@/components/mcp/mcpPolicy";
import { PermissionGuard } from "@/components/PermissionGuard";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { FormSection } from "@/components/ui/form";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { StickyActionFooter } from "@/components/ui/sticky-action-footer";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import { settingNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  MCPSetting_Capability,
  type MCPSetting_Customized_Row,
  MCPSetting_CustomizedSchema,
  MCPSetting_ProjectScope,
  MCPSettingSchema,
  type Setting,
  Setting_SettingName,
  SettingValueSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import { MCPCapabilityLadder } from "./MCPCapabilityLadder";
import { MCPCapabilitySwitches } from "./MCPCapabilitySwitches";
import {
  type MCPProjectScope,
  MCPProjectScopeField,
  useProjectCount,
} from "./MCPProjectScopeField";
import { MCPProjectScopeView } from "./MCPProjectScopeView";

interface StoredPolicy {
  mode?: MCPMode;
  scope: MCPProjectScope;
  /** The Customized list, kept under every mode. Undefined before the first. */
  picked?: MCPSetting_Customized_Row[];
}

// storedPolicyOf reads what actuator info leaves out: the project list, and the
// Customized list while another mode is on.
const storedPolicyOf = (
  setting: Setting | undefined
): StoredPolicy | undefined => {
  const value = setting?.value?.value;
  if (value?.case !== "mcp") return undefined;
  const selected =
    value.value.projectScope === MCPSetting_ProjectScope.SELECTED_PROJECTS;
  return {
    mode: modeOf(value.value.capability),
    scope: {
      allProjects: !selected,
      projects: selected ? [...value.value.allowedProjects] : [],
    },
    picked: value.value.customized && [...value.value.customized.allowedRows],
  };
};

const modeOf = (
  capability: MCPSetting_Capability | undefined
): MCPMode | undefined =>
  capability !== undefined && isMCPMode(capability) ? capability : undefined;

const sameMembers = <T,>(a: readonly T[], b: readonly T[]) =>
  a.length === b.length && a.every((item) => b.includes(item));

const sameScope = (a: MCPProjectScope, b: MCPProjectScope) =>
  a.allProjects === b.allProjects &&
  (a.allProjects || sameMembers(a.projects, b.projects));

const FOLDS_CLASS = "flex flex-col gap-y-1";

export function MCPAccessPolicySection() {
  const { t } = useTranslation();

  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [pick, setPick] = useState<MCPMode | undefined>(undefined);
  const [readSettled, setReadSettled] = useState(false);
  const [opening, setOpening] = useState(false);
  // Held here rather than in the ladder so they carry from the view into the
  // editor, which renders the ladder in a different place.
  const [ladderOpen, setLadderOpen] = useState(false);
  const [showRefused, setShowRefused] = useState(false);
  const [switchesOpen, setSwitchesOpen] = useState(true);
  // The mode as read when editing opened.
  const [openedMode, setOpenedMode] = useState<MCPMode>();
  // The scope, likewise, and the admin's draft of it.
  const [storedScope, setStoredScope] = useState<MCPProjectScope>();
  const [scope, setScope] = useState<MCPProjectScope>();
  // The Customized list, likewise. The draft is kept while the admin looks at
  // another mode.
  const [storedPicked, setStoredPicked] =
    useState<MCPSetting_Customized_Row[]>();
  const [picked, setPicked] = useState<MCPSetting_Customized_Row[]>([]);
  // A Customized list may be stored that the admin was not shown.
  const [pickedUnread, setPickedUnread] = useState(false);
  // The listed projects for the view.
  const [viewProjects, setViewProjects] =
    useState<Parameters<typeof MCPProjectScopeView>[0]["projects"]>();
  const countOf = useProjectCount();
  const serverInfo = useAppStore((state) => state.serverInfo);
  const loadServerInfo = useAppStore((state) => state.loadServerInfo);
  const refreshServerInfo = useAppStore((state) => state.refreshServerInfo);

  useEffect(() => {
    void loadServerInfo().then(() => setReadSettled(true));
  }, [loadServerInfo]);

  // The button that had the focus goes with the view or the editor, and loses it
  // while it is disabled. Focus the person moved elsewhere stays there.
  const modes = useRef<HTMLDivElement>(null);
  const editButtonRef = useRef<HTMLButtonElement>(null);
  const saveButtonRef = useRef<HTMLButtonElement>(null);
  const before = useRef({ editing, saving });
  useEffect(() => {
    const { editing: wasEditing, saving: wasSaving } = before.current;
    before.current = { editing, saving };
    const target = () => {
      if (wasEditing && !editing) return editButtonRef.current;
      if (!editing) return undefined;
      if (!wasEditing) {
        return (
          modes.current?.querySelector<HTMLElement>(
            '[role="radio"][aria-checked="true"]'
          ) ?? modes.current?.querySelector<HTMLElement>('[role="radio"]')
        );
      }
      return wasSaving && !saving ? saveButtonRef.current : undefined;
    };
    if (document.activeElement === document.body) target()?.focus();
  }, [editing, saving]);

  // Focus scrolls a control clear of the footer, which wraps on a phone.
  const footer = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => {
    const actions = footer.current;
    const card = actions?.parentElement;
    if (!actions || !card) return;
    const measure = () =>
      card.style.setProperty(
        "--settings-clearance",
        `${actions.offsetHeight}px`
      );
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(actions);
    return () => {
      observer.disconnect();
      card.style.removeProperty("--settings-clearance");
    };
  }, [editing]);

  const storedCapability = serverInfo?.mcpSetting?.capability;
  const storedMode = modeOf(storedCapability);
  const rowsOf = (mode: MCPMode) =>
    servedRows(mode, serverInfo?.mcpSetting?.customized?.allowedRows);
  const unreadable =
    storedCapability === MCPSetting_Capability.CAPABILITY_UNSPECIFIED;
  const selectedProjects =
    isServingMode(storedMode) &&
    serverInfo?.mcpSetting?.projectScope ===
      MCPSetting_ProjectScope.SELECTED_PROJECTS;
  // A save replaces the cached setting, so the view follows it.
  const cachedSetting = useAppStore(
    (state) => state.settingsByName[`${settingNamePrefix}MCP`]
  );

  useEffect(() => {
    // The list before this one is no longer the policy.
    setViewProjects(undefined);
    if (!selectedProjects) return;
    let cancelled = false;
    void (async () => {
      const stored = storedPolicyOf(
        await useAppStore
          .getState()
          .getOrFetchSettingByName(Setting_SettingName.MCP, true)
          .catch(() => undefined)
      )?.scope;
      if (cancelled) return;
      if (!stored || stored.allProjects) {
        setViewProjects(null);
        return;
      }
      await useAppStore
        .getState()
        .batchGetOrFetchProjects(stored.projects)
        .catch(() => []);
      if (cancelled) return;
      setViewProjects(
        stored.projects.map((name) =>
          mcpProjectTag(name, useAppStore.getState().getProjectByName(name))
        )
      );
    })();
    return () => {
      cancelled = true;
    };
  }, [selectedProjects, cachedSetting]);

  // The form is seeded when editing opens, not on every store change: the
  // stored value only moves under an open form when someone else saved, and
  // replacing an admin's unsaved pick is worse than showing it stale. It is
  // read again first, since a save replaces a list with what is shown here.
  const startEditing = async () => {
    setOpening(true);
    const [read, refreshed] = await Promise.allSettled([
      useAppStore.getState().fetchSettingByName(Setting_SettingName.MCP, true),
      refreshServerInfo(),
    ]);
    const stored =
      read.status === "fulfilled" ? storedPolicyOf(read.value) : undefined;
    // Undefined unless this refresh answered: the store keeps the old one.
    const inForce =
      refreshed.status === "fulfilled"
        ? refreshed.value?.mcpSetting
        : undefined;
    const mode = stored
      ? stored.mode
      : modeOf((inForce ?? serverInfo?.mcpSetting)?.capability);
    const noneStored = read.status === "fulfilled" && !stored;
    const openedScope = noneStored
      ? { allProjects: true, projects: [] }
      : stored?.scope;
    setStoredScope(openedScope);
    setScope(openedScope);
    const startRows = servedRows(
      isServingMode(mode) ? mode : MCPSetting_Capability.READ_ONLY,
      inForce?.customized?.allowedRows
    ).map((row) => row.value);
    // Not startRows, which leaves out a capability that only a newer server knows
    // and a save would then turn off. An empty list is none: one is always on.
    const inForceRows = inForce?.customized?.allowedRows ?? [];
    const kept =
      stored?.picked ??
      (mode === MCPSetting_Capability.CUSTOMIZED && inForceRows.length > 0
        ? [...inForceRows]
        : undefined);
    setStoredPicked(kept);
    setPicked(kept ?? startRows);
    setPickedUnread(read.status === "rejected" && kept === undefined);
    setOpenedMode(mode);
    setPick(mode);
    setSwitchesOpen(true);
    setEditing(true);
    setOpening(false);
  };

  // Disabled has no projects to limit, so its save keeps the stored list.
  const scopeShown =
    pick !== undefined && isServingMode(pick) && scope !== undefined;
  const scopeDirty =
    scopeShown &&
    storedScope !== undefined &&
    scope !== undefined &&
    !sameScope(scope, storedScope);
  const modeDirty = pick !== openedMode;
  const pickedDirty =
    !pickedUnread &&
    pick === MCPSetting_Capability.CUSTOMIZED &&
    (storedPicked === undefined || !sameMembers(picked, storedPicked));
  // Entering Customized sends the list too, so what is saved is what is shown.
  const savesPicked =
    pickedDirty || (modeDirty && pick === MCPSetting_Capability.CUSTOMIZED);
  // The list on screen asks for a reload, which the guard would stop.
  const listMissing = savesPicked && pickedUnread;
  const isDirty =
    editing && !listMissing && (modeDirty || scopeDirty || pickedDirty);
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
    if (savesPicked) paths.push("value.mcp.customized");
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
              // The server refuses a list sent under another mode.
              customized: savesPicked
                ? create(MCPSetting_CustomizedSchema, { allowedRows: picked })
                : undefined,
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

  const togglePicked = (row: MCPCapabilityRow, checked: boolean) =>
    setPicked((prev) =>
      checked
        ? [...prev, row.value]
        : prev.filter((value) => value !== row.value)
    );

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
    const picking = editing && mode === MCPSetting_Capability.CUSTOMIZED;
    if (picking && pickedUnread) {
      return (
        <Alert
          variant="error"
          description={t("settings.mcp.policy.capabilities.read-failed")}
        />
      );
    }
    const allowed = picking
      ? MCP_CAPABILITY_ROWS.filter((row) => picked.includes(row.value))
      : rowsOf(mode);
    return (
      <MCPCapabilityLadder
        allowed={allowed}
        expanded={picking ? switchesOpen : ladderOpen}
        onExpandedChange={picking ? setSwitchesOpen : setLadderOpen}
        showRefused={showRefused}
        onShowRefusedChange={setShowRefused}
      >
        {picking && (
          <MCPCapabilitySwitches
            allowed={allowed}
            disabled={saving}
            onToggle={togglePicked}
          />
        )}
      </MCPCapabilityLadder>
    );
  };

  // The footer names the change while the form is dirty, so an admin reads the
  // transition they are about to apply rather than a general rule. A repair of
  // an unreadable row has no "from" to name, so it keeps the plain sentence.
  const from: string[] = [];
  const to: string[] = [];
  if (pick !== undefined && openedMode !== undefined && modeDirty) {
    from.push(modeLabel(openedMode));
    to.push(modeLabel(pick));
  }
  if (scopeDirty && storedScope && scope) {
    from.push(countOf(storedScope));
    to.push(countOf(scope));
  }
  const footerSentence =
    isDirty && from.length > 0
      ? t("settings.mcp.policy.tightening-change", {
          from: from.join(", "),
          to: to.join(", "),
        })
      : t("settings.mcp.policy.tightening");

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
            ref={editButtonRef}
            appearance="outline"
            size="sm"
            aria-busy={opening}
            className={
              storedMode === undefined
                ? "h-auto min-h-7 min-w-0 max-w-full justify-start py-1 text-left whitespace-normal wrap-anywhere"
                : undefined
            }
            disabled={disabled || opening}
            onClick={() => void startEditing()}
          >
            <Progress shown={opening}>{t("settings.mcp.policy.edit")}</Progress>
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
      <div className="rounded-sm border border-control-border">
        <div className="flex flex-col gap-y-4 p-4 [&_:focus]:scroll-mb-(--settings-clearance)">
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
                ref={modes}
                aria-label={t("settings.mcp.policy.title")}
                className="grid grid-cols-1 items-stretch gap-2 sm:grid-cols-2 lg:grid-cols-4"
                disabled={saving}
                value={pick === undefined ? "" : String(pick)}
                onValueChange={(value) => {
                  const capability = Number(value) as MCPSetting_Capability;
                  if (isMCPMode(capability)) {
                    setPick(capability);
                  }
                }}
              >
                {MCP_CAPABILITY_CHOICES.map((capability) => (
                  <RadioGroupItem
                    key={capability}
                    value={String(capability)}
                    card
                    description={t(mcpModeKey(capability, "caption"))}
                  >
                    {modeLabel(capability)}
                  </RadioGroupItem>
                ))}
              </RadioGroup>

              {pick === undefined ? (
                <p className="textinfolabel">
                  {t("settings.mcp.policy.unreadable.pick")}
                </p>
              ) : (
                <>
                  {pick !== MCPSetting_Capability.CUSTOMIZED && (
                    <p className="textinfolabel">
                      {t(mcpModeKey(pick, "best-for"))}
                    </p>
                  )}
                  <div className={FOLDS_CLASS}>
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
                  </div>
                </>
              )}
            </>
          ) : (
            storedMode !== undefined && (
              <div className={FOLDS_CLASS}>
                {disclosure(storedMode)}
                {isServingMode(storedMode) && (
                  <MCPProjectScopeView
                    allProjects={!selectedProjects}
                    projects={viewProjects}
                  />
                )}
              </div>
            )
          )}
        </div>
        {editing && (
          <StickyActionFooter
            ref={footer}
            className="rounded-b-sm px-4"
            contentPadding={false}
            contentClassName="gap-4"
            left={<p className="textinfolabel">{footerSentence}</p>}
            leftClassName="flex-1 basis-full sm:basis-0"
            right={
              <>
                <Button
                  appearance="outline"
                  disabled={saving}
                  onClick={() => setEditing(false)}
                >
                  {t("common.cancel")}
                </Button>
                <Button
                  ref={saveButtonRef}
                  aria-busy={saving}
                  disabled={!canSave || saving}
                  onClick={save}
                >
                  <Progress shown={saving}>
                    {t("settings.mcp.policy.save")}
                  </Progress>
                </Button>
              </>
            }
          />
        )}
      </div>
    );
  };

  return (
    <FormSection
      title={t("settings.mcp.policy.title")}
      description={t("settings.mcp.policy.description", {
        bound: t("settings.mcp.policy.bound"),
        audit: t("settings.mcp.policy.audit"),
      })}
    >
      <span role="status" className="sr-only">
        {opening && t("settings.mcp.policy.loading")}
        {saving && t("common.updating")}
      </span>
      <MCPEdgeContext.Provider value={footer}>
        {policyBody()}
      </MCPEdgeContext.Provider>
    </FormSection>
  );
}

/**
 * A button's label, under a spinner while the button works. The label keeps its
 * place, so the button keeps its width, and a short wait shows no spinner.
 */
function Progress({
  shown,
  children,
}: {
  readonly shown: boolean;
  readonly children: string;
}) {
  return (
    <span className="relative">
      <span
        className={cn(
          shown &&
            "opacity-0 transition-opacity delay-200 motion-reduce:duration-0"
        )}
      >
        {children}
      </span>
      {shown && (
        <span
          data-testid="mcp-progress"
          className="absolute inset-0 flex items-center justify-center transition-opacity delay-200 starting:opacity-0 motion-reduce:duration-0"
        >
          <Loader2
            className="size-4 motion-safe:animate-spin"
            aria-hidden="true"
          />
        </span>
      )}
    </span>
  );
}
