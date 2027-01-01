import {
  ArrowUpRight,
  Building2,
  ChevronRight,
  Folder,
  Repeat2,
} from "lucide-react";
import type { ComponentProps, ReactNode } from "react";
import {
  createContext,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useTranslation } from "react-i18next";
import ReactMarkdown, { type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";
import { router } from "@/app/router";
import {
  PROJECT_V1_ROUTE_DATABASE_DETAIL,
  PROJECT_V1_ROUTE_ISSUE_DETAIL,
  PROJECT_V1_ROUTE_PLAN_DETAIL,
} from "@/app/router/handles";
import { HumanizeTs } from "@/components/HumanizeTs";
import { RouterLink } from "@/components/RouterLink";
import { Alert, AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from "@/components/ui/collapsible";
import { CopyButton } from "@/components/ui/copy-button";
import { IconButton } from "@/components/ui/icon-button";
import { agentControlIconSize } from "@/components/ui/styles.stylex";
import { Table } from "@/components/ui/table";
import { useReactiveRoute } from "@/hooks/useReactiveRoute";
import {
  ExistingIssueCommentDraftError,
  IssueCommentDraftPermissionError,
  IssueCommentDraftStorageError,
  prepareIssueCommentDraftRoute,
  wasIssueCommentDraftDelivered,
} from "@/lib/issueCommentDraft";
import { dispatchAgentPlanDraftToCurrentPlan } from "@/lib/plan/agentDraftHandoff";
import { projectNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import {
  ACCESS_GRANT_DRAFT_QUERY_KEY,
  wasDeniedQueryRequestDraftDelivered,
} from "@/modules/sql-editor/model/accessGrantDraft";
import { useAppStore } from "@/stores/app";
import { extractDatabaseResourceName } from "@/utils/v1/database";
import {
  actionReceiptKey,
  normalizeActionReceipts,
} from "../logic/actionReceipt";
import {
  type AgentApiAttempt,
  isAgentApiAttemptUncertain,
} from "../logic/apiAttempt";
import { getAgentCompletedQueries } from "../logic/completedQueries";
import {
  type AccessGrantDraft,
  type DeniedQueryRequestDraft,
  DeniedQueryRequestDraftStorageError,
  prepareAgentDeniedQueryRequestRoute,
  validateDeniedQueryRequestDraft,
} from "../logic/deniedQueryAccess";
import {
  DraftHandoffBlockedError,
  type DraftHandoffFailure,
} from "../logic/draftHandoffError";
import { getAgentErrorSummary } from "../logic/errorDisplay";
import {
  type AgentExpressionDraftMode,
  applyAgentExpressionDraft,
  extractAgentExpressionDraft,
} from "../logic/expressionDraft";
import { resolveAgentHandoffRoute } from "../logic/handoff";
import { withDefaultAccessGrantReason } from "../logic/justInTime";
import type { LandingStarterId } from "../logic/landingStarters";
import { passiveSqlHistory } from "../logic/legacySqlMessages";
import {
  captureAgentPageHandoffContext,
  minimizeAgentAfterPageHandoff,
} from "../logic/pageHandoff";
import {
  PlanDraftStorageError,
  prepareAgentPlanDraftRoute,
} from "../logic/planDraft";
import { getQueryResponseActions } from "../logic/queryFollowUps";
import {
  formatResourceMention,
  isResourceMentionRange,
  normalizeAgentResourceReferences,
} from "../logic/resourceMention";
import {
  extractPlanDraftSQL,
  normalizeAgentResponseActions,
} from "../logic/responseActions";
import { getAgentRunContinuation } from "../logic/runCheckpoint";
import { getAgentRunFeedback } from "../logic/runFeedback";
import { supportsAgentRunRecovery } from "../logic/runOwnership";
import {
  type AgentSqlActionSource,
  bindAgentCompletedQueryActions,
  bindAgentSqlBlockActions,
  isAgentSqlActionChat,
  isAgentSqlExecutionSource,
  readAgentSqlBlocks,
} from "../logic/sqlResponse";
import { getApiMethodDescriptor } from "../logic/tools/apiMethodClass";
import type {
  AgentAnswerEvidence,
  AgentEvidence,
  AgentEvidenceReference,
  AgentHandoff,
  AgentMessage,
  AgentResourceReference,
  AgentResponseAction,
  ToolCall,
} from "../logic/types";
import { useAgentRunLeasePending } from "../logic/useAgentRunLeasePending";
import {
  selectCurrentChat,
  selectCurrentChatRequiresAIConfiguration,
  selectCurrentPendingAsk,
  selectError,
  selectLoading,
  selectMessages,
  useAgentStore,
} from "../store/agent";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentActionReceiptActions } from "./AgentActionReceiptActions";
import { AgentAIConfigurationRecovery } from "./AgentAIConfigurationRecovery";
import { AgentApiRecovery } from "./AgentApiRecovery";
import {
  AgentDraftActionControl,
  AgentDraftRetryAlert,
  useDraftRetryFocus,
} from "./AgentDraftAction";
import { AgentErrorDetails } from "./AgentErrorDetails";
import {
  AgentPrimaryAction,
  AgentPrimaryActionLink,
} from "./AgentPrimaryAction";
import { AgentQueryResult } from "./AgentQueryResult";
import { AgentSqlBlock } from "./AgentSqlBlock";
import { AgentSqlCode } from "./AgentSqlCode";
import { AgentSqlFixReviewAction } from "./AgentSqlFixReviewAction";
import { AgentSqlReviewAction } from "./AgentSqlReviewAction";
import { AgentStorageStatus } from "./AgentStorageStatus";
import { ApprovalRuleDraftButton } from "./ApprovalRuleDraftButton";
import { MaskingExemptionDraftButton } from "./MaskingExemptionDraftButton";
import { MaskingRuleDraftButton } from "./MaskingRuleDraftButton";
import { SemanticTypeDraftButton } from "./SemanticTypeDraftButton";
import { ToolCallCard } from "./ToolCallCard";
import { AgentTooltip } from "./ui/AgentTooltip";
import { useAgentDraftFailure } from "./useAgentDraftFailure";

interface AgentChatProps {
  onOpenAccessGrantDraft?: (
    draft: AccessGrantDraft,
    source: { chatId: string; messageId: string }
  ) => boolean;
  className?: string;
  contextLabel?: string;
  context?: string;
  onRetry?: () => void;
  onFreeSpaceAndRetry?: () => Promise<boolean>;
  onResend?: (messageId: string) => void;
  onRun?: (source: AgentSqlActionSource) => Promise<boolean>;
  onSelectSuggestion?: (starterId: LandingStarterId) => void;
  onContinueAction?: (
    chatId: string,
    prompt: string,
    references: AgentResourceReference[],
    followUpSourceId?: string
  ) => void;
}

const EMPTY_CHAT_STARTERS: Record<"workspace" | "project", LandingStarterId[]> =
  {
    workspace: [
      "workspace-attention",
      "workspace-recent",
      "workspace-governance",
    ],
    project: [
      "project-open-blockers",
      "project-open-recent",
      "project-propose-change",
      "project-next",
    ],
  };

const AgentCodeBlockContext = createContext(false);

interface AgentMarkdownSqlBlocks {
  positions: Map<number, ReturnType<typeof readAgentSqlBlocks>[number]>;
  sources: Map<number, AgentSqlActionSource>;
  executionReviews: AgentSqlActionSource[];
}

const AgentMarkdownSqlContext = createContext<{
  sqlBlocks?: AgentMarkdownSqlBlocks;
  completedQueries: ReturnType<typeof getAgentCompletedQueries>;
  currentChat: ReturnType<typeof selectCurrentChat>;
  workspaceName: string | null;
  onRun?: AgentChatProps["onRun"];
}>({ completedQueries: [], currentChat: null, workspaceName: null });

function AgentMarkdownPre({
  children,
  node,
}: ComponentProps<"pre"> & ExtraProps) {
  const { sqlBlocks, completedQueries, currentChat, workspaceName, onRun } =
    useContext(AgentMarkdownSqlContext);
  const start = node?.position?.start.offset;
  const block =
    start === undefined ? undefined : sqlBlocks?.positions.get(start);
  const isSqlBlock = !!block && block.end === node?.position?.end.offset;
  if (
    isSqlBlock &&
    completedQueries.some(
      (query) => query.statement.trim() === block.sql.trim()
    )
  )
    return null;
  const pre = (
    <AgentCodeBlockContext.Provider value={true}>
      <pre
        className={cn(
          "max-w-full overflow-x-auto p-2 text-compact whitespace-pre",
          isSqlBlock
            ? "m-0 bg-background"
            : "my-1 rounded-xs bg-control-bg-hover"
        )}
      >
        {children}
      </pre>
    </AgentCodeBlockContext.Provider>
  );
  if (!block || block.end !== node?.position?.end.offset) return pre;
  const source = sqlBlocks?.sources.get(block.blockIndex);
  const boundSource =
    source &&
    currentChat &&
    source.chatId === currentChat.id &&
    isAgentSqlActionChat(currentChat, source.snapshot, workspaceName)
      ? source
      : undefined;
  return (
    <AgentSqlBlock
      key={
        source
          ? `${source.chatId}:${source.messageId}:${source.blockIndex}:${source.sourceHash}`
          : block.sql
      }
      sql={block.sql}
      source={boundSource}
      proposalNumber={
        boundSource &&
        isAgentSqlExecutionSource(boundSource) &&
        (sqlBlocks?.executionReviews.length ?? 0) > 1
          ? boundSource.blockIndex + 1
          : undefined
      }
      onRun={onRun}
    >
      {pre}
    </AgentSqlBlock>
  );
}

function AgentMarkdownCode({ children, className }: ComponentProps<"code">) {
  const block = useContext(AgentCodeBlockContext);
  const codeClassName = cn(
    "font-mono",
    block ? "block" : "break-all rounded-xs bg-control-bg-hover px-1",
    className
  );
  if (
    block &&
    className?.toLowerCase().split(/\s+/).includes("language-sql") &&
    typeof children === "string"
  ) {
    return <AgentSqlCode sql={children} className={codeClassName} />;
  }
  return <code className={codeClassName}>{children}</code>;
}

const ISSUE_NAME_PATTERN = /^projects\/([^/]+)\/issues\/([^/]+)$/;
const PLAN_NAME_PATTERN = /^projects\/([^/]+)\/plans\/([^/]+)$/;
const DATABASE_NAME_PATTERN =
  /^(?:projects\/([^/]+)\/)?instances\/([^/]+)\/databases\/([^/]+)$/;

type ResolvedEvidenceReference = {
  reference: AgentEvidenceReference;
  label: string;
  to:
    | {
        name: typeof PROJECT_V1_ROUTE_ISSUE_DETAIL;
        params: { projectId: string; issueId: string };
      }
    | {
        name: typeof PROJECT_V1_ROUTE_PLAN_DETAIL;
        params: { projectId: string; planId: string };
      }
    | {
        name: typeof PROJECT_V1_ROUTE_DATABASE_DETAIL;
        params: { projectId: string; instanceId: string; databaseName: string };
        query: { parent: string };
      };
};

function resolveScopedEvidenceReferences(
  evidence: AgentEvidence
): ResolvedEvidenceReference[] {
  if (!evidence || !Array.isArray(evidence.references)) {
    return [];
  }

  const projectMatch =
    typeof evidence.project === "string"
      ? evidence.project.match(/^projects\/([^/]+)$/)
      : undefined;
  const isWorkspaceScoped =
    typeof evidence.workspace === "string" &&
    /^workspaces\/[^/]+$/.test(evidence.workspace);
  if ((projectMatch ? 1 : 0) + (isWorkspaceScoped ? 1 : 0) !== 1) {
    return [];
  }

  const projectId = projectMatch?.[1];
  const resolved: ResolvedEvidenceReference[] = [];
  for (const reference of evidence.references) {
    if (!reference || typeof reference.name !== "string") {
      continue;
    }
    if (reference.kind === "issue") {
      const match = reference.name.match(ISSUE_NAME_PATTERN);
      if (
        !match ||
        (projectId && match[1] !== projectId) ||
        typeof reference.title !== "string" ||
        !reference.title
      ) {
        continue;
      }
      resolved.push({
        reference,
        label: reference.title,
        to: {
          name: PROJECT_V1_ROUTE_ISSUE_DETAIL,
          params: { projectId: match[1], issueId: match[2] },
        },
      });
      continue;
    }

    if (reference.kind === "plan") {
      if (
        !projectId ||
        typeof reference.title !== "string" ||
        !reference.title
      ) {
        continue;
      }
      const match = reference.name.match(PLAN_NAME_PATTERN);
      if (!match || match[1] !== projectId) continue;
      resolved.push({
        reference,
        label: reference.title,
        to: {
          name: PROJECT_V1_ROUTE_PLAN_DETAIL,
          params: { projectId: match[1], planId: match[2] },
        },
      });
      continue;
    }

    if (reference.kind !== "database" || !projectId) continue;

    const match = reference.name.match(DATABASE_NAME_PATTERN);
    const referenceProjectId = match?.[1];
    if (!match || (referenceProjectId && referenceProjectId !== projectId)) {
      continue;
    }
    const parent = referenceProjectId
      ? `projects/${referenceProjectId}/instances/${match[2]}`
      : `instances/${match[2]}`;
    resolved.push({
      reference,
      label: match[3],
      to: {
        name: PROJECT_V1_ROUTE_DATABASE_DETAIL,
        params: {
          projectId,
          instanceId: match[2],
          databaseName: match[3],
        },
        query: { parent },
      },
    });
  }
  return resolved;
}

function resolveEvidenceReferences(
  evidence: AgentAnswerEvidence | undefined
): ResolvedEvidenceReference[] {
  const groups = Array.isArray(evidence)
    ? evidence
    : evidence
      ? [evidence]
      : [];
  const seen = new Set<string>();
  return groups.flatMap((group) =>
    resolveScopedEvidenceReferences(group).filter(({ reference }) => {
      const key = `${reference.kind}:${reference.name}`;
      if (seen.has(key)) return false;
      seen.add(key);
      return true;
    })
  );
}

function EvidenceReferences({ evidence }: { evidence?: AgentAnswerEvidence }) {
  const { t } = useTranslation();
  const references = resolveEvidenceReferences(evidence);
  const labels = {
    issue: t("agent.evidence.issue"),
    plan: t("agent.evidence.plan"),
    database: t("agent.evidence.database"),
  };
  if (references.length === 0) return null;

  return (
    <Collapsible className="mt-2">
      <CollapsibleTrigger className="w-fit text-xs text-control-light hover:text-control">
        <ChevronRight className="size-3" />
        {t("agent.evidence.references")}
      </CollapsibleTrigger>
      <CollapsiblePanel className="pt-1">
        <ul className="flex flex-col gap-y-1 pl-5 text-xs">
          {references.map(({ reference, label, to }) => (
            <li key={`${reference.kind}:${reference.name}`}>
              <span className="text-control-light">
                {labels[reference.kind]}:{" "}
              </span>
              <RouterLink className="normal-link" to={to}>
                {label}
              </RouterLink>
            </li>
          ))}
        </ul>
      </CollapsiblePanel>
    </Collapsible>
  );
}

function HandoffLink({ handoff }: { handoff?: AgentHandoff }) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const to = resolveAgentHandoffRoute(handoff);
  if (!to || !handoff) return null;
  const labelKey =
    handoff.kind === "transfer-project-databases"
      ? "project.home.transfer-databases"
      : handoff.kind === "connect-project-instance"
        ? "project.home.connect"
        : handoff.kind === "create-project-database"
          ? "project.home.create-database"
          : `agent.handoff.${handoff.kind}`;
  const openHandoff = async () => {
    if (loading) return;
    const handoffContext = captureAgentPageHandoffContext();
    setLoading(true);
    try {
      const targetPath = router.resolve(to).fullPath;
      await router.push(to);
      const currentPath = router.currentRoute.value.fullPath;
      if (reachedHandoffRoute(currentPath, targetPath)) {
        minimizeAgentAfterPageHandoff(handoffContext);
      }
    } catch {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
      });
    } finally {
      setLoading(false);
    }
  };
  if (
    handoff.kind === "transfer-project-databases" ||
    handoff.kind === "connect-project-instance" ||
    handoff.kind === "create-project-database"
  ) {
    return (
      <AgentPrimaryAction
        data-agent-handoff
        data-agent-action-open
        disabled={loading}
        loading={loading}
        onClick={() => void openHandoff()}
      >
        {t(labelKey)}
      </AgentPrimaryAction>
    );
  }
  return (
    <AgentPrimaryActionLink
      data-agent-handoff
      data-agent-action-open
      to={to}
      loading={loading}
      onClick={(event) => {
        if (
          event.defaultPrevented ||
          event.metaKey ||
          event.ctrlKey ||
          event.shiftKey ||
          event.altKey ||
          event.button !== 0 ||
          (event.currentTarget.target &&
            event.currentTarget.target !== "_self") ||
          event.currentTarget.hasAttribute("download")
        ) {
          return;
        }
        event.preventDefault();
        void openHandoff();
      }}
    >
      {t(labelKey)}
    </AgentPrimaryActionLink>
  );
}

