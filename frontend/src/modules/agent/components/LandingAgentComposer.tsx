import { Send } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { router } from "@/app/router";
import {
  SQL_EDITOR_HOME_MODULE,
  SQL_EDITOR_PROJECT_MODULE,
} from "@/app/router/handles";
import { projectNamePrefix } from "@/lib/resourceName";
import { cn } from "@/lib/utils";
import { isSqlEditorWorkspaceLandingRoute } from "@/modules/sql-editor/model/landing";
import { getSQLEditorEditorState } from "@/modules/sql-editor/store/editor";
import { getCurrentSQLEditorTab } from "@/modules/sql-editor/store/tab";
import { type AppStoreState, useAppStore } from "@/stores/app";
import { UNKNOWN_USER_NAME } from "@/types/v1/user";
import { captureAgentPageSnapshot } from "../logic/capturePage";
import type { LandingStarterId } from "../logic/landingStarters";
import { isAgentSendShortcut } from "../logic/sendShortcut";
import {
  getSqlEditorLandingStarterIds,
  SQL_EDITOR_LANDING_STARTER_KEYS,
  SQL_EDITOR_LANDING_STARTER_PROMPT_KEYS,
} from "../logic/sqlEditorLandingStarters";
import type { AgentChatSnapshot, AgentDraft } from "../logic/types";
import { useAgentStore } from "../store/agent";
import { AgentComposer } from "./AgentComposer";
import { AgentComposerAction } from "./AgentComposerAction";
import { AgentMentionTextarea } from "./AgentMentionTextarea";
import { AgentResourcePicker } from "./AgentResourcePicker";
import { LandingStarterSelector } from "./LandingStarterSelector";
import { useAgentResourceDraft } from "./useAgentResourceDraft";

type LandingAgentComposerProps = {
  contextName: string;
  contextTitle: string;
  workspaceName: string;
  placeholder: string;
  compact?: boolean;
} & (
  | { sqlEditor: true; starterIds?: never }
  | { sqlEditor?: false; starterIds: LandingStarterId[] }
);

function sqlOwnerKey(
  app: Pick<AppStoreState, "workspace" | "currentUser" | "currentUserName">
) {
  const { workspace, currentUser, currentUserName } = app;
  if (
    !workspace?.name ||
    !currentUser?.name ||
    currentUser.name === UNKNOWN_USER_NAME ||
    !currentUser.email ||
    currentUser.workspace !== workspace.name ||
    (currentUserName !== undefined && currentUserName !== currentUser.name)
  )
    return;
  return JSON.stringify([workspace.name, currentUser.name, currentUser.email]);
}

