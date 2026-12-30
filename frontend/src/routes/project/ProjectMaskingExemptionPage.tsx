import { create } from "@bufbuild/protobuf";
import { ChevronRight, ShieldCheck } from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import { PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE } from "@/app/router/handles";
import {
  AdvancedSearch,
  getValueFromScopes,
  type ScopeOption,
  type SearchParams,
  type ValueOption,
} from "@/components/AdvancedSearch";
import { classificationLevelBackgroundClasses } from "@/components/classification-level";
import { FeatureAttention } from "@/components/FeatureAttention";
import { FeatureBadge } from "@/components/FeatureBadge";
import { HumanizeTs } from "@/components/HumanizeTs";
import { RouterLink } from "@/components/RouterLink";
import { UserHoverCard } from "@/components/UserHoverCard";
import { Alert, AlertActions, AlertRetryButton } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { ConfirmationPopover } from "@/components/ui/confirmation-popover";
import { FeatureModal } from "@/components/ui/feature-modal";
import { SectionTabs } from "@/components/ui/section-tabs";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useCurrentUser } from "@/hooks/useAppState";
import { useProjectByName } from "@/hooks/useProjectByName";
import { useTimeReading } from "@/hooks/useTimeReading";
import {
  buildMemberSummary,
  generateGrantTitle,
  getConditionExpression,
  groupByMember,
  parseExpirationTimestamp,
} from "@/lib/sensitive-data/exemptionDataUtils";
import type {
  AccessUser,
  ClassificationLevel,
  ExemptionGrant,
  ExemptionMember,
} from "@/lib/sensitive-data/types";
import { cn } from "@/lib/utils";
import { AgentPageHelpButton } from "@/modules/agent/components/AgentPageHelpButton";
import { operatorDisplayLabel } from "@/modules/cel/types/operator";
import { extractUserEmail, pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import type { DatabaseResource } from "@/types";
import {
  groupBindingPrefix,
  serviceAccountBindingPrefix,
  workloadIdentityBindingPrefix,
} from "@/types";
import { ExprSchema } from "@/types/proto-es/google/type/expr_pb";
import type { MaskingExemptionPolicy_Exemption } from "@/types/proto-es/v1/org_policy_service_pb";
import {
  MaskingExemptionPolicySchema,
  PolicyType,
} from "@/types/proto-es/v1/org_policy_service_pb";
import { Setting_SettingName } from "@/types/proto-es/v1/setting_service_pb";
import { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { getDefaultPagination, hasProjectPermissionV2 } from "@/utils";
import { daysLeftReading } from "@/utils/datetime";
import {
  batchConvertFromCELString,
  type ConditionExpression,
} from "@/utils/issue/cel";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import {
  generateMemberScopeSummary,
  resourceCoversDatabase,
} from "./utils/maskingExemption";

// ============================================================
// Helpers
// ============================================================

const isGrantActive = (g: ExemptionGrant): boolean =>
  !g.expirationTimestamp || g.expirationTimestamp > Date.now();

interface ExemptionEvidence {
  projectName: string;
  accessList: AccessUser[];
}

// ============================================================
// ProjectMaskingExemptionPage
// ============================================================

export function ProjectMaskingExemptionPage({
  projectId,
}: {
  projectId: string;
}) {
  const { t } = useTranslation();
  const projectsByName = useAppStore((s) => s.projectsByName);
  const listUsers = useAppStore((state) => state.listUsers);
  const currentUser = useCurrentUser();

  const projectName = `${projectNamePrefix}${projectId}`;
  // subscribe to re-render on project cache change
  void projectsByName;
  const project = useProjectByName(projectName);
  const showDatabaseLink = useMemo(
    () =>
      project ? hasProjectPermissionV2(project, "bb.databases.get") : false,
    [project]
  );
  const hasPermission = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(
            project,
            "bb.policies.updateMaskingExemptionPolicy"
          )
        : false,
    [project]
  );
  const hasCreatePermission = useMemo(
    () =>
      project
        ? hasProjectPermissionV2(
            project,
            "bb.policies.createMaskingExemptionPolicy"
          ) &&
          hasProjectPermissionV2(
            project,
            "bb.policies.updateMaskingExemptionPolicy"
          ) &&
          hasProjectPermissionV2(project, "bb.databases.list") &&
          hasProjectPermissionV2(project, "bb.databaseCatalogs.get")
        : false,
    [project]
  );
  const hasSensitiveDataFeature = useAppStore((s) =>
    s.hasFeature(PlanFeature.FEATURE_DATA_MASKING)
  );

  const exemptionData = useExemptionData(projectName);

  const [searchParams, setSearchParams] = useState<SearchParams>({
    query: "",
    scopes: [{ id: "status", value: "active" }],
  });

  const [selectedMemberKey, setSelectedMemberKey] = useState("");
  const [showFeatureModal, setShowFeatureModal] = useState(false);
  const [revokeConfirm, setRevokeConfirm] = useState<{
    member: ExemptionMember;
    grant: ExemptionGrant;
    anchor: HTMLElement;
    evidence: ExemptionEvidence;
  } | null>(null);
  useEffect(() => {
    setRevokeConfirm(null);
    setSelectedMemberKey("");
  }, [projectName]);
  useEffect(() => {
    setRevokeConfirm((current) =>
      current && current.evidence !== exemptionData.evidence ? null : current
    );
  }, [exemptionData.evidence]);

  // Wide screen detection (1024px breakpoint)
  const [isWide, setIsWide] = useState(
    () => typeof window !== "undefined" && window.innerWidth >= 1024
  );
  useEffect(() => {
    const handler = () => setIsWide(window.innerWidth >= 1024);
    window.addEventListener("resize", handler);
    return () => window.removeEventListener("resize", handler);
  }, []);

  const activeDatabaseFilter = useMemo(
    () => getValueFromScopes(searchParams, "database") || undefined,
    [searchParams]
  );

  const withFilteredGrants = useCallback(
    (m: ExemptionMember, grants: ExemptionGrant[]): ExemptionMember => ({
      ...m,
      grants,
      ...buildMemberSummary(grants),
    }),
    []
  );

  const filteredMembers = useMemo(() => {
    let result = exemptionData.members;

    // Free-text query
    const query = searchParams.query.trim().toLowerCase();
    if (query) {
      result = result.filter((m) => m.member.toLowerCase().includes(query));
    }

    const userScope = getValueFromScopes(searchParams, "user");
    if (userScope) {
      result = result.filter((m) =>
        m.member.toLowerCase().includes(userScope.toLowerCase())
      );
    }

    // Status filter
    const statusScope = getValueFromScopes(searchParams, "status");
    if (statusScope === "active") {
      result = result
        .map((m) => withFilteredGrants(m, m.grants.filter(isGrantActive)))
        .filter((m) => m.grants.length > 0);
    } else if (statusScope === "expired") {
      result = result
        .map((m) =>
          withFilteredGrants(
            m,
            m.grants.filter((g) => !isGrantActive(g))
          )
        )
        .filter((m) => m.grants.length > 0);
    }

    // Database filter
    const dbScope = activeDatabaseFilter;
    if (dbScope) {
      const matchesDb = (g: ExemptionGrant) =>
        !g.databaseResources ||
        g.databaseResources.length === 0 ||
        g.databaseResources.some((r) => resourceCoversDatabase(r, dbScope));
      result = result
        .map((m) => withFilteredGrants(m, m.grants.filter(matchesDb)))
        .filter((m) => m.grants.length > 0);
    }

    return result;
  }, [
    exemptionData.members,
    searchParams,
    activeDatabaseFilter,
    withFilteredGrants,
  ]);

  const selectedMemberData = useMemo(
    () => filteredMembers.find((m) => m.member === selectedMemberKey),
    [filteredMembers, selectedMemberKey]
  );

  // Auto-select first member in wide mode
  useEffect(() => {
    if (isWide && filteredMembers.length > 0) {
      if (
        !selectedMemberKey ||
        !filteredMembers.some((m) => m.member === selectedMemberKey)
      ) {
        setSelectedMemberKey(filteredMembers[0].member);
      }
    }
  }, [isWide, filteredMembers, selectedMemberKey]);

  const handleGrantClick = useCallback(() => {
    if (!hasSensitiveDataFeature) {
      setShowFeatureModal(true);
      return;
    }
    router.push({ name: PROJECT_V1_ROUTE_MASKING_EXEMPTION_CREATE });
  }, [hasSensitiveDataFeature]);

  const stripMemberPrefix = (raw: string): string => {
    const idx = raw.indexOf(":");
    return idx >= 0 ? raw.substring(idx + 1) : raw;
  };

  const handleRevoke = useCallback(
    (member: ExemptionMember, grant: ExemptionGrant, anchor: HTMLElement) => {
      if (
        !hasPermission ||
        exemptionData.loading ||
        !exemptionData.evidence ||
        exemptionData.evidence.projectName !== projectName
      )
        return;
      setRevokeConfirm({
        member,
        grant,
        anchor,
        evidence: exemptionData.evidence,
      });
    },
    [hasPermission, exemptionData.loading, exemptionData.evidence, projectName]
  );

  const confirmRevoke = useCallback(async () => {
    if (!revokeConfirm) return false;
    const target = revokeConfirm;
    const success = await exemptionData.revokeGrant(
      target.member,
      target.grant,
      target.evidence
    );
    if (!success) return false;
    setRevokeConfirm((current) => (current === target ? null : current));
  }, [revokeConfirm, exemptionData]);

  // Scope options for advanced search
  const searchDatabases = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      if (!project || !hasProjectPermissionV2(project, "bb.databases.list")) {
        return [];
      }
      const result = await useAppStore.getState().fetchDatabases({
        parent: projectName,
        pageSize: getDefaultPagination(),
        filter: keyword ? { query: keyword } : undefined,
      });
      return result.databases.map((db) => {
        const { databaseName: dbName } = extractDatabaseResourceName(db.name);
        return {
          value: db.name,
          keywords: [dbName, db.name],
          custom: true,
          render: () => (
            <span className="inline-flex items-center gap-x-1">
              <span>{dbName}</span>
            </span>
          ),
        };
      });
    },
    [projectName, project]
  );

  const searchUsers = useCallback(
    async (keyword: string): Promise<ValueOption[]> => {
      const result = await listUsers({
        pageSize: getDefaultPagination(),
        filter: keyword ? { query: keyword } : undefined,
      });
      return result.users.map((u) => ({
        value: u.email,
        keywords: [u.email, u.title],
        custom: true,
        render: () => (
          <span className="inline-flex items-center gap-x-1.5">
            <span
              className="size-5 rounded-full text-accent-text text-xs flex items-center justify-center shrink-0"
              style={{
                backgroundColor: `hsl(${Math.abs(hashString(u.title)) % 360}, 55%, 55%)`,
              }}
            >
              {u.title.charAt(0).toUpperCase()}
            </span>
            <span>{u.title}</span>
            {currentUser && u.name === currentUser.name && (
              <span className="inline-flex items-center rounded-xs border border-transparent bg-success/10 px-1.5 py-0.5 text-xs text-success">
                {t("common.you")}
              </span>
            )}
            <span className="text-control-light">{u.email}</span>
          </span>
        ),
      }));
    },
    [listUsers, currentUser, t]
  );

  const scopeOptions: ScopeOption[] = useMemo(
    () => [
      {
        id: "database",
        title: t("common.database"),
        description: t("issue.advanced-search.scope.database.description"),
        onSearch: searchDatabases,
      },
      {
        id: "user",
        title: t("common.users"),
        description: t("issue.advanced-search.scope.user.description"),
        onSearch: searchUsers,
      },
      {
        id: "status",
        title: t("common.status"),
        description: t(
          "project.masking-exemption.advanced-search.scope.status.description"
        ),
        options: [
          {
            value: "active",
            keywords: ["active"],
            render: () => <span>{t("common.active")}</span>,
          },
          {
            value: "expired",
            keywords: ["expired"],
            render: () => <span>{t("sql-editor.expired")}</span>,
          },
        ],
      },
    ],
    [t, searchDatabases, searchUsers]
  );

  // Preset tabs
  const presets = useMemo(
    () => [
      { id: "active", label: t("common.active") },
      { id: "expired", label: t("sql-editor.expired") },
      { id: "all", label: t("common.all") },
    ],
    [t]
  );

  const activePreset = useMemo(() => {
    const status = getValueFromScopes(searchParams, "status");
    return status || "all";
  }, [searchParams]);

  const selectPreset = useCallback(
    (id: string) => {
      const newScopes = searchParams.scopes.filter((s) => s.id !== "status");
      if (id !== "all") {
        newScopes.push({ id: "status", value: id });
      }
      setSearchParams({ ...searchParams, scopes: newScopes });
    },
    [searchParams]
  );

  return (
    <div className="flex flex-col">
      <div className="px-4 py-3">
        <div className="mb-2">
          <FeatureAttention feature={PlanFeature.FEATURE_DATA_MASKING} />
        </div>
        <div className="mb-2 flex flex-wrap items-center gap-2">
          <div className="w-full min-w-0 md:flex-1 md:basis-64">
            <AdvancedSearch
              params={searchParams}
              onParamsChange={setSearchParams}
              scopeOptions={scopeOptions}
              placeholder={t("issue.advanced-search.filter")}
            />
          </div>
          <div className="ml-auto flex flex-wrap items-center gap-2">
            <AgentPageHelpButton />
            <Button onClick={handleGrantClick} disabled={!hasCreatePermission}>
              <FeatureBadge
                feature={PlanFeature.FEATURE_DATA_MASKING}
                clickable={false}
                className="text-inherit"
                fallback={<ShieldCheck className="size-4" />}
              />
              {t("project.masking-exemption.grant-exemption")}
            </Button>
          </div>
        </div>

        {/* Preset tabs */}
        <SectionTabs
          value={activePreset}
          onValueChange={selectPreset}
          items={presets.map(({ id, label }) => ({ value: id, label }))}
        />
      </div>

      {exemptionData.error && (
        <div className="px-4 pb-3">
          <Alert
            variant="error"
            title={t("common.failed")}
            description={exemptionData.error.message || undefined}
            actions={
              <AlertActions>
                <AlertRetryButton onClick={() => void exemptionData.retry()}>
                  {t("common.retry")}
                </AlertRetryButton>
              </AlertActions>
            }
          />
        </div>
      )}

      {/* Wide view: side-by-side */}
      {exemptionData.error &&
      exemptionData.members.length === 0 ? null : isWide &&
        filteredMembers.length > 0 ? (
        <div className="flex" style={{ height: "calc(100vh - 11rem)" }}>
          <ExemptionMemberList
            className="w-[360px] shrink-0 border-r border-block-border overflow-y-auto"
            members={filteredMembers}
            disabled={!hasPermission || !exemptionData.evidence}
            loading={exemptionData.loading}
            selectedMemberKey={selectedMemberKey}
            onSelect={setSelectedMemberKey}
            onRevoke={handleRevoke}
          />
          <div className="flex-1 min-w-0 overflow-y-auto">
            {!exemptionData.loading && selectedMemberData ? (
              <ExemptionDetailPanel
                member={selectedMemberData}
                disabled={!hasPermission || !exemptionData.evidence}
                showDatabaseLink={showDatabaseLink}
                databaseFilter={activeDatabaseFilter}
                onRevoke={(grant, anchor) =>
                  handleRevoke(selectedMemberData, grant, anchor)
                }
              />
            ) : !exemptionData.loading ? (
              <div className="flex items-center justify-center h-full text-control-placeholder text-sm">
                {t("project.masking-exemption.no-exemptions")}
              </div>
            ) : null}
          </div>
        </div>
      ) : (
        /* Narrow view: expandable list */
        <ExemptionMemberList
          members={filteredMembers}
          disabled={!hasPermission || !exemptionData.evidence}
          loading={exemptionData.loading}
          expandable
          showDatabaseLink={showDatabaseLink}
          databaseFilter={activeDatabaseFilter}
          onRevoke={handleRevoke}
        />
      )}

      {/* Feature paywall — uses the shared `FeatureModal` so the title,
          description, plan info, and CTAs come from the subscription
          dynamic content instead of a one-off Dialog. */}
      <FeatureModal
        open={showFeatureModal}
        feature={PlanFeature.FEATURE_DATA_MASKING}
        onOpenChange={setShowFeatureModal}
      />

      <ConfirmationPopover
        failureTitle={t("common.failed")}
        key={projectName}
        anchor={revokeConfirm?.anchor}
        open={
          revokeConfirm !== null &&
          revokeConfirm.evidence.projectName === projectName &&
          revokeConfirm.evidence === exemptionData.evidence &&
          !exemptionData.loading
        }
        onOpenChange={(open) => {
          if (!open) setRevokeConfirm(null);
        }}
        title={
          revokeConfirm
            ? t("project.masking-exemption.revoke-exemption-title", {
                member: stripMemberPrefix(revokeConfirm.member.member),
              })
            : ""
        }
        description={
          revokeConfirm ? generateGrantTitle(revokeConfirm.grant) : ""
        }
        confirmLabel={t("common.revoke")}
        onConfirm={confirmRevoke}
      />
    </div>
  );
}

