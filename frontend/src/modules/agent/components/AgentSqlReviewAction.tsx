import { lazy, Suspense, useCallback, useId, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { isAgentSqlExecutionAttachment } from "../logic/sqlEditorContext";
import {
  type AgentSqlActionSource,
  applyAgentSqlReview,
  inspectAgentSqlReview,
} from "../logic/sqlResponse";
import { useAgentStore } from "../store/agent";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentPrimaryAction } from "./AgentPrimaryAction";
import {
  AgentDialog,
  AgentDialogClose,
  AgentDialogContent,
  AgentDialogDescription,
  AgentDialogTitle,
  AgentDialogTrigger,
} from "./ui/AgentDialog";

const DiffMonaco = lazy(() =>
  import("@/components/monaco/DiffMonaco").then(({ DiffMonaco }) => ({
    default: DiffMonaco,
  }))
);

const diffOptions = {
  renderSideBySide: true,
  useInlineViewWhenSpaceIsLimited: true,
  renderSideBySideInlineBreakpoint: 640,
  originalEditable: false,
  ignoreTrimWhitespace: false,
  scrollBeyondLastLine: false,
  minimap: { enabled: false },
} as const;

export function AgentSqlReviewAction({
  source,
  proposalNumber,
  emphasis,
}: {
  source: AgentSqlActionSource;
  proposalNumber?: number;
  emphasis?: "primary" | "secondary";
}) {
  const { t } = useTranslation();
  const reasonId = useId();
  const cancelRef = useRef<HTMLButtonElement>(null);
  const feedbackRef = useRef<HTMLSpanElement>(null);
  const applied = useRef(false);
  const [open, setOpen] = useState(false);
  const [didApply, setDidApply] = useState(false);
  const [applyFailed, setApplyFailed] = useState(false);
  const [diffReady, setDiffReady] = useState(false);
  const markDiffReady = useCallback(() => setDiffReady(true), []);
  const status = useAgentStore(() =>
    open ? inspectAgentSqlReview(source).status : "unavailable"
  );
  const { attachment, connection } = source.snapshot;
  if (!isAgentSqlExecutionAttachment(attachment)) return null;
  const action =
    attachment.kind === "execution-plan"
      ? t("agent.sql-review.review-rewrite")
      : t("agent.sql-review.review-correction");
  const label =
    proposalNumber === undefined
      ? action
      : t("agent.sql-review.review-proposal", {
          action,
          proposal: t("agent.sql-review.sql-proposal", {
            number: proposalNumber,
          }),
        });
  const reason =
    status === "unavailable"
      ? t("agent.sql-block.unavailable")
      : status === "readonly"
        ? t("agent.sql-block.readonly")
        : status === "stale" || applyFailed
          ? t("agent.sql-block.stale")
          : undefined;

  const apply = () => {
    if (!diffReady || reason || applied.current) return;
    applied.current = true;
    if (!applyAgentSqlReview(source)) {
      applied.current = false;
      setApplyFailed(true);
      return;
    }
    setDidApply(true);
    setOpen(false);
  };

  return (
    <AgentDialog
      open={open}
      onOpenChange={(nextOpen) => {
        setOpen(nextOpen);
        setApplyFailed(false);
        setDiffReady(false);
      }}
    >
      {didApply ? (
        <span
          ref={feedbackRef}
          role="status"
          tabIndex={-1}
          className="flex min-w-0 flex-wrap gap-1 text-xs text-control wrap-anywhere"
        >
          <span className="font-medium">{t("agent.sql-review.applied")}</span>
          <span className="text-control-light">
            {t("agent.sql-review.not-run")}
          </span>
        </span>
      ) : (
        <AgentDialogTrigger
          render={
            <AgentPrimaryAction
              actionKind="view"
              emphasis={emphasis}
              showIcon={attachment.kind !== "query-error"}
            >
              {label}
            </AgentPrimaryAction>
          }
        />
      )}
      <AgentDialogContent
        className="w-[calc(100vw-2rem)] max-w-5xl 2xl:max-w-5xl max-h-[calc(100dvh-2rem)]"
        initialFocus={cancelRef}
        finalFocus={() =>
          applied.current ? (feedbackRef.current ?? false) : true
        }
      >
        <div className="flex min-w-0 flex-col gap-4 p-4 sm:p-6">
          <div className="flex min-w-0 flex-col gap-1">
            <AgentDialogTitle className="wrap-anywhere">
              {label}
            </AgentDialogTitle>
            {connection && (
              <p className="text-sm text-control-light wrap-anywhere">
                {t("common.database")}: {connection.database}
              </p>
            )}
            <AgentDialogDescription className="wrap-anywhere">
              {t("agent.sql-review.autosave")}
            </AgentDialogDescription>
          </div>
          <Suspense
            fallback={
              <p className="text-sm text-control-light">
                {t("common.loading")}
              </p>
            }
          >
            <DiffMonaco
              original={attachment.sql}
              modified={source.sql}
              options={diffOptions}
              onReady={markDiffReady}
              readOnly
            />
          </Suspense>
          {reason && (
            <Alert id={reasonId} variant="warning">
              {reason}
            </Alert>
          )}
        </div>
        <AgentActionGroup className="border-t border-block-border p-4 sm:p-6">
          <AgentDialogClose
            render={<Button ref={cancelRef} appearance="outline" />}
          >
            {t("common.cancel")}
          </AgentDialogClose>
          <Button
            aria-describedby={reason ? reasonId : undefined}
            disabled={Boolean(reason) || !diffReady}
            onClick={apply}
          >
            {t("agent.sql-review.apply")}
          </Button>
        </AgentActionGroup>
      </AgentDialogContent>
    </AgentDialog>
  );
}
