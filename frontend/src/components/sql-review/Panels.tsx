import { ExternalLink } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import {
  Sheet,
  SheetBody,
  SheetContent,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import { useEscapeKey } from "@/hooks/useEscapeKey";
import { getRuleKey } from "@/lib/sql-review/utils";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import {
  environmentNamePrefix,
  projectNamePrefix,
} from "@/stores/modules/v1/common";
import { useSQLReviewStore } from "@/stores/sqlReview";
import type { SQLReviewPolicy } from "@/types";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import { State } from "@/types/proto-es/v1/common_pb";
import type { SQLReviewRule_Type } from "@/types/proto-es/v1/review_config_service_pb";
import type { RuleTemplateV2 } from "@/types/sqlReview";
import {
  getRuleLocalization,
  isBuiltinRule,
  ruleTemplateMapV2,
  ruleTypeToString,
} from "@/types/sqlReview";
import { hasWorkspacePermissionV2 } from "@/utils";
import type { RuleListWithCategory } from "./RuleComponents";
import { RuleFilter, useSQLRuleFilter } from "./RuleTable";
import { TabsByEngine } from "./TabsByEngine";

// ---------------------------------------------------------------------------
// RulesSelectPanel
// ---------------------------------------------------------------------------

const INITIAL_RULE_SELECT_RENDER_COUNT = 32;
const RULE_SELECT_RENDER_CHUNK_SIZE = 64;

interface RulesSelectPanelProps {
  show: boolean;
  selectedRuleMap: Map<Engine, Map<SQLReviewRule_Type, RuleTemplateV2>>;
  selectedEngine?: Engine;
  onClose: () => void;
  onSelectedEngineChange?: (engine: Engine) => void;
  onRuleSelect: (rule: RuleTemplateV2) => void;
  onRuleRemove: (rule: RuleTemplateV2) => void;
}

export function RulesSelectPanel({
  show,
  selectedRuleMap,
  selectedEngine,
  onClose,
  onSelectedEngineChange,
  onRuleSelect,
  onRuleRemove,
}: RulesSelectPanelProps) {
  const { t } = useTranslation();
  useEscapeKey(show, onClose);

  const getSelectedRuleKeys = useCallback(
    (engine: Engine): string[] => {
      const map = selectedRuleMap.get(engine);
      if (!map) return [];
      const keys: string[] = [];
      for (const rule of map.values()) {
        keys.push(getRuleKey(rule));
      }
      return keys;
    },
    [selectedRuleMap]
  );

  const onSelectedRuleKeysUpdate = useCallback(
    (engine: Engine, keys: string[]) => {
      const oldKeys = new Set(getSelectedRuleKeys(engine));
      const newKeys = new Set(keys);

      for (const key of newKeys) {
        if (oldKeys.has(key)) {
          oldKeys.delete(key);
          continue;
        }
        const [engineStr, ruleKey] = key.split(":");
        const engineNum = parseInt(engineStr) as Engine;
        const ruleType = parseInt(ruleKey) as SQLReviewRule_Type;
        const rule = ruleTemplateMapV2.get(engineNum)?.get(ruleType);
        if (rule) {
          onRuleSelect(rule);
        }
      }

      // Remaining old keys were deselected
      for (const oldKey of oldKeys) {
        const [engineStr, ruleKey] = oldKey.split(":");
        const engineNum = parseInt(engineStr) as Engine;
        const ruleType = parseInt(ruleKey) as SQLReviewRule_Type;
        const template = ruleTemplateMapV2.get(engineNum)?.get(ruleType);
        if (template && isBuiltinRule(template)) {
          continue;
        }
        const rule = selectedRuleMap.get(engineNum)?.get(ruleType);
        if (rule) {
          onRuleRemove(rule);
        }
      }
    },
    [getSelectedRuleKeys, selectedRuleMap, onRuleSelect, onRuleRemove]
  );

  if (!show) return null;

  return (
    <Sheet open={show} onOpenChange={(nextOpen) => !nextOpen && onClose()}>
      <SheetContent width="xlarge">
        <SheetHeader className="px-4 py-3">
          <SheetTitle>{t("sql-review.select-review-rules")}</SheetTitle>
        </SheetHeader>
        <SheetBody className="p-4">
          <TabsByEngine
            ruleMapByEngine={ruleTemplateMapV2}
            lazyPanels
            selectedEngine={selectedEngine}
            onSelectedEngineChange={onSelectedEngineChange}
          >
            {(ruleList, engine) => (
              <RuleSelectListWithFilter
                engine={engine}
                ruleList={ruleList}
                selectedRuleKeys={getSelectedRuleKeys(engine)}
                onSelectedRuleKeysChange={(keys) =>
                  onSelectedRuleKeysUpdate(engine, keys)
                }
              />
            )}
          </TabsByEngine>
        </SheetBody>
        <SheetFooter className="px-4 py-3">
          <Button appearance="outline" onClick={onClose}>
            {t("common.close")}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}

interface RuleSelectListWithFilterProps {
  engine: Engine;
  ruleList: RuleTemplateV2[];
  selectedRuleKeys: string[];
  onSelectedRuleKeysChange: (keys: string[]) => void;
}

function RuleSelectListWithFilter({
  engine,
  ruleList,
  selectedRuleKeys,
  onSelectedRuleKeysChange,
}: RuleSelectListWithFilterProps) {
  const { t } = useTranslation();
  const { params, events } = useSQLRuleFilter();
  const selectedKeySet = useMemo(
    () => new Set(selectedRuleKeys),
    [selectedRuleKeys]
  );

  useEffect(() => {
    events.reset();
  }, [engine, events]);

  const toggleSelectAll = useCallback(
    (select: boolean) => {
      onSelectedRuleKeysChange(select ? ruleList.map(getRuleKey) : []);
    },
    [ruleList, onSelectedRuleKeysChange]
  );

  const toggleRule = useCallback(
    (rule: RuleTemplateV2) => {
      const key = getRuleKey(rule);
      if (selectedKeySet.has(key)) {
        onSelectedRuleKeysChange(
          selectedRuleKeys.filter((selectedKey) => selectedKey !== key)
        );
      } else {
        onSelectedRuleKeysChange([...selectedRuleKeys, key]);
      }
    },
    [selectedKeySet, selectedRuleKeys, onSelectedRuleKeysChange]
  );

  return (
    <RuleFilter
      ruleList={ruleList}
      params={params}
      hideLevelFilter
      supportSelect
      selectedRuleCount={selectedRuleKeys.length}
      onToggleSelectAll={toggleSelectAll}
      onToggleCheckedLevel={events.toggleCheckedLevel}
      onChangeCategory={events.changeCategory}
      onChangeSearchText={events.changeSearchText}
    >
      {(filteredRuleList) =>
        filteredRuleList.length > 0 ? (
          <RuleSelectList
            ruleList={filteredRuleList}
            selectedRuleKeys={selectedKeySet}
            onToggleRule={toggleRule}
          />
        ) : (
          <div className="py-12 border rounded-sm text-center text-control-placeholder">
            {t("common.no-data")}
          </div>
        )
      }
    </RuleFilter>
  );
}

interface RuleSelectListProps {
  ruleList: RuleListWithCategory[];
  selectedRuleKeys: Set<string>;
  onToggleRule: (rule: RuleTemplateV2) => void;
}

interface ProgressiveRuleListWithCategory extends RuleListWithCategory {
  totalRuleCount: number;
}

function RuleSelectList({
  ruleList,
  selectedRuleKeys,
  onToggleRule,
}: RuleSelectListProps) {
  const visibleRuleList = useProgressiveRuleList(ruleList);

  return (
    <div className="flex flex-col gap-y-4">
      {visibleRuleList.map((category) => (
        <div key={category.value}>
          <div className="flex my-3 items-center">
            <span className="text-base font-semibold text-main">
              {category.label}
            </span>
            <span className="text-control-light text-md ml-1">
              ({category.totalRuleCount})
            </span>
          </div>
          <div className="border rounded-sm divide-y divide-block-border">
            {category.ruleList.map((rule) => {
              const key = getRuleKey(rule);
              const loc = getRuleLocalization(
                ruleTypeToString(rule.type),
                rule.engine
              );
              return (
                <Button
                  key={key}
                  type="button"
                  appearance="secondary"
                  size="md"
                  className="h-auto w-full justify-start gap-x-3 px-4 py-3 text-left whitespace-normal hover:bg-control-bg/60"
                  onClick={() => onToggleRule(rule)}
                >
                  <Checkbox
                    checked={selectedRuleKeys.has(key)}
                    onCheckedChange={() => onToggleRule(rule)}
                  />
                  <span className="min-w-0 flex-1 break-words text-sm text-control">
                    {loc.title}
                  </span>
                  <a
                    href={`https://docs.bytebase.com/sql-review/review-rules#${rule.type}`}
                    target="_blank"
                    rel="noopener noreferrer"
                    className="flex items-center text-control-light hover:text-control"
                    onClick={(event) => event.stopPropagation()}
                  >
                    <ExternalLink className="w-4 h-4" />
                  </a>
                </Button>
              );
            })}
          </div>
        </div>
      ))}
    </div>
  );
}

function useProgressiveRuleList(
  ruleList: RuleListWithCategory[]
): ProgressiveRuleListWithCategory[] {
  const totalRuleCount = useMemo(
    () =>
      ruleList.reduce((count, category) => count + category.ruleList.length, 0),
    [ruleList]
  );
  const [renderLimit, setRenderLimit] = useState(
    INITIAL_RULE_SELECT_RENDER_COUNT
  );

  useEffect(() => {
    setRenderLimit(INITIAL_RULE_SELECT_RENDER_COUNT);
    if (totalRuleCount <= INITIAL_RULE_SELECT_RENDER_COUNT) {
      return;
    }

    let frame = 0;
    const grow = () => {
      frame = window.requestAnimationFrame(() => {
        setRenderLimit((current) => {
          const next = Math.min(
            current + RULE_SELECT_RENDER_CHUNK_SIZE,
            totalRuleCount
          );
          if (next < totalRuleCount) {
            grow();
          }
          return next;
        });
      });
    };
    grow();
    return () => window.cancelAnimationFrame(frame);
  }, [totalRuleCount]);

  return useMemo(() => {
    let remaining = renderLimit;
    const visibleRuleList: ProgressiveRuleListWithCategory[] = [];

    for (const category of ruleList) {
      if (remaining <= 0) break;
      const visibleRules = category.ruleList.slice(0, remaining);
      remaining -= visibleRules.length;
      if (visibleRules.length === 0) continue;
      visibleRuleList.push({
        ...category,
        totalRuleCount: category.ruleList.length,
        ruleList: visibleRules,
      });
    }

    return visibleRuleList;
  }, [renderLimit, ruleList]);
}

// ---------------------------------------------------------------------------
// AttachResourcesPanel
// ---------------------------------------------------------------------------

interface AttachResourcesPanelProps {
  show: boolean;
  review: SQLReviewPolicy;
  onClose: () => void;
}

function revealBindingAlert(alert: HTMLDivElement | null) {
  alert?.scrollIntoView?.({ block: "start" });
}

export function AttachResourcesPanel({
  show,
  review,
  onClose,
}: AttachResourcesPanelProps) {
  const { t } = useTranslation();
  const sqlReviewStore = useSQLReviewStore();
  const projectsByName = useAppStore((s) => s.projectsByName);
  const defaultProject = useAppStore((s) => s.serverInfo?.defaultProject ?? "");

  const environments = useAppStore((s) => s.environmentList) ?? [];
  const projects = useMemo(
    () =>
      Object.values(projectsByName).filter(
        (project) =>
          project.state === State.ACTIVE && project.name !== defaultProject
      ),
    [defaultProject, projectsByName]
  );

  const [resources, setResources] = useState<string[]>([]);
  const [saving, setSaving] = useState(false);
  const savingRef = useRef(false);
  const [saveError, setSaveError] = useState<string>();
  const mountedRef = useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  // Fetch projects on mount so the checkbox list is populated
  useEffect(() => {
    const controller = new AbortController();
    void useAppStore
      .getState()
      .fetchProjectList({
        signal: controller.signal,
        cache: true,
        filter: { excludeDefault: true },
      })
      .catch((error) => {
        if (!controller.signal.aborted) console.error(error);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    setResources([...review.resources]);
  }, [review.resources]);

  const requestClose = useCallback(() => {
    if (!savingRef.current) onClose();
  }, [onClose]);
  useEscapeKey(show && !saving, requestClose);

  const hasPermission = hasWorkspacePermissionV2("bb.policies.update");

  const environmentNames = useMemo(
    () => resources.filter((r) => r.startsWith(environmentNamePrefix)),
    [resources]
  );

  const projectNames = useMemo(
    () => resources.filter((r) => r.startsWith(projectNamePrefix)),
    [resources]
  );

  const toggleResource = (name: string) => {
    if (savingRef.current || !hasWorkspacePermissionV2("bb.policies.update"))
      return;
    setShowOverrideConfirm(false);
    setSaveError(undefined);
    setResources((prev) =>
      prev.includes(name) ? prev.filter((r) => r !== name) : [...prev, name]
    );
  };

  const getResourceAttachedConfigName = (resource: string): string | null => {
    const config = sqlReviewStore.getReviewPolicyByResouce(resource);
    if (config && config.id !== review.id) {
      return config.name;
    }
    return null;
  };

  // Track resources that are bound to other policies (for cache cleanup)
  const resourcesBindingWithOtherPolicy = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const resource of resources) {
      const config = sqlReviewStore.getReviewPolicyByResouce(resource);
      if (config && config.id !== review.id) {
        if (!map.has(config.id)) {
          map.set(config.id, []);
        }
        map.get(config.id)!.push(resource);
      }
    }
    return map;
  }, [resources, sqlReviewStore, review.id]);

  const conflictingResources = useMemo(() => {
    return [...resourcesBindingWithOtherPolicy.values()].flat();
  }, [resourcesBindingWithOtherPolicy]);

  const [showOverrideConfirm, setShowOverrideConfirm] = useState(false);
  const showOverrideWarning =
    showOverrideConfirm && conflictingResources.length > 0;

  const onConfirm = () => {
    if (savingRef.current) return;
    if (!hasWorkspacePermissionV2("bb.policies.update")) {
      setSaveError(t("sql-review.no-permission"));
      return;
    }
    if (conflictingResources.length > 0) {
      setShowOverrideConfirm(true);
    } else {
      void doSave();
    }
  };

  const doSave = async () => {
    if (savingRef.current) return;
    if (!hasWorkspacePermissionV2("bb.policies.update")) {
      setSaveError(t("sql-review.no-permission"));
      return;
    }
    savingRef.current = true;
    setSaving(true);
    setSaveError(undefined);
    const conflictMap = new Map(resourcesBindingWithOtherPolicy);
    try {
      await sqlReviewStore.upsertReviewConfigTag({
        oldResources: review.resources,
        newResources: [...resources],
        review: review.id,
      });
      if (conflictMap.size > 0)
        sqlReviewStore.removeResourceForReview(conflictMap);
      if (!mountedRef.current) return;
      setShowOverrideConfirm(false);
      pushNotification({
        module: "bytebase",
        style: "SUCCESS",
        title: t("sql-review.policy-updated"),
      });
      onClose();
    } catch {
      if (mountedRef.current) setSaveError(t("common.failed"));
    } finally {
      savingRef.current = false;
      if (mountedRef.current) setSaving(false);
    }
  };

  if (!show) return null;

  return (
    <Sheet open={show} onOpenChange={(nextOpen) => !nextOpen && requestClose()}>
      <SheetContent width="medium">
        <SheetHeader className="px-4 py-3" closeDisabled={saving}>
          <SheetTitle>{t("sql-review.attach-resource.self")}</SheetTitle>
        </SheetHeader>

        <SheetBody className="gap-4 p-4">
          <div className="flex shrink-0 flex-col gap-y-6">
            <p className="textinfolabel">
              {t("sql-review.attach-resource.label")}
            </p>

            {/* Environment section */}
            <div>
              <div className="textlabel mb-1">{t("common.environment")}</div>
              <p className="textinfolabel">
                {t("sql-review.attach-resource.label-environment")}
              </p>
              <div className="mt-3 flex flex-col gap-y-2">
                {environments.map((env) => {
                  const name = env.name;
                  const checked = environmentNames.includes(name);
                  const attachedConfig = getResourceAttachedConfigName(name);
                  return (
                    <label
                      key={name}
                      className="flex items-center gap-x-2 cursor-pointer"
                    >
                      <Checkbox
                        disabled={saving || !hasPermission}
                        checked={checked}
                        onCheckedChange={() => toggleResource(name)}
                      />
                      <span>{env.title || name}</span>
                      {attachedConfig && (
                        <span className="opacity-60 textinfolabel">
                          ({attachedConfig})
                        </span>
                      )}
                    </label>
                  );
                })}
              </div>
            </div>

            {/* OR divider */}
            <div className="flex items-center gap-x-2">
              <div className="textlabel w-10 capitalize">{t("common.or")}</div>
              <hr className="flex-1 border-block-border" />
            </div>

            {/* Project section */}
            <div>
              <div className="textlabel mb-1">{t("common.project")}</div>
              <p className="textinfolabel">
                {t("sql-review.attach-resource.label-project")}
              </p>
              <div className="mt-3 flex flex-col gap-y-2 max-h-60 overflow-y-auto">
                {projects.map((proj) => {
                  const name = proj.name;
                  const checked = projectNames.includes(name);
                  const attachedConfig = getResourceAttachedConfigName(name);
                  return (
                    <label
                      key={name}
                      className="flex items-center gap-x-2 cursor-pointer"
                    >
                      <Checkbox
                        disabled={saving || !hasPermission}
                        checked={checked}
                        onCheckedChange={() => toggleResource(name)}
                      />
                      <span>{proj.title || name}</span>
                      {attachedConfig && (
                        <span className="opacity-60 textinfolabel">
                          ({attachedConfig})
                        </span>
                      )}
                    </label>
                  );
                })}
              </div>
            </div>
          </div>
          {showOverrideWarning && (
            <Alert
              ref={revealBindingAlert}
              className="shrink-0 scroll-mt-4"
              variant="warning"
              description={
                <>
                  <p className="mb-2">
                    {t("sql-review.attach-resource.override-warning", {
                      button: t(
                        "sql-review.attach-resource.overwrite-bindings"
                      ),
                    })}
                  </p>
                  <ul className="list-disc list-inside text-sm">
                    {conflictingResources.map((r) => (
                      <li key={r}>{r}</li>
                    ))}
                  </ul>
                </>
              }
            />
          )}
          {saveError && (
            <Alert
              ref={revealBindingAlert}
              className="shrink-0 scroll-mt-4"
              variant="error"
            >
              {saveError}
            </Alert>
          )}
        </SheetBody>

        <SheetFooter className="px-4 py-3">
          <Button appearance="outline" disabled={saving} onClick={requestClose}>
            {t("common.cancel")}
          </Button>
          {showOverrideConfirm ? (
            <Button
              variant="destructive"
              disabled={saving || !hasPermission}
              onClick={() => void doSave()}
            >
              {t("sql-review.attach-resource.overwrite-bindings")}
            </Button>
          ) : (
            <Button disabled={saving || !hasPermission} onClick={onConfirm}>
              {t("common.save")}
            </Button>
          )}
        </SheetFooter>
      </SheetContent>
    </Sheet>
  );
}