function reachedIssueCommentDraftRoute(
  currentPath: string,
  targetPath: string
): boolean {
  if (currentPath === targetPath) return true;
  if (!targetPath.startsWith("/") || !currentPath.startsWith("/")) return false;
  const target = new URL(targetPath, "https://bytebase.invalid");
  const current = new URL(currentPath, "https://bytebase.invalid");
  const targetIssue = /^\/projects\/([^/]+)\/issues\/[^/]+$/.exec(
    target.pathname
  );
  const draftKey = target.searchParams.get("agentCommentDraft");
  return Boolean(
    targetIssue &&
      draftKey &&
      current.searchParams.get("agentCommentDraft") === draftKey &&
      current.pathname.startsWith(`/projects/${targetIssue[1]}/plans/`)
  );
}

function sameRoutePathname(currentPath: string, targetPath: string): boolean {
  if (!currentPath.startsWith("/") || !targetPath.startsWith("/")) return false;
  return (
    new URL(currentPath, "https://bytebase.invalid").pathname ===
    new URL(targetPath, "https://bytebase.invalid").pathname
  );
}

function reachedHandoffRoute(currentPath: string, targetPath: string): boolean {
  if (currentPath === targetPath) return true;
  if (!currentPath.startsWith("/") || !targetPath.startsWith("/")) return false;
  const target = new URL(targetPath, "https://bytebase.invalid");
  const current = new URL(currentPath, "https://bytebase.invalid");
  if (
    current.pathname !== target.pathname ||
    (target.hash && current.hash !== target.hash)
  ) {
    return false;
  }
  return [...new Set(target.searchParams.keys())].every((key) => {
    const expected = target.searchParams.getAll(key);
    const actual = current.searchParams.getAll(key);
    return (
      actual.length === expected.length &&
      expected.every((value, index) => actual[index] === value)
    );
  });
}