// ============================================================
// useExemptionData
// ============================================================

function getAccessUsers(
  exemption: MaskingExemptionPolicy_Exemption,
  condition: ConditionExpression | undefined
): AccessUser[] {
  const expression = exemption.condition?.expression ?? "";
  const description = exemption.condition?.description ?? "";
  const expirationTimestamp = parseExpirationTimestamp(expression);
  const conditionExpression = getConditionExpression(expression);

  return exemption.members.map((member) => ({
    type: member.startsWith(groupBindingPrefix)
      ? ("group" as const)
      : ("user" as const),
    member,
    expirationTimestamp,
    rawExpression: expression,
    description,
    databaseResources: condition?.databaseResources,
    conditionExpression,
  }));
}

function rebuildExemptions(accessList: AccessUser[]) {
  const expressionsMap = new Map<
    string,
    { description: string; members: string[] }
  >();

  for (const accessUser of accessList) {
    const expressions = accessUser.rawExpression.split(" && ").filter((e) => e);
    const index = expressions.findIndex((exp) =>
      exp.startsWith("request.time")
    );
    if (index >= 0) {
      if (!accessUser.expirationTimestamp) {
        expressions.splice(index, 1);
      } else {
        expressions[index] = `request.time < timestamp("${new Date(
          accessUser.expirationTimestamp
        ).toISOString()}")`;
      }
    } else if (accessUser.expirationTimestamp) {
      expressions.push(
        `request.time < timestamp("${new Date(
          accessUser.expirationTimestamp
        ).toISOString()}")`
      );
    }
    const finalExpression = expressions.join(" && ");
    if (!expressionsMap.has(finalExpression)) {
      expressionsMap.set(finalExpression, {
        description: accessUser.description,
        members: [],
      });
    }
    expressionsMap.get(finalExpression)!.members.push(accessUser.member);
  }

  const exemptions = [];
  for (const [expression, { description, members }] of expressionsMap) {
    exemptions.push({
      members,
      condition: create(ExprSchema, { description, expression }),
    });
  }
  return exemptions;
}