export function LandingAgentComposer({
  contextName,
  contextTitle,
  workspaceName,
  placeholder,
  starterIds,
  sqlEditor = false,
  compact = false,
}: LandingAgentComposerProps) {
  const { t } = useTranslation();
  const renderedOwner = useAppStore(sqlOwnerKey);
  const sendWithEnter = useAgentStore((s) => s.preferences.sendWithEnter);
  const [draft, setDraft] = useState<AgentDraft>({ text: "" });
  const {
    textareaRef,
    mentions,
    references,
    hasInvalidReferences,
    hasUnboundMention,
    onChange,
    onDeleteMention,
    handleKeyDown,
    pickerProps,
  } = useAgentResourceDraft({ draft, onDraftChange: setDraft });
  const prompt = draft.text;

  const selectChat = () => {
    const store = useAgentStore.getState();
    let page: AgentChatSnapshot = {
      path: `${window.location.pathname}${window.location.search}${window.location.hash}`,
      title: document.title,
    };
    if (sqlEditor) {
      const app = useAppStore.getState();
      const expectedProject =
        contextName === workspaceName ? undefined : contextName;
      const matchesLandingScope = () => {
        const route = router.currentRoute.value;
        if (!expectedProject) return isSqlEditorWorkspaceLandingRoute(route);
        const projectInQuery =
          typeof route.query.project === "string" && route.query.project.trim()
            ? route.query.project
            : undefined;
        const routeProject =
          route.name === SQL_EDITOR_PROJECT_MODULE
            ? route.params.project
            : route.name === SQL_EDITOR_HOME_MODULE
              ? projectInQuery
              : undefined;
        const editor = getSQLEditorEditorState();
        return (
          typeof routeProject === "string" &&
          `${projectNamePrefix}${routeProject}` === expectedProject &&
          (!projectInQuery ||
            `${projectNamePrefix}${projectInQuery}` === expectedProject) &&
          editor.projectContextReady &&
          (editor.project || undefined) === expectedProject &&
          !getCurrentSQLEditorTab()
        );
      };
      if (
        !renderedOwner ||
        !matchesLandingScope() ||
        sqlOwnerKey(app) !== renderedOwner ||
        app.workspace?.name !== workspaceName ||
        store.workspaceName !== workspaceName ||
        store.userEmail !== app.currentUser?.email
      )
        return;
      let captured: AgentChatSnapshot | undefined;
      try {
        captured = captureAgentPageSnapshot();
      } catch {
        return;
      }
      const snapshot = captured?.sqlEditor;
      const live = useAgentStore.getState();
      if (
        !captured ||
        !snapshot ||
        snapshot.project !== expectedProject ||
        Object.keys(snapshot).some(
          (key) => key !== "version" && key !== "project"
        ) ||
        sqlOwnerKey(useAppStore.getState()) !== renderedOwner ||
        !matchesLandingScope() ||
        live.workspaceName !== workspaceName ||
        live.userEmail !== app.currentUser?.email
      )
        return;
      page = captured;
    }
    const chat = store.selectOrCreateChatForContext(
      contextName,
      page,
      workspaceName
    );
    if (!chat) return;
    return { store, chat, page };
  };

  const sendMessage = () => {
    const text = prompt.trim();
    if (!text || hasUnboundMention || hasInvalidReferences) return;
    const selected = selectChat();
    if (!selected) return;
    const { store, chat, page } = selected;
    const previousQueuedId = sqlEditor
      ? store.queuedUserMessagesByChatId[chat.id]?.id
      : undefined;
    store.queueUserMessage({
      chatId: chat.id,
      text,
      page,
      ...(sqlEditor ? { runMode: "default" as const } : {}),
      ...(references[0] ? { resourceReference: references[0] } : {}),
      ...(references.length > 1 ? { resourceReferences: references } : {}),
    });
    if (sqlEditor) {
      const queued =
        useAgentStore.getState().queuedUserMessagesByChatId[chat.id];
      if (!queued || queued.id === previousQueuedId) return;
    }
    store.open();
    setDraft({ text: "" });
  };

  const sendStarter = (text: string, starterId?: LandingStarterId) => {
    const selected = selectChat();
    if (!selected) return;
    const { store, chat, page } = selected;
    const previousQueuedId = sqlEditor
      ? store.queuedUserMessagesByChatId[chat.id]?.id
      : undefined;
    store.queueUserMessage({
      chatId: chat.id,
      text,
      page,
      ...(sqlEditor
        ? { runMode: "default" as const }
        : { runMode: "read-only" as const, starterId }),
    });
    if (sqlEditor) {
      const queued =
        useAgentStore.getState().queuedUserMessagesByChatId[chat.id];
      if (!queued || queued.id === previousQueuedId) return;
    }
    store.open();
  };

  return (
    <form
      className={cn(
        "min-w-0",
        !sqlEditor && "touch-ui:[&_[data-agent-composer-footer]]:pt-2"
      )}
      onSubmit={(event) => {
        event.preventDefault();
        sendMessage();
      }}
    >
      <AgentComposer
        header={
          sqlEditor ? (
            <LandingStarterSelector
              starterIds={getSqlEditorLandingStarterIds(
                contextName === workspaceName ? undefined : contextName
              )}
              getLabel={(id) => t(SQL_EDITOR_LANDING_STARTER_KEYS[id])}
              onSelect={(id) =>
                sendStarter(
                  t(SQL_EDITOR_LANDING_STARTER_PROMPT_KEYS[id], {
                    project:
                      contextName === workspaceName ? undefined : contextName,
                  })
                )
              }
            />
          ) : (
            <div className="touch-ui:not-empty:pb-2 touch-ui:[&_button]:hit-area">
              <LandingStarterSelector
                starterIds={starterIds ?? []}
                onSelect={(id) =>
                  sendStarter(t(`agent.landing-starters.${id}`), id)
                }
              />
            </div>
          )
        }
        footer={
          <span className="min-w-0 max-w-full truncate" title={contextTitle}>
            {contextTitle}
          </span>
        }
        action={
          <AgentComposerAction
            icon={Send}
            className={sqlEditor ? undefined : "touch-ui:hit-area"}
            type="submit"
            disabled={
              !prompt.trim() || hasUnboundMention || hasInvalidReferences
            }
          >
            {t("agent.send")}
          </AgentComposerAction>
        }
      >
        <AgentMentionTextarea
          textareaRef={textareaRef}
          mentions={mentions.map(({ resource, range }) => ({
            range,
            label: resource.label,
          }))}
          onDeleteMention={onDeleteMention}
          size="md"
          rows={compact ? 1 : 2}
          value={prompt}
          aria-label={placeholder}
          placeholder={`${placeholder} · ${sendWithEnter ? t("agent.input-keyboard-hint") : t("agent.input-keyboard-hint-newline")}`}
          className={cn(
            "resize-none border-0 focus:border-0 focus:ring-0",
            !sqlEditor && "placeholder-shown:field-sizing-content",
            compact ? "min-h-12 overflow-y-auto" : "min-h-20"
          )}
          onChange={onChange}
          onKeyDown={(event) => {
            if (handleKeyDown(event)) return;
            if (isAgentSendShortcut(event.nativeEvent, sendWithEnter)) {
              event.preventDefault();
              sendMessage();
            }
          }}
        />
        <AgentResourcePicker
          {...pickerProps}
          workspaceName={workspaceName}
          requireProjectForDatabases={sqlEditor}
          projectName={
            contextName.startsWith(projectNamePrefix) ? contextName : undefined
          }
        />
      </AgentComposer>
    </form>
  );
}
