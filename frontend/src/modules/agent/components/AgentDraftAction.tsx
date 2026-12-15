import {
  type ComponentProps,
  type ReactNode,
  useLayoutEffect,
  useRef,
} from "react";
import { useTranslation } from "react-i18next";
import { Alert, AlertActions } from "@/components/ui/alert";
import type { DraftHandoffFailure } from "../logic/draftHandoffError";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentPrimaryAction } from "./AgentPrimaryAction";

type AgentDraftActionProps = ComponentProps<typeof AgentPrimaryAction> & {
  failure?: DraftHandoffFailure;
  blockedMessage: string;
  retryLabel?: string;
};

// Moving a command into the alert replaces its DOM node. Restore focus only
// for the originating command and only if the user hasn't moved on.
export function useDraftRetryFocus(retry: boolean, loading?: boolean) {
  const ref = useRef<HTMLButtonElement>(null);
  const restore = useRef(false);
  useLayoutEffect(() => {
    if (!restore.current) return;
    const cancel = () => {
      restore.current = false;
    };
    if (loading) {
      document.addEventListener("focusin", cancel, true);
      document.addEventListener("pointerdown", cancel, true);
      return () => {
        document.removeEventListener("focusin", cancel, true);
        document.removeEventListener("pointerdown", cancel, true);
      };
    }
    cancel();
    if (retry && document.activeElement === document.body) ref.current?.focus();
  }, [retry, loading]);
  return {
    ref,
    onClickCapture: () => {
      restore.current = document.activeElement === ref.current;
    },
  };
}

export function AgentDraftRetryAlert({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  return (
    <Alert variant="warning" actions={<AlertActions>{children}</AlertActions>}>
      {t("agent.draft-handoff.retry-hint")}
    </Alert>
  );
}

export function AgentDraftActionControl({
  failure,
  blockedMessage,
  retryLabel,
  disabled,
  completed,
  children,
  actionKind,
  title,
  ...props
}: AgentDraftActionProps) {
  const { t } = useTranslation();
  const blocked = !completed && failure === "blocked";
  const retry = failure === "retryable" && !blocked && !completed;
  return (
    <AgentPrimaryAction
      {...props}
      completed={completed}
      disabled={disabled || blocked}
      actionKind={retry ? "retry" : actionKind}
      title={blocked ? blockedMessage : title}
    >
      {retry ? (retryLabel ?? t("common.retry")) : children}
    </AgentPrimaryAction>
  );
}

export function AgentDraftAction(props: AgentDraftActionProps) {
  const blocked =
    !props.completed &&
    (props.failure === "blocked" || Boolean(props.failure && props.disabled));
  const retry = !props.completed && !blocked && props.failure === "retryable";
  const focus = useDraftRetryFocus(retry, props.loading);
  const action = (
    <AgentDraftActionControl
      {...props}
      {...focus}
      failure={blocked ? "blocked" : props.failure}
    />
  );
  if (retry) return <AgentDraftRetryAlert>{action}</AgentDraftRetryAlert>;
  return (
    <>
      {blocked && <Alert variant="warning">{props.blockedMessage}</Alert>}
      <AgentActionGroup align="start">{action}</AgentActionGroup>
    </>
  );
}