function useExemptionData(projectName: string) {
  const { t } = useTranslation();
  const batchGetOrFetchGroups = useAppStore(
    (state) => state.batchGetOrFetchGroups
  );

  // Ensure classification config is loaded
  useEffect(() => {
    useAppStore
      .getState()
      .getOrFetchSettingByName(Setting_SettingName.DATA_CLASSIFICATION, true);
  }, []);

  const [evidence, setEvidence] = useState<ExemptionEvidence | null>(null);
  const [error, setError] = useState<{
    projectName: string;
    message: string;
  } | null>(null);
  const [loading, setLoading] = useState(true);
  const processingRef = useRef(false);
  const fetchGenRef = useRef(0);
  const projectNameRef = useRef(projectName);
  projectNameRef.current = projectName;
  // A confirmation can use only the exact loaded list it displayed.
  const evidenceRef = useRef(evidence);
  const loadingRef = useRef(true);

  // Fetch policy and parse exemptions
  const fetchData = useCallback(async () => {
    if (projectNameRef.current !== projectName) return;
    setLoading(true);
    setError(null);
    loadingRef.current = true;
    evidenceRef.current = null;
    const generation = ++fetchGenRef.current;
    const isCurrent = () =>
      generation === fetchGenRef.current &&
      projectNameRef.current === projectName;

    try {
      const pol = await useAppStore.getState().fetchPolicyByParentAndType({
        parentPath: projectName,
        policyType: PolicyType.MASKING_EXEMPTION,
        refresh: true,
      });

      if (!isCurrent()) return;

      if (pol === undefined) {
        setError({ projectName, message: "" });
        return;
      }

      if (!pol || pol.policy?.case !== "maskingExemptionPolicy") {
        const next = { projectName, accessList: [] };
        evidenceRef.current = next;
        setEvidence(next);
        loadingRef.current = false;
        return;
      }

      const { exemptions } = pol.policy.value;
      const expressionList = exemptions.map((e) =>
        e.condition?.expression ? e.condition.expression : "true"
      );
      const conditionList = await batchConvertFromCELString(expressionList);

      if (!isCurrent()) return;

      await batchGetOrFetchGroups(
        exemptions
          .flatMap((exemption) => exemption.members)
          .filter((member) => member.startsWith(groupBindingPrefix))
      );

      const memberMap = new Map<string, AccessUser>();
      for (let i = 0; i < exemptions.length; i++) {
        const exemption = exemptions[i];
        const condition = conditionList[i];
        const expr = exemption.condition?.expression ?? "";
        const desc = exemption.condition?.description ?? "";
        for (const item of getAccessUsers(exemption, condition)) {
          const uniqueKey = `${item.member}:${expr}.${desc}:${i}`;
          memberMap.set(uniqueKey, item);
        }
      }

      if (!isCurrent()) return;

      const next = { projectName, accessList: [...memberMap.values()] };
      evidenceRef.current = next;
      setEvidence(next);
      loadingRef.current = false;
    } catch (error) {
      if (isCurrent()) {
        setError({
          projectName,
          message: error instanceof Error ? error.message : String(error),
        });
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: `${error}`,
        });
      }
    } finally {
      if (isCurrent()) {
        loadingRef.current = false;
        setLoading(false);
      }
    }
  }, [projectName, batchGetOrFetchGroups]);

  useEffect(() => {
    void fetchData();
    return () => {
      fetchGenRef.current++;
    };
  }, [fetchData]);

  // Subscribe to policy changes in the store to re-fetch.
  // Track the number of exemptions so we detect content changes,
  // not just the policy case discriminator which is always the same.
  const policyExemptionCount = useAppStore((s) => {
    const pol = s.getPolicyByParentAndType({
      parentPath: projectName,
      policyType: PolicyType.MASKING_EXEMPTION,
    });
    if (pol?.policy?.case === "maskingExemptionPolicy") {
      return pol.policy.value.exemptions.length;
    }
    return -1;
  });

  // Re-fetch when policy changes (e.g. after revoke from another tab/action)
  const policyCountRef = useRef(policyExemptionCount);
  useEffect(() => {
    // Skip initial mount — fetchData already runs from the effect above.
    // Only re-fetch when the store's exemption count actually changes.
    if (
      fetchGenRef.current > 0 &&
      policyCountRef.current !== policyExemptionCount
    ) {
      policyCountRef.current = policyExemptionCount;
      fetchData();
    }
  }, [policyExemptionCount, fetchData]);

  const members = useMemo<ExemptionMember[]>(
    () =>
      groupByMember(
        evidence?.projectName === projectName ? evidence.accessList : []
      ),
    [evidence, projectName]
  );

  const revokeGrant = useCallback(
    async (
      member: ExemptionMember,
      grant: ExemptionGrant,
      source: ExemptionEvidence
    ) => {
      const isCurrent = () => {
        const project = useAppStore
          .getState()
          .getProjectByName(source.projectName);
        return (
          !loadingRef.current &&
          projectNameRef.current === source.projectName &&
          projectName === source.projectName &&
          evidenceRef.current === source &&
          !!project &&
          hasProjectPermissionV2(
            project,
            "bb.policies.updateMaskingExemptionPolicy"
          )
        );
      };
      if (processingRef.current || !isCurrent()) return false;
      processingRef.current = true;

      const currentList = [...source.accessList];
      const idx = currentList.findIndex(
        (a) =>
          a.member === member.member &&
          a.rawExpression === grant.rawExpression &&
          (a.description || "") === grant.description
      );
      if (idx < 0) {
        processingRef.current = false;
        return false;
      }
      currentList.splice(idx, 1);

      try {
        // Rebuild and save policy first; only update UI state on success.
        const pol = await useAppStore
          .getState()
          .getOrFetchPolicyByParentAndType({
            parentPath: source.projectName,
            policyType: PolicyType.MASKING_EXEMPTION,
          });
        if (!pol || !isCurrent()) return false;
        await useAppStore.getState().upsertPolicy({
          parentPath: source.projectName,
          policy: {
            ...pol,
            policy: {
              case: "maskingExemptionPolicy",
              value: create(MaskingExemptionPolicySchema, {
                exemptions: rebuildExemptions(currentList),
              }),
            },
          },
        });
        if (!isCurrent()) return true;
        const next = {
          projectName: source.projectName,
          accessList: currentList,
        };
        evidenceRef.current = next;
        setEvidence(next);
        pushNotification({
          module: "bytebase",
          style: "SUCCESS",
          title: t("common.updated"),
        });
        return true;
      } catch (error) {
        pushNotification({
          module: "bytebase",
          style: "CRITICAL",
          title: `${error}`,
        });
        throw error;
      } finally {
        processingRef.current = false;
      }
    },
    [projectName, t]
  );

  const currentError = error?.projectName === projectName ? error : null;
  return {
    members,
    loading:
      loading ||
      loadingRef.current ||
      (!currentError && evidence?.projectName !== projectName),
    error: currentError,
    retry: () => {
      if (!loadingRef.current) return fetchData();
    },
    evidence:
      evidence?.projectName === projectName && evidenceRef.current === evidence
        ? evidence
        : null,
    revokeGrant,
  };
}

