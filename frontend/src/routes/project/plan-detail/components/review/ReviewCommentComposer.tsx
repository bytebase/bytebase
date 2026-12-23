import { Loader2 } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { useCurrentRoute } from "@/app/router";
import { MarkdownEditor } from "@/components/MarkdownEditor";
import { UserAvatar } from "@/components/UserAvatar";
import { Button } from "@/components/ui/button";
import { useCurrentUser } from "@/hooks/useAppState";
import {
  consumePreparedIssueCommentDraft,
  markIssueCommentDraftDelivered,
  persistIssueCommentDraftBestEffort,
  restoreIssueCommentDraft,
} from "@/lib/issueCommentDraft";
import { pushNotification } from "@/stores";
import { useAppStore } from "@/stores/app";

export function ReviewCommentComposer({ issueName }: { issueName: string }) {
  const { t } = useTranslation();
  const route = useCurrentRoute();
  const agentDraftKey =
    typeof route.query.agentCommentDraft === "string"
      ? route.query.agentCommentDraft
      : undefined;
  const currentUser = useCurrentUser();
  const [expanded, setExpanded] = useState(false);
  const [content, setContent] = useState("");
  const [posting, setPosting] = useState(false);

  // Restore the unsent draft on mount / issue change.
  useEffect(() => {
    const draft = restoreIssueCommentDraft(issueName, agentDraftKey);
    setContent(draft);
    setExpanded(Boolean(agentDraftKey && draft));
  }, [agentDraftKey, issueName]);
  useEffect(() => {
    if (agentDraftKey && expanded && content) {
      markIssueCommentDraftDelivered(agentDraftKey, issueName, content);
    }
  }, [agentDraftKey, content, expanded, issueName]);

  const persistDraft = useCallback(
    (value: string) => {
      setContent(value);
      persistIssueCommentDraftBestEffort(issueName, value);
    },
    [issueName]
  );

  const post = async () => {
    if (!content.trim() || posting) return;
    try {
      setPosting(true);
      await useAppStore.getState().createIssueComment({
        issueName,
        comment: content,
      });
      if (agentDraftKey) {
        consumePreparedIssueCommentDraft(agentDraftKey, issueName);
      }
      persistDraft("");
      setExpanded(false);
    } catch (error) {
      pushNotification({
        module: "bytebase",
        style: "CRITICAL",
        title: t("common.failed"),
        description: String(error),
      });
    } finally {
      setPosting(false);
    }
  };

  if (!expanded) {
    return (
      <div className="flex items-center gap-x-3" id="issue-comment-editor">
        <div className="shrink-0 pl-0.5">
          <UserAvatar
            colorSeed={currentUser.email}
            size="sm"
            title={currentUser.title || currentUser.email}
          />
        </div>
        <Button
          appearance="outline"
          className="min-w-0 flex-1 justify-start text-control-placeholder"
          title={t("plan.review.activity.add-a-comment")}
          onClick={() => setExpanded(true)}
          size="md"
          type="button"
        >
          <span className="truncate">
            {t("plan.review.activity.add-a-comment")}
          </span>
        </Button>
      </div>
    );
  }

  return (
    <div className="flex items-start gap-x-3" id="issue-comment-editor">
      <div className="shrink-0 pl-0.5 pt-1">
        <UserAvatar
          colorSeed={currentUser.email}
          size="sm"
          title={currentUser.title || currentUser.email}
        />
      </div>
      <div className="min-w-0 flex-1">
        <MarkdownEditor
          autoFocus={Boolean(agentDraftKey && content)}
          content={content}
          onChange={persistDraft}
          onSubmit={() => void post()}
          placeholder={t("plan.review.activity.add-a-comment")}
        />
        <div className="mt-2 flex items-center justify-end gap-x-2">
          <Button
            onClick={() => setExpanded(false)}
            size="sm"
            appearance="secondary"
          >
            {t("common.cancel")}
          </Button>
          <Button
            disabled={posting || content.trim().length === 0}
            onClick={() => void post()}
            size="sm"
          >
            {posting && <Loader2 className="size-4 animate-spin" />}
            {t("common.comment")}
          </Button>
        </div>
      </div>
    </div>
  );
}