async function waitForDeliveredAccessDraft(key: string): Promise<boolean> {
  for (let attempt = 0; attempt < 60; attempt++) {
    if (wasDeniedQueryRequestDraftDelivered(key)) return true;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  return false;
}

async function waitForDeliveredIssueCommentDraft(
  key: string
): Promise<boolean> {
  for (let attempt = 0; attempt < 60; attempt++) {
    if (wasIssueCommentDraftDelivered(key)) return true;
    await new Promise((resolve) => setTimeout(resolve, 50));
  }
  return false;
}

function PlanDraftButton({
  action,
  answer,
}: {
  action: Extract<AgentResponseAction, { kind: "draft-plan" }>;
  answer: string;
}) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const currentRoute = useReactiveRoute();
  const isCurrentPlanCreate = (route = router.currentRoute.value) => {
    const planId = route.params?.planId;
    const projectId = route.params?.projectId;
    return (
      route.name === PROJECT_V1_ROUTE_PLAN_DETAIL &&
      typeof planId === "string" &&
      planId.toLowerCase() === "create" &&
      typeof projectId === "string" &&
      projectId === action.project.slice("projects/".length)
    );
  };
  const applyToCurrentPlan = isCurrentPlanCreate(currentRoute);
  const openDraft = async () => {
    if (loading) return;
    const handoffContext = captureAgentPageHandoffContext();
    setLoading(true);
    try {
      if (isCurrentPlanCreate()) {
        const sql = extractPlanDraftSQL(answer);
        const handled =
          sql &&
          dispatchAgentPlanDraftToCurrentPlan({
            project: action.project,
            database: action.database,
            sql,
            onApplied: () => minimizeAgentAfterPageHandoff(handoffContext),
          });
        if (!handled) {
          useAppStore.getState().notify({
            module: "bytebase",
            style: "CRITICAL",
            title: t("agent.plan-draft.current-plan-unavailable"),
          });
        }
        return;
      }
      const route = await prepareAgentPlanDraftRoute(
        action,
        answer,
        t("agent.plan-draft.default-title")
      );
      const targetPath = router.resolve(route).fullPath;
      await router.push(route);
      if (router.currentRoute.value.fullPath === targetPath) {
        minimizeAgentAfterPageHandoff(handoffContext);
      }
    } catch (error) {
      const title =
        error instanceof PlanDraftStorageError
          ? t("plan.initial-sql-storage-failed")
          : t("agent.plan-draft.unavailable");
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title,
      });
    } finally {
      setLoading(false);
    }
  };

  return (
    <AgentPrimaryAction
      data-agent-action-draft-plan
      actionKind={applyToCurrentPlan ? "apply" : "open"}
      disabled={loading}
      loading={loading}
      onClick={() => void openDraft()}
    >
      {applyToCurrentPlan
        ? t("agent.plan-draft.apply-to-current-plan")
        : t("agent.plan-draft.open")}
    </AgentPrimaryAction>
  );
}

function AccessRequestDraftButton({
  draft,
  chatId,
  messageId,
  onOpenAccessGrantDraft,
}: {
  draft: DeniedQueryRequestDraft;
  chatId: string;
  messageId: string;
  onOpenAccessGrantDraft?: AgentChatProps["onOpenAccessGrantDraft"];
}) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const openDraft = async () => {
    if (loading) return;
    const handoffContext = captureAgentPageHandoffContext(chatId);
    setLoading(true);
    try {
      if (draft.kind !== "requestRole") {
        if (
          !(await validateDeniedQueryRequestDraft(draft)) ||
          !onOpenAccessGrantDraft?.(withDefaultAccessGrantReason(draft), {
            chatId,
            messageId,
          })
        ) {
          useAppStore.getState().notify({
            module: "bytebase",
            style: "CRITICAL",
            title: t("agent.access-grant-draft.unavailable"),
          });
          return;
        }
        minimizeAgentAfterPageHandoff(handoffContext);
        return;
      }
      const route = await prepareAgentDeniedQueryRequestRoute(draft);
      const targetPath = router.resolve(route).fullPath;
      await router.push(route);
      const key =
        typeof route === "string"
          ? undefined
          : route.query?.[ACCESS_GRANT_DRAFT_QUERY_KEY];
      const delivered =
        typeof key === "string" &&
        sameRoutePathname(router.currentRoute.value.fullPath, targetPath) &&
        (await waitForDeliveredAccessDraft(key));
      if (!delivered) {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("agent.access-grant-draft.unavailable"),
        });
      } else if (
        sameRoutePathname(router.currentRoute.value.fullPath, targetPath)
      ) {
        minimizeAgentAfterPageHandoff(handoffContext);
      }
    } catch (error) {
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title:
          error instanceof DeniedQueryRequestDraftStorageError
            ? t("agent.access-grant-draft.storage-failed")
            : t("agent.access-grant-draft.unavailable"),
      });
    } finally {
      setLoading(false);
    }
  };

  return (
    <AgentPrimaryAction
      data-agent-action-request-access
      disabled={loading}
      loading={loading}
      onClick={() => void openDraft()}
    >
      {t("agent.access-grant-draft.open")}
    </AgentPrimaryAction>
  );
}