// ============================================================
// ExemptionMemberList
// ============================================================

function ExemptionMemberList({
  className,
  members,
  disabled,
  loading = false,
  expandable = false,
  showDatabaseLink = true,
  databaseFilter,
  selectedMemberKey,
  onSelect,
  onRevoke,
}: {
  className?: string;
  members: ExemptionMember[];
  disabled: boolean;
  loading?: boolean;
  expandable?: boolean;
  showDatabaseLink?: boolean;
  databaseFilter?: string;
  selectedMemberKey?: string;
  onSelect?: (key: string) => void;
  onRevoke: (
    member: ExemptionMember,
    grant: ExemptionGrant,
    anchor: HTMLElement
  ) => void;
}) {
  const { t } = useTranslation();
  const [expandedMemberKey, setExpandedMemberKey] = useState("");

  if (loading) {
    return (
      <div className={cn("overflow-y-auto", className)}>
        <div className="flex items-center justify-center py-12">
          <div className="animate-spin rounded-full size-5 border-2 border-control border-t-transparent" />
        </div>
      </div>
    );
  }

  if (members.length === 0) {
    return (
      <div className={cn("overflow-y-auto", className)}>
        <div className="flex items-center justify-center py-12 text-control-placeholder text-sm">
          {t("project.masking-exemption.no-exemptions")}
        </div>
      </div>
    );
  }

  return (
    <div className={cn("overflow-y-auto", className)}>
      <div className="divide-y divide-block-border">
        {members.map((member) => (
          <div key={member.member}>
            <ExemptionMemberItem
              member={member}
              selected={!expandable && selectedMemberKey === member.member}
              expandable={expandable}
              expanded={expandable && expandedMemberKey === member.member}
              onSelect={() => onSelect?.(member.member)}
              onToggle={() =>
                setExpandedMemberKey(
                  expandedMemberKey === member.member ? "" : member.member
                )
              }
            />
            {/* Inline detail panel in narrow/expandable mode */}
            {expandable && expandedMemberKey === member.member && (
              <div className="border-t border-b border-block-border">
                <ExemptionDetailPanel
                  member={member}
                  disabled={disabled}
                  showDatabaseLink={showDatabaseLink}
                  databaseFilter={databaseFilter}
                  onRevoke={(grant, anchor) => onRevoke(member, grant, anchor)}
                />
              </div>
            )}
          </div>
        ))}
      </div>
    </div>
  );
}

