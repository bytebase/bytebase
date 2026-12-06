import type { ComponentProps } from "react";
import { useTranslation } from "react-i18next";
import { Alert } from "@/components/ui/alert";
import type { DraftHandoffFailure } from "../logic/draftHandoffError";
import { AgentActionGroup } from "./AgentActionGroup";
import { AgentPrimaryAction } from "./AgentPrimaryAction";

type AgentDraftActionProps = ComponentProps<typeof AgentPrimaryAction> & {
  failure?: DraftHandoffFailure;
  blockedMessage: string;
  retryLabel?: string;
};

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
  const { t } = useTranslation();
  const blocked =
    props.failure === "blocked" || Boolean(props.failure && props.disabled);
  return (
    <>
      {!props.completed && props.failure && (
        <Alert variant="warning">
          {blocked ? props.blockedMessage : t("agent.draft-handoff.retry-hint")}
        </Alert>
      )}
      <AgentActionGroup align="start">
        <AgentDraftActionControl
          {...props}
          failure={blocked && !props.completed ? "blocked" : props.failure}
        />
      </AgentActionGroup>
    </>
  );
}