function AgentExpressionDraftActions({
  chatId,
  messageId,
  expression,
}: {
  chatId: string;
  messageId: string;
  expression: string;
}) {
  const { t } = useTranslation();
  const [applyingMode, setApplyingMode] = useState<"selector" | "raw">();
  const [appliedMode, setAppliedMode] = useState<"selector" | "raw">();
  const [selectorFailure, setSelectorFailure] = useAgentDraftFailure(
    chatId,
    messageId,
    JSON.stringify(["cel", expression, "selector"])
  );
  const [rawFailure, setRawFailure] = useAgentDraftFailure(
    chatId,
    messageId,
    JSON.stringify(["cel", expression, "raw"])
  );
  const failures = { selector: selectorFailure, raw: rawFailure };
  const setFailure = (
    mode: AgentExpressionDraftMode,
    next?: DraftHandoffFailure
  ) => {
    if (mode === "selector") setSelectorFailure(next);
    else setRawFailure(next);
  };
  const canApplySelector = useAgentStore((state) =>
    state.canApplyExpressionDraft(chatId, "selector")
  );
  const canApplyRaw = useAgentStore((state) =>
    state.canApplyExpressionDraft(chatId, "raw")
  );
  const retrySelector =
    canApplySelector && !appliedMode && selectorFailure === "retryable";
  const retryRaw = canApplyRaw && !appliedMode && rawFailure === "retryable";
  const selectorFocus = useDraftRetryFocus(
    retrySelector,
    applyingMode === "selector"
  );
  const rawFocus = useDraftRetryFocus(retryRaw, applyingMode === "raw");

  if (!canApplySelector && !canApplyRaw) return null;

  const apply = async (mode: AgentExpressionDraftMode) => {
    if (applyingMode || appliedMode || failures[mode] === "blocked") return;
    const handoffContext = captureAgentPageHandoffContext(chatId);
    setApplyingMode(mode);
    try {
      if (await applyAgentExpressionDraft(chatId, expression, mode)) {
        setFailure(mode);
        setAppliedMode(mode);
        minimizeAgentAfterPageHandoff(handoffContext);
      } else {
        setFailure(mode, "retryable");
      }
    } catch (error) {
      setFailure(
        mode,
        error instanceof DraftHandoffBlockedError ? "blocked" : "retryable"
      );
    } finally {
      setApplyingMode(undefined);
    }
  };

  const blocked =
    !appliedMode &&
    ((canApplySelector && selectorFailure === "blocked") ||
      (canApplyRaw && rawFailure === "blocked"));
  const selector = canApplySelector && (
    <AgentDraftActionControl
      {...selectorFocus}
      type="button"
      actionKind="apply"
      data-agent-expression-draft="selector"
      failure={appliedMode ? undefined : selectorFailure}
      blockedMessage={t("cel.agent-help.invalid")}
      retryLabel={t("cel.agent-help.retry-selector")}
      disabled={Boolean(applyingMode || appliedMode)}
      loading={applyingMode === "selector"}
      completed={appliedMode === "selector"}
      onClick={() => void apply("selector")}
    >
      {appliedMode === "selector"
        ? t("cel.agent-help.applied-selector")
        : t("cel.agent-help.apply-selector")}
    </AgentDraftActionControl>
  );
  const raw = canApplyRaw && (
    <AgentDraftActionControl
      {...rawFocus}
      type="button"
      actionKind="apply"
      data-agent-expression-draft="raw"
      emphasis={canApplySelector ? "secondary" : "primary"}
      failure={appliedMode ? undefined : rawFailure}
      blockedMessage={t("cel.agent-help.invalid")}
      retryLabel={t("cel.agent-help.retry-raw")}
      disabled={Boolean(applyingMode || appliedMode)}
      loading={applyingMode === "raw"}
      completed={appliedMode === "raw"}
      onClick={() => void apply("raw")}
    >
      {appliedMode === "raw"
        ? t("cel.agent-help.applied-raw")
        : t("cel.agent-help.apply-raw")}
    </AgentDraftActionControl>
  );
  return (
    <div
      className="mt-2 flex w-full min-w-0 flex-col gap-2"
      role="group"
      aria-label={t("cel.agent-help.apply-group")}
      data-agent-expression-draft
    >
      <p className="text-xs text-control-light">
        {t("cel.agent-help.unsaved")}
      </p>
      {(retrySelector || retryRaw) && (
        <AgentDraftRetryAlert>
          {retryRaw && raw}
          {retrySelector && selector}
        </AgentDraftRetryAlert>
      )}
      {blocked && (
        <Alert variant="warning">{t("cel.agent-help.invalid")}</Alert>
      )}
      {((selector && !retrySelector) || (raw && !retryRaw)) && (
        <AgentActionGroup align="start">
          {!retrySelector && selector}
          {!retryRaw && raw}
        </AgentActionGroup>
      )}
    </div>
  );
}

function IssueCommentDraftButton({
  action,
}: {
  action: Extract<AgentResponseAction, { kind: "draft-issue-comment" }>;
}) {
  const { t } = useTranslation();
  const [loading, setLoading] = useState(false);
  const openDraft = async () => {
    if (loading) return;
    const handoffContext = captureAgentPageHandoffContext();
    setLoading(true);
    try {
      const route = prepareIssueCommentDraftRoute(action.issue, action.comment);
      const targetPath = router.resolve(route).fullPath;
      await router.push(route);
      const draftKey = route.query?.agentCommentDraft;
      if (
        typeof draftKey !== "string" ||
        !reachedIssueCommentDraftRoute(
          router.currentRoute.value.fullPath,
          targetPath
        )
      ) {
        return;
      }
      if (!(await waitForDeliveredIssueCommentDraft(draftKey))) {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "CRITICAL",
          title: t("agent.issue-comment-draft.unavailable"),
        });
        return;
      }
      if (
        reachedIssueCommentDraftRoute(
          router.currentRoute.value.fullPath,
          targetPath
        )
      ) {
        minimizeAgentAfterPageHandoff(handoffContext);
      }
    } catch (error) {
      const title =
        error instanceof ExistingIssueCommentDraftError
          ? t("agent.issue-comment-draft.existing")
          : error instanceof IssueCommentDraftPermissionError
            ? t("agent.issue-comment-draft.permission-denied")
            : error instanceof IssueCommentDraftStorageError
              ? t("agent.issue-comment-draft.storage-failed")
              : t("agent.issue-comment-draft.unavailable");
      useAppStore.getState().notify({
        module: "bytebase",
        style: "CRITICAL",
        title,
      });
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="flex w-full min-w-0 flex-col gap-2">
      <details className="text-xs text-control-light">
        <summary className="cursor-pointer">
          {t("agent.issue-comment-draft.preview")}
        </summary>
        <p className="mt-1 max-h-48 overflow-auto whitespace-pre-wrap text-main">
          {action.comment}
        </p>
      </details>
      <AgentActionGroup align="start">
        <AgentPrimaryAction
          data-agent-action-draft-issue-comment
          disabled={loading}
          loading={loading}
          onClick={() => void openDraft()}
        >
          {t("agent.issue-comment-draft.open")}
        </AgentPrimaryAction>
      </AgentActionGroup>
    </div>
  );
}

function renderBoundMentions(
  content: string,
  references: AgentResourceReference[]
): ReactNode {
  const labels = new Map<string, { label: string; count: number }>();
  for (const reference of references) {
    const mention = formatResourceMention(reference.label);
    const existing = labels.get(mention);
    labels.set(mention, {
      label: reference.label,
      count: (existing?.count ?? 0) + 1,
    });
  }

  const ranges: { start: number; end: number }[] = [];
  for (const [mention, { label, count }] of labels) {
    const matches: { start: number; end: number }[] = [];
    let from = 0;
    while (from < content.length) {
      const start = content.indexOf(mention, from);
      if (start < 0) break;
      const range = { start, end: start + mention.length };
      if (isResourceMentionRange(content, range, label)) matches.push(range);
      from = range.end;
    }
    if (matches.length === count) ranges.push(...matches);
  }

  ranges.sort((a, b) => a.start - b.start);
  if (ranges.length === 0) return content;

  const parts: ReactNode[] = [];
  let from = 0;
  for (const range of ranges) {
    if (range.start < from) continue;
    parts.push(content.slice(from, range.start));
    parts.push(
      <span
        key={range.start}
        className="font-medium text-accent"
        data-agent-message-mention
      >
        {content.slice(range.start, range.end)}
      </span>
    );
    from = range.end;
  }
  parts.push(content.slice(from));
  return parts;
}