// ============================================================
// ExemptionMemberItem
// ============================================================

function ExemptionMemberItem({
  member,
  selected = false,
  expanded = false,
  expandable = false,
  onSelect,
  onToggle,
}: {
  member: ExemptionMember;
  selected?: boolean;
  expanded?: boolean;
  expandable?: boolean;
  onSelect: () => void;
  onToggle: () => void;
}) {
  const { t } = useTranslation();

  const displayName = useMemo(() => {
    const raw = member.member;
    const idx = raw.indexOf(":");
    return idx >= 0 ? raw.substring(idx + 1) : raw;
  }, [member.member]);

  const isServiceAccount = member.member.startsWith(
    serviceAccountBindingPrefix
  );
  const isWorkloadIdentity = member.member.startsWith(
    workloadIdentityBindingPrefix
  );

  const scopeSummary = useMemo(() => {
    return generateMemberScopeSummary(t, member.grants, member.databaseNames);
  }, [member, t]);

  const handleClick = () => {
    if (expandable) {
      onToggle();
    } else {
      onSelect();
    }
  };

  // Simple avatar
  const avatarLetter = displayName.charAt(0).toUpperCase();

  return (
    <Button
      appearance="ghost"
      type="button"
      aria-pressed={expandable ? undefined : selected}
      aria-expanded={expandable ? expanded : undefined}
      data-testid="exemption-member-item"
      className={cn(
        "flex h-auto w-full justify-start text-left text-main font-normal items-center gap-x-3 px-3 py-2.5 cursor-pointer rounded-xs transition-colors",
        selected ? "bg-accent/5" : "hover:bg-control-bg"
      )}
      onClick={handleClick}
    >
      {/* Chevron for expandable mode */}
      {expandable && (
        <ChevronRight
          className={cn(
            "size-4 shrink-0 text-control-placeholder transition-transform",
            expanded && "rotate-90"
          )}
        />
      )}

      {/* Avatar */}
      <span
        aria-hidden="true"
        className="size-8 rounded-full flex items-center justify-center text-accent-text text-sm font-medium shrink-0"
        style={{
          backgroundColor: `hsl(${Math.abs(hashString(displayName)) % 360}, 55%, 55%)`,
        }}
      >
        {avatarLetter}
      </span>

      {/* Content */}
      <span className="flex-1 min-w-0">
        <span className="flex items-center gap-x-1.5">
          <span className="font-medium text-sm truncate">{displayName}</span>
          {member.type === "group" && (
            <span className="inline-flex items-center rounded-xs border border-control-border bg-background px-1.5 py-0.5 text-xs">
              {t("common.groups")}
            </span>
          )}
          {isServiceAccount && (
            <span className="inline-flex items-center rounded-xs border border-accent/30 bg-accent/5 px-1.5 py-0.5 text-xs text-accent whitespace-nowrap shrink-0">
              {t("settings.members.service-account")}
            </span>
          )}
          {isWorkloadIdentity && (
            <span className="inline-flex items-center rounded-xs border border-accent/30 bg-accent/5 px-1.5 py-0.5 text-xs text-accent whitespace-nowrap shrink-0">
              {t("settings.members.workload-identity")}
            </span>
          )}
        </span>
        <span className="block text-xs text-control-light truncate mt-0.5">
          {scopeSummary}
        </span>
      </span>
    </Button>
  );
}

// ============================================================
// ExemptionDetailPanel
// ============================================================

function ExemptionDetailPanel({
  member,
  disabled,
  showDatabaseLink = true,
  databaseFilter,
  onRevoke,
}: {
  member: ExemptionMember;
  disabled: boolean;
  showDatabaseLink?: boolean;
  databaseFilter?: string;
  onRevoke: (grant: ExemptionGrant, anchor: HTMLElement) => void;
}) {
  const { t } = useTranslation();

  const userEmail = useMemo(
    () => extractUserEmail(member.member),
    [member.member]
  );

  const group = useAppStore((state) =>
    member.member.startsWith(groupBindingPrefix)
      ? state.getGroupByIdentifier(member.member)
      : undefined
  );

  const grantMatchesFilter = (grant: ExemptionGrant): boolean => {
    if (!databaseFilter) return false;
    return (
      grant.databaseResources?.some((r) =>
        resourceCoversDatabase(r, databaseFilter)
      ) ?? false
    );
  };

  const shouldExpand = (idx: number): boolean => {
    const grant = member.grants[idx];
    if (databaseFilter && grantMatchesFilter(grant)) {
      return true;
    }
    if (member.grants.length >= 3) {
      return idx === 0;
    }
    return true;
  };

  return (
    <div className="flex flex-col">
      {/* Header */}
      <div className="px-4 pt-3 pb-1">
        <div className="flex items-center gap-x-2">
          {member.type === "group" ? (
            <span className="font-medium">{group?.title ?? member.member}</span>
          ) : member.member.startsWith(serviceAccountBindingPrefix) ||
            member.member.startsWith(workloadIdentityBindingPrefix) ? (
            <span className="font-medium">{userEmail}</span>
          ) : (
            <UserHoverCard email={userEmail}>
              <span className="font-medium">{userEmail}</span>
            </UserHoverCard>
          )}
        </div>
        <div className="mt-1 text-sm textinfolabel">
          {member.grants.length}{" "}
          {t("project.masking-exemption.self").toLowerCase()}
        </div>
      </div>

      {/* Grants as cards */}
      <div className="flex flex-col gap-y-3 px-4 pb-4">
        {member.grants.map((grant, idx) => (
          <div
            key={grant.id}
            data-testid="exemption-grant-card"
            className="border border-block-border rounded-sm overflow-hidden"
          >
            <ExemptionGrantSection
              grant={grant}
              disabled={disabled}
              showDatabaseLink={showDatabaseLink}
              defaultExpanded={shouldExpand(idx)}
              onRevoke={(anchor) => onRevoke(grant, anchor)}
            />
          </div>
        ))}
      </div>
    </div>
  );
}