export function AgentChat({
  onOpenAccessGrantDraft,
  className,
  contextLabel,
  context,
  onRetry,
  onFreeSpaceAndRetry,
  onResend,
  onRun,
  onSelectSuggestion,
  onContinueAction,
}: AgentChatProps) {
  const { t } = useTranslation();
  const currentRoute = useReactiveRoute();
  const chatContainerRef = useRef<HTMLDivElement>(null);
  const selectedMessages = useAgentStore(selectMessages);
  const selectedChat = useAgentStore(selectCurrentChat);
  const passive = !!selectedChat?.legacySqlImport?.readOnly;
  const currentChat =
    passive && selectedChat
      ? {
          ...selectedChat,
          archived: true,
          capability: undefined,
          apiAttempts: undefined,
          runCheckpoint: undefined,
        }
      : selectedChat;
  const messages = useMemo<AgentMessage[]>(
    () =>
      selectedChat?.legacySqlImport
        ? passiveSqlHistory(selectedMessages, passive)
        : selectedMessages,
    [selectedMessages, selectedChat?.legacySqlImport, passive]
  );
  const workspaceName = useAgentStore((state) => state.workspaceName);
  const loading = useAgentStore((s) => !passive && selectLoading(s));
  const runLeasePending = useAgentRunLeasePending(currentChat?.id);
  const error = useAgentStore((s) => (passive ? null : selectError(s)));
  const storagePressure = useAgentStore((state) => state.storagePressure);
  const storageStatusKey = useAgentStore((state) =>
    JSON.stringify([state.workspaceName, state.userEmail, state.currentChatId])
  );
  const executionAvailable = useAgentStore((state) =>
    state.canUseAgentExecution()
  );
  const remoteBusy = useAgentStore((state) =>
    Boolean(state.currentChatId && state.remoteBusyChatIds[state.currentChatId])
  );
  const chatRequiresAIConfiguration = useAgentStore(
    selectCurrentChatRequiresAIConfiguration
  );
  const currentChatId = useAgentStore((s) => s.currentChatId);
  const pendingAsk = useAgentStore(selectCurrentPendingAsk);
  const hasActiveController = useAgentStore((state) =>
    Boolean(
      state.currentChatId && state.abortControllersByChatId[state.currentChatId]
    )
  );
  const queuedMessageInFlight = useAgentStore((state) =>
    Boolean(
      state.currentChatId &&
        state.queuedUserMessageInFlightByChatId[state.currentChatId]
    )
  );
  const queuedUserMessage = useAgentStore((s) =>
    s.currentChatId ? s.queuedUserMessagesByChatId[s.currentChatId] : undefined
  );
  const responseActionsByMessageId = useMemo(() => {
    const accepted = new Map<string, AgentResponseAction[]>();
    let turnMessages: AgentMessage[] = [];
    for (const message of messages) {
      if (message.role === "user") turnMessages = [];
      turnMessages.push(message);
      if (!message.metadata?.actions) continue;
      const actions = normalizeAgentResponseActions(message.metadata.actions);
      // Saved questions must use their own turn, not a later query's evidence.
      accepted.set(
        message.id,
        currentChat?.capability || message.metadata.accessRequestDraft
          ? actions
          : getQueryResponseActions(
              actions,
              turnMessages,
              normalizeAgentResourceReferences(
                message.metadata.resourceReferences,
                message.metadata.resourceReference
              ),
              t,
              message.metadata.queryMaskingEligibility
            )
      );
    }
    return accepted;
  }, [messages, currentChat?.capability, t]);
  const sqlBlocksByMessageId = useMemo(() => {
    const answers = new Map<string, AgentMarkdownSqlBlocks>();
    for (const message of messages) {
      if (
        message.role !== "assistant" ||
        message.metadata?.pending ||
        (!message.content?.includes("```") && !message.content?.includes("~~~"))
      )
        continue;
      const blocks = readAgentSqlBlocks(message.content);
      if (!blocks.length) continue;
      const sources = bindAgentSqlBlockActions(message, messages);
      answers.set(message.id, {
        positions: new Map(blocks.map((block) => [block.start, block])),
        sources: new Map(sources.map((source) => [source.blockIndex, source])),
        executionReviews: sources.filter(isAgentSqlExecutionSource),
      });
    }
    return answers;
  }, [messages]);
  const completedQueryViews = useMemo(() => {
    const byAnswerId = new Map<
      string,
      ReturnType<typeof getAgentCompletedQueries>
    >();
    const sourcesByAnswerId = new Map<
      string,
      Map<string, AgentSqlActionSource>
    >();
    const promotedResults = new Set<string>();
    const claimedResults = new Set<string>();
    if (!passive) {
      for (const message of messages) {
        if (
          message.role !== "assistant" ||
          message.metadata?.legacySqlStatus ||
          !message.content ||
          message.toolCalls?.length
        )
          continue;
        const queries = getAgentCompletedQueries(message, messages).filter(
          (query) => !claimedResults.has(query.resultMessageId)
        );
        if (!queries.length) continue;
        byAnswerId.set(message.id, queries);
        sourcesByAnswerId.set(
          message.id,
          new Map(
            bindAgentCompletedQueryActions(message, messages).map((source) => [
              source.queryResultMessageId!,
              source,
            ])
          )
        );
        for (const query of queries) {
          claimedResults.add(query.resultMessageId);
          promotedResults.add(
            `${query.callMessageId}:${query.toolCallIndex}:${query.resultMessageId}`
          );
        }
      }
    }
    return { byAnswerId, sourcesByAnswerId, promotedResults };
  }, [messages, passive]);
  const latestContinuePrompts = responseActionsByMessageId
    .get(messages.at(-1)?.id ?? "")
    ?.filter((action) => action.kind === "continue")
    .map((action) => action.prompt)
    .join("\0");
  const previousFollowUp = useRef<{
    chatId: string | null;
    prompts?: string;
  }>({ chatId: null });
  const draftText = useAgentStore((s) =>
    currentChatId ? s.draftsByChatId[currentChatId]?.text : s.landingDraft.text
  );
  const aiEnabled = useAppStore((s) => s.serverInfo?.aiEnabled);
  const allMessages = useAgentStore(selectMessages);

  const feedback = passive
    ? undefined
    : getAgentRunFeedback({
        executionAvailable,
        storageBlocked: Boolean(storagePressure),
        aiConfigurationRequired:
          chatRequiresAIConfiguration || aiEnabled === false,
        recoverySupported: supportsAgentRunRecovery(),
        remoteBusy,
        chat: currentChat,
        messages,
      });
  const showAIConfigurationRecovery = feedback === "ai-configuration";
  const showStorageError = feedback === "storage";

  const displayMessages = useMemo(
    () =>
      messages.filter(
        (message): message is AgentMessage =>
          (message.role === "user" || message.role === "assistant") &&
          !message.metadata?.runPreflight &&
          !(
            message.role === "assistant" &&
            error &&
            message.metadata?.error === error
          )
      ),
    [error, messages]
  );
  const emptyChatContext = currentChat ? currentChat.context : context;
  const emptyChatScope = emptyChatContext?.startsWith(projectNamePrefix)
    ? "project"
    : "workspace";
  const showEmptyChat =
    (currentChat
      ? currentChat.status === "idle" && !currentChat.archived
      : Boolean(onSelectSuggestion)) &&
    messages.length === 0 &&
    !loading &&
    !error &&
    !showAIConfigurationRecovery;
  // An interruption belongs after the turn's final visible message, including tool calls.
  const interruptionByLastMessageId = useMemo(() => {
    const interruptions = new Map<
      string,
      { reason: "user" | "unexpected"; userMessageId: string }
    >();
    let userMessage: AgentMessage | undefined;
    let lastMessage: AgentMessage | undefined;
    const addInterruption = () => {
      const reason = userMessage?.metadata?.interruptionReason;
      if (
        userMessage &&
        lastMessage &&
        (reason === "user" || reason === "unexpected")
      ) {
        interruptions.set(lastMessage.id, {
          reason,
          userMessageId: userMessage.id,
        });
      }
    };
    for (const message of displayMessages) {
      if (message.role === "user") {
        addInterruption();
        userMessage = message;
      }
      lastMessage = message;
    }
    addInterruption();
    return interruptions;
  }, [displayMessages]);
  const latestUserMessage = displayMessages.findLast(
    (message) => message.role === "user" && !message.metadata?.legacySqlStatus
  );
  const latestUserMessageId = latestUserMessage?.id;
  const latestTurnRunsSql = Boolean(
    latestUserMessage?.metadata?.sqlExecutionAction
  );
  const isResendBlocked =
    loading ||
    runLeasePending ||
    hasActiveController ||
    currentChat?.status === "awaiting_user" ||
    Boolean(pendingAsk) ||
    Boolean(queuedUserMessage) ||
    queuedMessageInFlight;
  const isChatActionBlocked =
    loading ||
    currentChat?.status === "awaiting_user" ||
    currentChat?.archived ||
    Boolean(storagePressure) ||
    Boolean(queuedUserMessage);
  const canRetryError =
    currentChat?.status === "error" &&
    Boolean(latestUserMessageId) &&
    !latestTurnRunsSql &&
    !isChatActionBlocked &&
    Boolean(onRetry);
  const stoppedRunContinuation =
    currentChat?.interruptionReason === "user" &&
    (currentChat.status === "idle" || currentChat.status === "error")
      ? getAgentRunContinuation(currentChat, messages)
      : undefined;

  const toolCallViews = useMemo(() => {
    type Occurrence = {
      message: AgentMessage;
      toolCall: ToolCall;
      rootUserMessageId?: string;
      operationId?: string;
      result?: AgentMessage;
      missingResultAttempt?: AgentApiAttempt;
    };
    const byMessageId = new Map<string, Occurrence[]>();
    const occurrences: Occurrence[] = [];
    const linkedAttemptIds = new Set<string>();
    let rootUserMessageId: string | undefined;
    for (const [index, message] of allMessages.entries()) {
      if (message.role === "tool" && message.metadata?.apiAttemptId) {
        linkedAttemptIds.add(message.metadata.apiAttemptId);
      }
      if (message.role === "user") rootUserMessageId = message.id;
      if (message.role !== "assistant" || !message.toolCalls?.length) continue;
      const results = new Map<string, AgentMessage[]>();
      for (let next = index + 1; next < allMessages.length; next++) {
        const row = allMessages[next];
        if (row.role === "assistant" || row.role === "user") break;
        if (row.role === "tool" && row.toolCallId) {
          const rows = results.get(row.toolCallId) ?? [];
          rows.push(row);
          results.set(row.toolCallId, rows);
        }
      }
      const duplicateIndexes = new Map<string, number>();
      const views = message.toolCalls.map((toolCall): Occurrence => {
        const duplicateIndex = duplicateIndexes.get(toolCall.id) ?? 0;
        duplicateIndexes.set(toolCall.id, duplicateIndex + 1);
        let operationId: string | undefined;
        if (toolCall.name === "call_api") {
          try {
            const operation: unknown = JSON.parse(
              toolCall.arguments
            ).operationId;
            const method =
              typeof operation === "string"
                ? getApiMethodDescriptor(operation)
                : undefined;
            if (method)
              operationId = `${method.parent.typeName}.${method.name}`;
          } catch {
            /* Unreadable arguments cannot identify a receipt's operation. */
          }
        }
        return {
          message,
          toolCall,
          rootUserMessageId,
          operationId,
          result: results.get(toolCall.id)?.[duplicateIndex],
        };
      });
      byMessageId.set(message.id, views);
      occurrences.push(...views);
    }
    const pendingMessageId = pendingAsk?.apiPermission
      ? occurrences.findLast(
          (occurrence) =>
            occurrence.rootUserMessageId === latestUserMessageId &&
            occurrence.toolCall.id === pendingAsk.toolCallId
        )?.message.id
      : undefined;
    const candidatesByOccurrence = new Map<Occurrence, AgentApiAttempt[]>();
    const occurrencesByAttempt = new Map<AgentApiAttempt, Occurrence[]>();
    for (const attempt of currentChat?.apiAttempts ?? []) {
      if (linkedAttemptIds.has(attempt.id)) continue;
      const matches = occurrences.filter(
        (occurrence) =>
          !occurrence.result &&
          occurrence.toolCall.name === "call_api" &&
          occurrence.message.id !== pendingMessageId &&
          occurrence.toolCall.id === attempt.toolCallId &&
          occurrence.rootUserMessageId === attempt.rootUserMessageId &&
          occurrence.operationId === attempt.operationId &&
          (!occurrence.message.metadata?.runId ||
            occurrence.message.metadata.runId === attempt.runId)
      );
      occurrencesByAttempt.set(attempt, matches);
      for (const occurrence of matches) {
        const candidates = candidatesByOccurrence.get(occurrence) ?? [];
        candidates.push(attempt);
        candidatesByOccurrence.set(occurrence, candidates);
      }
    }
    const inlineAttemptIds = new Set<string>();
    for (const [occurrence, candidates] of candidatesByOccurrence) {
      const attempt = candidates[0];
      // Provider call IDs are reusable; only an unambiguous receipt belongs on a card.
      if (
        candidates.length !== 1 ||
        occurrencesByAttempt.get(attempt)?.length !== 1
      )
        continue;
      if (
        attempt.phase === "settled" ||
        attempt.runId !== currentChat?.runId ||
        (!loading && !hasActiveController)
      ) {
        occurrence.missingResultAttempt = attempt;
        inlineAttemptIds.add(attempt.id);
      }
    }
    return { byMessageId, inlineAttemptIds, linkedAttemptIds };
  }, [
    allMessages,
    currentChat?.apiAttempts,
    currentChat?.runId,
    pendingAsk,
    latestUserMessageId,
    loading,
    hasActiveController,
  ]);

  function hasAccessGrantDraftAfter(toolCallMessage: AgentMessage): boolean {
    const fullIndex = allMessages.findIndex(
      (message) => message.id === toolCallMessage.id
    );
    if (fullIndex < 0) return false;

    for (let index = fullIndex + 1; index < allMessages.length; index++) {
      const message = allMessages[index];
      if (message.role === "user") return false;
      if (
        message.role === "assistant" &&
        message.content &&
        !message.toolCalls?.length
      ) {
        const metadata = message.metadata;
        const draft = metadata?.accessRequestDraft;
        return Boolean(
          draft &&
            draft.kind !== "requestRole" &&
            !metadata?.pending &&
            !metadata?.error &&
            metadata?.runId === toolCallMessage.metadata?.runId
        );
      }
    }
    return false;
  }

  useEffect(() => {
    if (chatContainerRef.current) {
      chatContainerRef.current.scrollTop = showEmptyChat
        ? 0
        : chatContainerRef.current.scrollHeight;
    }
  }, [
    currentChatId,
    currentChat?.interrupted,
    messages.length,
    showEmptyChat,
    showStorageError,
  ]);

  useEffect(() => {
    const previous = previousFollowUp.current;
    previousFollowUp.current = {
      chatId: currentChatId,
      prompts: latestContinuePrompts,
    };
    if (
      previous.chatId !== currentChatId ||
      !latestContinuePrompts ||
      previous.prompts === latestContinuePrompts
    ) {
      return;
    }
    const container = chatContainerRef.current;
    if (
      container &&
      container.scrollHeight - container.scrollTop - container.clientHeight <=
        160
    ) {
      container.scrollTop = container.scrollHeight;
    }
  }, [currentChatId, latestContinuePrompts]);

  return (
    <div
      ref={chatContainerRef}
      className={`flex min-w-0 flex-col overflow-y-auto gap-4 p-4 ${className ?? ""}`}
      data-agent-chat-scroll-area
    >
      {showEmptyChat && (
        <div className="m-auto w-full max-w-xl py-2" data-agent-empty-chat>
          <div className="flex min-w-0 items-center gap-2 text-sm font-medium text-control-light">
            {emptyChatScope === "project" ? (
              <Folder className="size-4 shrink-0" aria-hidden="true" />
            ) : (
              <Building2 className="size-4 shrink-0" aria-hidden="true" />
            )}
            <span className="min-w-0 truncate">
              {contextLabel ?? emptyChatContext ?? t("agent.context-workspace")}
            </span>
          </div>
          <h2 className="mt-3 text-base font-semibold text-main">
            {emptyChatScope === "project"
              ? t("agent.empty-chat.project-heading")
              : t("agent.empty-chat.workspace-heading")}
          </h2>
          {!draftText?.trim() && (
            <>
              <div className="mt-6 text-xs font-medium text-control-light">
                {t("agent.empty-chat.suggestions")}
              </div>
              <div className="mt-2 divide-y divide-block-border border-y border-block-border">
                {EMPTY_CHAT_STARTERS[emptyChatScope].map((starterId) => (
                  <Button
                    key={starterId}
                    appearance="secondary"
                    size="sm"
                    className="my-1 h-auto min-h-7 pointer-coarse:min-h-11 w-full min-w-0 justify-between gap-1.5 rounded-xs bg-transparent py-1 text-left whitespace-normal hover:text-accent"
                    onClick={() => onSelectSuggestion?.(starterId)}
                    data-agent-empty-suggestion
                    data-starter-id={starterId}
                  >
                    <span className="min-w-0 flex-1 break-words">
                      {t(`agent.landing-starters.${starterId}`)}
                    </span>
                    <ArrowUpRight
                      size={agentControlIconSize.compactLabel}
                      className="shrink-0"
                      aria-hidden="true"
                    />
                  </Button>
                ))}
              </div>
            </>
          )}
        </div>
      )}
      {displayMessages.map((msg) => {
        const historical = !!msg.metadata?.legacySqlStatus;
        const interruption = interruptionByLastMessageId.get(msg.id);
        const showInterruption =
          !historical &&
          interruption &&
          (interruption.userMessageId !== latestUserMessageId ||
            !feedback ||
            (feedback === "token-budget" &&
              currentChat?.runCheckpoint?.suspension !== "token-limit"));
        const canRetry =
          interruption &&
          (interruption.reason === "unexpected" ||
            (stoppedRunContinuation?.checkpoint.suspension === "interrupted" &&
              stoppedRunContinuation.checkpoint.rootUserMessageId ===
                interruption.userMessageId)) &&
          interruption.userMessageId === latestUserMessageId &&
          !latestTurnRunsSql &&
          currentChat?.interrupted &&
          currentChat.interruptionReason === interruption.reason &&
          !isChatActionBlocked &&
          onRetry;
        const isPending = msg.metadata?.pending === true;
        const sqlBlocks = sqlBlocksByMessageId.get(msg.id);
        const sqlReviewSources = currentChat
          ? (sqlBlocks?.executionReviews.filter(
              (source) =>
                source.chatId === currentChat.id &&
                isAgentSqlActionChat(
                  currentChat,
                  source.snapshot,
                  workspaceName
                )
            ) ?? [])
          : [];
        const completedQueries =
          completedQueryViews.byAnswerId.get(msg.id) ?? [];
        const actions = responseActionsByMessageId.get(msg.id) ?? [];
        const actionReceipts = normalizeActionReceipts(
          msg.metadata?.actionReceipts,
          msg.metadata
        );
        const openAction = actions.find((action) => action.kind === "open");
        const proposedHandoff = openAction?.target ?? msg.metadata?.handoff;
        const diagnosticIssueRoute =
          currentChat?.capability?.kind === "diagnostic" &&
          (currentChat.capability.resource.kind === "issue" ||
            currentChat.capability.resource.kind === "plan") &&
          proposedHandoff?.kind === "open-issue"
            ? resolveAgentHandoffRoute(proposedHandoff)
            : undefined;
        const handoff =
          diagnosticIssueRoute &&
          sameRoutePathname(
            currentRoute.fullPath,
            router.resolve(diagnosticIssueRoute).fullPath
          )
            ? undefined
            : proposedHandoff;
        const planDraftAction = actions.find(
          (action) => action.kind === "draft-plan"
        );
        const sqlFixAction =
          currentChat?.capability?.kind === "diagnostic"
            ? actions.find((action) => action.kind === "review-sql-fix")
            : undefined;
        const issueCommentDraftAction = actions.find(
          (action) => action.kind === "draft-issue-comment"
        );
        const maskingRuleDraftAction = actions.find(
          (action) => action.kind === "draft-masking-rule"
        );
        const approvalRuleDraftAction = actions.find(
          (action) => action.kind === "draft-approval-rule"
        );
        const maskingExemptionDraftAction = actions.find(
          (action) => action.kind === "draft-masking-exemption"
        );
        const semanticTypeDraftAction = actions.find(
          (action) => action.kind === "draft-semantic-type"
        );
        const hasResponseAction = Boolean(
          handoff ||
            sqlFixAction ||
            planDraftAction ||
            issueCommentDraftAction ||
            maskingRuleDraftAction ||
            approvalRuleDraftAction ||
            maskingExemptionDraftAction ||
            semanticTypeDraftAction ||
            msg.metadata?.accessRequestDraft ||
            actionReceipts?.length
        );
        const boundReferences = normalizeAgentResourceReferences(
          msg.metadata?.resourceReferences,
          msg.metadata?.resourceReference
        );
        const continueActions = actions.filter(
          (action) => action.kind === "continue"
        );
        const references = msg.role === "user" ? boundReferences : [];
        const content = msg.content ?? "";
        const expressionDraft =
          !historical &&
          msg.role === "assistant" &&
          !isPending &&
          !msg.metadata?.error
            ? extractAgentExpressionDraft(content)
            : undefined;
        const projectReference = references.find(
          (reference) => reference.kind === "project"
        );
        const showTimestamp =
          msg.role === "user" ||
          (msg.role === "assistant" &&
            !isPending &&
            !!msg.content &&
            !msg.toolCalls?.length);
        const timestamp = (
          <time
            className={cn(
              "text-xs text-control-light",
              msg.role === "user" ? "shrink-0 whitespace-nowrap" : "mt-1"
            )}
            dateTime={new Date(msg.createdTs).toISOString()}
            data-agent-message-timestamp
          >
            <HumanizeTs tsMs={msg.createdTs} mode="calendar" tooltip={false} />
          </time>
        );

        return (
          <div key={msg.id}>
            {msg.role === "user" ? (
              <div className="flex flex-col items-end">
                <div
                  className="flex w-fit min-w-0 max-w-full flex-col gap-y-1 rounded-sm bg-info/10 px-3 py-2 text-sm whitespace-pre-wrap wrap-anywhere"
                  data-agent-user-message
                >
                  <span>{renderBoundMentions(content, references)}</span>
                  {projectReference &&
                    !content.includes(
                      formatResourceMention(projectReference.label)
                    ) && (
                      <span
                        className="text-xs text-control-light"
                        data-agent-resource-reference
                      >
                        {t("common.project")}: {projectReference.label}
                      </span>
                    )}
                </div>
                <div
                  className="mt-1 flex max-w-full items-center justify-end gap-2"
                  data-agent-message-actions
                >
                  <CopyButton
                    content={content}
                    label={t("common.copy-message")}
                    size="sm"
                    tooltipLayer="agent"
                  />
                  {onResend &&
                    !historical &&
                    !currentChat?.archived &&
                    !msg.metadata?.sqlExecutionAction && (
                      <AgentTooltip content={t("agent.resend-message")}>
                        <IconButton
                          icon={Repeat2}
                          appearance="secondary"
                          size="sm"
                          aria-label={t("agent.resend-message")}
                          disabled={
                            isResendBlocked ||
                            msg.metadata?.sqlEditorContextInvalid
                          }
                          onClick={() => onResend(msg.id)}
                        />
                      </AgentTooltip>
                    )}
                  {showTimestamp && timestamp}
                </div>
              </div>
            ) : (
              <div className="flex flex-col">
                <div className="flex flex-col gap-y-2">
                  {isPending && msg.content ? (
                    <div
                      className="flex items-center gap-x-2 text-sm text-control-placeholder"
                      data-agent-pending-message
                    >
                      <span className="animate-pulse">&#9679;</span>
                      {msg.content}
                    </div>
                  ) : msg.content ? (
                    <div
                      className="w-fit min-w-0 max-w-full text-sm leading-relaxed wrap-anywhere has-[pre]:w-full has-[table]:w-full has-[dl]:w-full has-[details]:w-full"
                      data-agent-answer
                    >
                      <AgentMarkdownSqlContext.Provider
                        value={{
                          sqlBlocks,
                          completedQueries,
                          currentChat,
                          workspaceName,
                          onRun,
                        }}
                      >
                        <ReactMarkdown
                          remarkPlugins={[remarkGfm]}
                          components={{
                            p: ({ children }) => (
                              <p className="my-1 first:mt-0 last:mb-0">
                                {children}
                              </p>
                            ),
                            pre: AgentMarkdownPre,
                            code: AgentMarkdownCode,
                            ul: ({ children }) => (
                              <ul className="my-1 list-disc pl-5">
                                {children}
                              </ul>
                            ),
                            ol: ({ children }) => (
                              <ol className="my-1 list-decimal pl-5">
                                {children}
                              </ol>
                            ),
                            li: ({ children }) => (
                              <li className="my-0.5">{children}</li>
                            ),
                            h1: ({ children }) => (
                              <h1 className="my-1 font-semibold">{children}</h1>
                            ),
                            h2: ({ children }) => (
                              <h2 className="my-1 font-semibold">{children}</h2>
                            ),
                            h3: ({ children }) => (
                              <h3 className="my-1 font-semibold">{children}</h3>
                            ),
                            a: ({ children, href }) => (
                              <a
                                className="break-all text-accent underline"
                                href={href}
                                target="_blank"
                                rel="noopener noreferrer"
                              >
                                {children}
                              </a>
                            ),
                            blockquote: ({ children }) => (
                              <blockquote className="my-1 border-l-2 border-control-border pl-2 text-control-light">
                                {children}
                              </blockquote>
                            ),
                            table: ({ children }) => (
                              <Table className="my-1 border-collapse text-xs">
                                {children}
                              </Table>
                            ),
                            th: ({ children, style }) => (
                              <th
                                style={style}
                                className="border border-block-border bg-control-bg px-3 py-2 text-left text-xs font-medium"
                              >
                                {children}
                              </th>
                            ),
                            td: ({ children, style }) => (
                              <td
                                style={style}
                                className="border border-block-border px-3 py-2 tabular-nums"
                              >
                                {children}
                              </td>
                            ),
                          }}
                        >
                          {msg.content}
                        </ReactMarkdown>
                      </AgentMarkdownSqlContext.Provider>
                      {completedQueries.map((query) => {
                        const source = completedQueryViews.sourcesByAnswerId
                          .get(msg.id)
                          ?.get(query.resultMessageId);
                        return (
                          <div
                            key={query.resultMessageId}
                            className="min-w-0"
                            data-agent-completed-query
                          >
                            <div
                              className="mt-2 break-words text-xs text-control-light"
                              title={query.database}
                            >
                              {t("common.database")}:{" "}
                              {
                                extractDatabaseResourceName(query.database)
                                  .databaseName
                              }
                            </div>
                            <AgentQueryResult preview={query.preview} />
                            <AgentSqlBlock
                              executed
                              sql={query.statement}
                              source={
                                source &&
                                currentChat &&
                                isAgentSqlActionChat(
                                  currentChat,
                                  source.snapshot,
                                  workspaceName
                                )
                                  ? source
                                  : undefined
                              }
                              onRun={onRun}
                            >
                              <pre className="m-0 max-w-full overflow-x-auto bg-background p-2 text-compact whitespace-pre">
                                <AgentSqlCode sql={query.statement} />
                              </pre>
                            </AgentSqlBlock>
                          </div>
                        );
                      })}
                      <EvidenceReferences evidence={msg.metadata?.evidence} />
                      {!currentChat?.archived &&
                        !msg.metadata?.pending &&
                        !msg.metadata?.error &&
                        (hasResponseAction || sqlReviewSources.length > 0) && (
                          <AgentActionGroup
                            align="start"
                            className="mt-2"
                            data-agent-response-actions
                          >
                            {sqlReviewSources.map((source) => (
                              <AgentSqlReviewAction
                                key={`${source.chatId}:${source.messageId}:${source.blockIndex}:${source.sourceHash}`}
                                source={source}
                                proposalNumber={
                                  sqlReviewSources.length > 1
                                    ? source.blockIndex + 1
                                    : undefined
                                }
                                emphasis={
                                  hasResponseAction ||
                                  expressionDraft ||
                                  sqlReviewSources.length > 1
                                    ? "secondary"
                                    : "primary"
                                }
                              />
                            ))}
                            {hasResponseAction &&
                              (actionReceipts?.length ? (
                                <div className="flex min-w-0 flex-col gap-2">
                                  {actionReceipts.map((receipt) => (
                                    <AgentActionReceiptActions
                                      key={actionReceiptKey(receipt)}
                                      chatId={msg.chatId}
                                      messageId={msg.id}
                                      receipt={receipt}
                                    />
                                  ))}
                                </div>
                              ) : sqlFixAction ? (
                                <AgentSqlFixReviewAction
                                  action={sqlFixAction}
                                  chatId={msg.chatId}
                                />
                              ) : approvalRuleDraftAction ? (
                                <ApprovalRuleDraftButton
                                  draftId={approvalRuleDraftAction.draftId}
                                  chatId={msg.chatId}
                                  messageId={msg.id}
                                />
                              ) : semanticTypeDraftAction ? (
                                <SemanticTypeDraftButton
                                  draftId={semanticTypeDraftAction.draftId}
                                  chatId={msg.chatId}
                                  messageId={msg.id}
                                />
                              ) : maskingExemptionDraftAction ? (
                                <MaskingExemptionDraftButton
                                  draftId={maskingExemptionDraftAction.draftId}
                                  chatId={msg.chatId}
                                  messageId={msg.id}
                                />
                              ) : maskingRuleDraftAction ? (
                                <MaskingRuleDraftButton
                                  draftId={maskingRuleDraftAction.draftId}
                                  chatId={msg.chatId}
                                  messageId={msg.id}
                                />
                              ) : planDraftAction ? (
                                <PlanDraftButton
                                  action={planDraftAction}
                                  answer={msg.content}
                                />
                              ) : issueCommentDraftAction ? (
                                <IssueCommentDraftButton
                                  action={issueCommentDraftAction}
                                />
                              ) : msg.metadata?.accessRequestDraft ? (
                                <AccessRequestDraftButton
                                  draft={msg.metadata.accessRequestDraft}
                                  chatId={msg.chatId}
                                  messageId={msg.id}
                                  onOpenAccessGrantDraft={
                                    onOpenAccessGrantDraft
                                  }
                                />
                              ) : (
                                <HandoffLink handoff={handoff} />
                              ))}
                          </AgentActionGroup>
                        )}
                      {expressionDraft && !currentChat?.archived && (
                        <AgentExpressionDraftActions
                          key={expressionDraft}
                          chatId={msg.chatId}
                          messageId={msg.id}
                          expression={expressionDraft}
                        />
                      )}
                    </div>
                  ) : null}
                  {msg.toolCalls?.map((toolCall, index) => (
                    <ToolCallCard
                      key={`${msg.id}:${toolCall.id}:${index}`}
                      toolCall={toolCall}
                      hideQueryPreview={completedQueryViews.promotedResults.has(
                        `${msg.id}:${index}:${toolCallViews.byMessageId.get(msg.id)?.[index]?.result?.id}`
                      )}
                      result={
                        toolCallViews.byMessageId.get(msg.id)?.[index]?.result
                          ?.content
                      }
                      missingResultAttempt={
                        toolCallViews.byMessageId.get(msg.id)?.[index]
                          ?.missingResultAttempt
                      }
                      hasRecoveryDraft={
                        toolCall.name === "done" &&
                        hasAccessGrantDraftAfter(msg)
                      }
                    />
                  ))}
                </div>
                {showTimestamp && timestamp}
                {msg.content &&
                  !currentChat?.archived &&
                  !msg.metadata?.pending &&
                  !msg.metadata?.error &&
                  continueActions.length > 0 && (
                    <div
                      className="mt-3 flex max-w-full flex-col items-start gap-2"
                      role="group"
                      aria-label={t("agent.follow-up.ask-next")}
                      data-agent-follow-up
                    >
                      <div className="text-xs font-medium text-control-light">
                        {t("agent.follow-up.ask-next")}
                      </div>
                      {continueActions.map((action) => (
                        <Button
                          key={action.prompt}
                          type="button"
                          appearance="outline"
                          size="sm"
                          className="h-auto min-h-7 max-w-full justify-start gap-1.5 py-1 text-left whitespace-normal"
                          data-agent-action-continue
                          disabled={
                            !onContinueAction ||
                            currentChat?.status !== "idle" ||
                            currentChat.archived ||
                            Boolean(queuedUserMessage)
                          }
                          onClick={() =>
                            onContinueAction?.(
                              msg.chatId,
                              action.prompt,
                              boundReferences,
                              msg.id
                            )
                          }
                        >
                          <span
                            className="min-w-0 break-words"
                            data-agent-follow-up-question
                          >
                            {action.prompt}
                          </span>
                        </Button>
                      ))}
                    </div>
                  )}
              </div>
            )}
            {historical &&
              (msg.metadata?.error ||
                (msg.metadata?.legacySqlStatus &&
                  msg.metadata.legacySqlStatus !== "DONE")) && (
                <Alert
                  role="note"
                  className="mt-3"
                  variant="error"
                  title={
                    msg.metadata.legacySqlStatus === "LOADING"
                      ? t("agent.interrupted")
                      : msg.metadata.legacySqlStatus === "FAILED"
                        ? t("agent.request-failed")
                        : undefined
                  }
                  description={msg.metadata.error}
                />
              )}
            {showInterruption && (
              <Alert
                role="status"
                data-agent-interruption-status
                className="mt-3"
                variant={interruption.reason === "user" ? "warning" : "error"}
                title={
                  interruption.reason === "user"
                    ? t("agent.request-stopped-by-user")
                    : t("agent.interrupted")
                }
                description={
                  interruption.reason === "user"
                    ? t("agent.request-stopped-retry-hint")
                    : t("agent.interrupted-retry-hint")
                }
                actions={
                  canRetry ? (
                    <AlertActions data-agent-interruption-actions>
                      <AgentPrimaryAction
                        actionKind="retry"
                        disabled={runLeasePending}
                        onClick={onRetry}
                      >
                        {t("agent.retry-last-chat-turn")}
                      </AgentPrimaryAction>
                    </AlertActions>
                  ) : undefined
                }
              />
            )}
          </div>
        );
      })}

      {loading &&
        !displayMessages.some((message) => message.metadata?.pending) && (
          <div className="flex items-center gap-x-2 text-sm text-control-placeholder">
            <span className="animate-pulse">&#9679;</span> {t("common.loading")}
          </div>
        )}

      {!loading &&
        !hasActiveController &&
        currentChat?.apiAttempts
          ?.filter(
            (attempt) =>
              attempt.rootUserMessageId === latestUserMessageId &&
              isAgentApiAttemptUncertain(attempt) &&
              !toolCallViews.linkedAttemptIds.has(attempt.id) &&
              !toolCallViews.inlineAttemptIds.has(attempt.id)
          )
          .map((attempt) => (
            <AgentApiRecovery
              key={`${storageStatusKey}:${attempt.id}`}
              attempt={attempt}
            />
          ))}

      {showAIConfigurationRecovery ? (
        <AgentAIConfigurationRecovery />
      ) : showStorageError ? (
        <AgentStorageStatus
          key={storageStatusKey}
          pressure={storagePressure}
          error={error}
          onRetrySaving={() => useAgentStore.getState().flushRunPersistence()}
          onFreeSpaceAndRetry={onFreeSpaceAndRetry}
        />
      ) : (
        feedback === "error" &&
        error && (
          <Alert
            variant="error"
            actions={
              canRetryError ? (
                <AlertActions data-agent-error-actions>
                  <AgentPrimaryAction
                    actionKind="retry"
                    data-agent-retry
                    disabled={runLeasePending}
                    onClick={onRetry}
                  >
                    {t("agent.retry-last-chat-turn")}
                  </AgentPrimaryAction>
                </AlertActions>
              ) : undefined
            }
          >
            <div className="min-w-0 break-words" data-agent-error-summary>
              {getAgentErrorSummary(error) ?? t("agent.request-failed")}
            </div>
            <AgentErrorDetails error={error} />
          </Alert>
        )
      )}
    </div>
  );
}