// ============================================================
// ExemptionGrantSection
// ============================================================

function ExemptionGrantSection({
  grant,
  disabled,
  showDatabaseLink = true,
  defaultExpanded = true,
  onRevoke,
}: {
  grant: ExemptionGrant;
  disabled: boolean;
  showDatabaseLink?: boolean;
  defaultExpanded?: boolean;
  onRevoke: (anchor: HTMLElement) => void;
}) {
  const { t } = useTranslation();
  const [expanded, setExpanded] = useState(defaultExpanded);
  const [showRawCondition, setShowRawCondition] = useState(false);

  const title = useMemo(() => generateGrantTitle(grant), [grant]);

  const daysLeft = useTimeReading(
    daysLeftReading,
    grant.expirationTimestamp || undefined
  );

  return (
    <div>
      {/* Header */}
      <div
        data-testid="exemption-grant-header"
        className="flex items-center justify-between px-4 py-2 cursor-pointer select-none"
        onClick={() => setExpanded(!expanded)}
      >
        <div className="flex items-center gap-x-3">
          <ChevronRight
            className={cn(
              "size-4 shrink-0 text-control-placeholder transition-transform",
              expanded && "rotate-90"
            )}
          />
          <span className="font-medium text-sm">{title}</span>
          {/* No reading means no expiry: zero is this API's "never". */}
          {!daysLeft ? (
            <span className="text-xs font-medium text-warning">
              {t("settings.sensitive-data.never-expires")}
            </span>
          ) : daysLeft.kind === "passed" ? (
            <>
              <HumanizeTs
                className="text-xs text-control-light line-through"
                mode="operational"
                tsMs={grant.expirationTimestamp}
              />
              <span className="text-xs text-control-light">
                ({t("sql-editor.expired")})
              </span>
            </>
          ) : (
            <>
              <span className="text-xs font-medium text-info">
                {daysLeft.kind === "days"
                  ? t("project.masking-exemption.expires-in-days", {
                      days: daysLeft.days,
                      count: daysLeft.days,
                    })
                  : t("project.masking-exemption.expires-today")}
              </span>
              <span className="text-xs text-control-light">
                (
                <HumanizeTs
                  mode="operational"
                  tsMs={grant.expirationTimestamp}
                />
                )
              </span>
            </>
          )}
        </div>
        <Button
          appearance="secondary"
          size="sm"
          className="text-error"
          disabled={disabled}
          onClick={(e) => {
            e.stopPropagation();
            onRevoke(e.currentTarget);
          }}
        >
          {t("common.revoke")}
        </Button>
      </div>

      {/* Content */}
      {expanded && (
        <div className="px-4 pb-4">
          {/* Reason */}
          <div className="mb-3 text-sm border-l-2 border-control-border pl-3 py-1 textinfolabel">
            <span className="font-medium text-control-light">
              {t("common.reason")}:
            </span>{" "}
            {grant.description || t("project.masking-exemption.no-reason")}
          </div>

          {grant.databaseResources === undefined ? (
            <div className="flex flex-col gap-1 text-sm">
              <span className="font-medium">{t("cel.condition.self")}</span>
              <pre className="whitespace-pre-wrap break-all rounded-xs border border-block-border bg-control-bg px-3 py-2 font-mono text-compact">
                {grant.rawExpression}
              </pre>
            </div>
          ) : grant.databaseResources.length > 0 ? (
            <ExemptionResourceTable
              databaseResources={grant.databaseResources}
              classificationLevel={grant.classificationLevel}
              showDatabaseLink={showDatabaseLink}
            />
          ) : (
            <ExemptionLevelCard
              classificationLevel={grant.classificationLevel}
            />
          )}

          {grant.databaseResources !== undefined &&
            grant.conditionExpression && (
              <div className="mt-3 text-sm">
                <Button
                  aria-expanded={showRawCondition}
                  appearance="link"
                  className="h-auto px-0"
                  onClick={() => setShowRawCondition((show) => !show)}
                  size="sm"
                  type="button"
                >
                  {showRawCondition
                    ? t("project.masking-exemption.hide-raw-cel-condition")
                    : t("project.masking-exemption.show-raw-cel-condition")}
                </Button>
                {showRawCondition && (
                  <pre className="mt-1 whitespace-pre-wrap break-all rounded-xs border border-block-border bg-control-bg px-3 py-2 font-mono text-compact">
                    {grant.conditionExpression}
                  </pre>
                )}
              </div>
            )}
        </div>
      )}
    </div>
  );
}

// ============================================================
// ExemptionResourceTable
// ============================================================

function ExemptionResourceTable({
  databaseResources,
  classificationLevel,
  showDatabaseLink = true,
}: {
  databaseResources: DatabaseResource[];
  classificationLevel?: ClassificationLevel;
  showDatabaseLink?: boolean;
}) {
  const { t } = useTranslation();

  const isSentinel = (value: string): boolean => value === "" || value === "-1";

  return (
    <div className="overflow-x-auto">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="whitespace-nowrap">
              {t("common.instance")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("common.database")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("common.schema")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("common.table")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("database.columns")}
            </TableHead>
            <TableHead className="whitespace-nowrap">
              {t("common.classification-level")}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody striped={false}>
          {databaseResources.map((resource, idx) => {
            const { instanceName, databaseName } = extractDatabaseResourceName(
              resource.databaseFullName
            );
            return (
              <TableRow key={idx}>
                <TableCell className="text-control-light whitespace-nowrap">
                  {isSentinel(instanceName) ? t("database.all") : instanceName}
                </TableCell>
                <TableCell className="whitespace-nowrap">
                  {isSentinel(databaseName) ? (
                    <span className="text-control-placeholder">
                      {t("database.all")}
                    </span>
                  ) : showDatabaseLink ? (
                    <RouterLink
                      to={
                        resource.databaseFullName.startsWith("/")
                          ? resource.databaseFullName
                          : `/${resource.databaseFullName}`
                      }
                      className="normal-link cursor-pointer"
                    >
                      {databaseName}
                    </RouterLink>
                  ) : (
                    <span className="text-control-light">{databaseName}</span>
                  )}
                </TableCell>
                <TableCell className="text-control-light whitespace-nowrap">
                  {resource.schema || "-"}
                </TableCell>
                <TableCell className="text-control-light whitespace-nowrap">
                  {resource.table || "-"}
                </TableCell>
                <TableCell>
                  {resource.columns && resource.columns.length > 0
                    ? resource.columns.join(", ")
                    : "-"}
                </TableCell>
                <TableCell>
                  <LevelBadge
                    level={classificationLevel?.value}
                    operator={classificationLevel?.operator}
                    noLimit={!classificationLevel}
                  />
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}

// ============================================================
// ExemptionLevelCard
// ============================================================

function ExemptionLevelCard({
  classificationLevel,
}: {
  classificationLevel?: ClassificationLevel;
}) {
  const { t } = useTranslation();

  return (
    <div className="flex items-center gap-x-6 px-4 py-3 bg-control-bg rounded-xs border border-block-border">
      <div className="flex items-center gap-x-2">
        <span className="textinfolabel font-medium uppercase text-xs">
          {t("common.scope")}
        </span>
        <span className="rounded-xs border border-success/20 bg-success/10 px-1.5 py-0.5 text-xs text-success">
          {t("database.all")}
        </span>
      </div>
      <div className="flex items-center gap-x-2">
        <span className="textinfolabel font-medium uppercase text-xs">
          {t("common.classification-level")}
        </span>
        <LevelBadge
          level={classificationLevel?.value}
          operator={classificationLevel?.operator}
          noLimit={!classificationLevel}
        />
      </div>
    </div>
  );
}

// ============================================================
// LevelBadge
// ============================================================

function LevelBadge({
  level,
  operator = "<=",
  noLimit = false,
}: {
  level?: number;
  operator?: string;
  noLimit?: boolean;
}) {
  const { t } = useTranslation();
  const settingsByName = useAppStore((s) => s.settingsByName);

  const levelTitle = useMemo(() => {
    if (level === undefined) return undefined;
    void settingsByName;
    const config = useAppStore.getState().classification()[0];
    return config?.levels?.find((l: { level: number }) => l.level === level)
      ?.title;
  }, [level, settingsByName]);

  const label = useMemo(() => {
    if (noLimit || level === undefined)
      return t("project.masking-exemption.all-levels");
    const op = operatorDisplayLabel(operator);
    return levelTitle ? `${op} ${level} (${levelTitle})` : `${op} ${level}`;
  }, [noLimit, level, operator, levelTitle, t]);

  const colorClass = useMemo(() => {
    if (noLimit || level === undefined) {
      return "bg-control-bg-hover text-control-light";
    }
    const idx = Math.min(
      level - 1,
      classificationLevelBackgroundClasses.length - 1
    );
    const bg =
      classificationLevelBackgroundClasses[Math.max(0, idx)] ??
      "bg-control-bg-hover";
    return level >= 4 ? `${bg} text-accent-text` : bg;
  }, [noLimit, level]);

  return (
    <span
      className={cn(
        "px-1 py-0.5 rounded-xs text-xs whitespace-nowrap",
        colorClass
      )}
    >
      {label}
    </span>
  );
}

// ============================================================
// Utilities
// ============================================================

function hashString(str: string): number {
  let hash = 0;
  for (let i = 0; i < str.length; i++) {
    hash = (hash << 5) - hash + str.charCodeAt(i);
    hash |= 0;
  }
  return hash;
}
