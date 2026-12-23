import type * as monaco from "monaco-editor";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import type { MonacoModule } from "@/components/monaco/types";
import {
  type SqlEditorAgentAction as ChatAction,
  handoffSqlEditorAction,
} from "@/modules/sql-editor/model/agentHandoff";
import { useAppStore } from "@/stores/app";

interface UseAIActionsOptions {
  monaco: MonacoModule | null;
  editor: monaco.editor.IStandaloneCodeEditor | null;
  actions: readonly ChatAction[];
  activeStatement?: () => string;
}

/**
 * Registers AI context-menu actions on the underlying Monaco editor.
 * Registration uses public AI availability, not access to private settings.
 */
export function useAIActions({
  monaco,
  editor,
  actions,
  activeStatement,
}: UseAIActionsOptions) {
  const { t } = useTranslation();
  const aiEnabled = useAppStore((s) => s.serverInfo?.aiEnabled);

  useEffect(() => {
    if (!monaco || !editor || aiEnabled !== true) return;
    if (editor.getModel()?.getLanguageId() !== "sql") return;

    const invoke = (action: ChatAction) => {
      const model = editor.getModel();
      const range = editor.getSelection();
      if (!model) return;
      const selected = range ? model.getValueInRange(range) : "";
      const sql =
        selected ||
        (action === "new-chat" ? "" : activeStatement?.() || model.getValue());
      if (
        sql &&
        !handoffSqlEditorAction(
          action,
          sql,
          t(
            `plugin.ai.actions.${action === "new-chat" ? "new-chat-using-selection" : action}`
          )
        )
      ) {
        useAppStore.getState().notify({
          module: "bytebase",
          style: "WARN",
          title: t("plugin.ai.actions.sql-attachment-unavailable"),
        });
      }
    };
    const updateContentEmpty = () => {
      const content = editor.getModel()?.getValue() ?? "";
      contentEmpty.set(content.length === 0);
    };
    const contentEmpty = editor.createContextKey<boolean>(
      "bb.ai.contentEmpty",
      (editor.getModel()?.getValue() ?? "").length === 0
    );
    const selectedContentEmpty = editor.createContextKey<boolean>(
      "bb.ai.selectedContentEmpty",
      true
    );
    const updateSelectedContentEmpty = () => {
      const selection = editor.getSelection();
      const model = editor.getModel();
      if (!selection || !model) {
        selectedContentEmpty.set(true);
        return;
      }
      const selected = model.getValueInRange(selection);
      selectedContentEmpty.set(selected.length === 0);
    };
    updateSelectedContentEmpty();

    const subscriptions: monaco.IDisposable[] = [];
    subscriptions.push(
      editor.onDidChangeModelContent(() => {
        updateContentEmpty();
        updateSelectedContentEmpty();
      })
    );
    subscriptions.push(
      editor.onDidChangeCursorSelection(() => updateSelectedContentEmpty())
    );

    if (actions.includes("explain-code")) {
      subscriptions.push(
        editor.addAction({
          id: "explain-code",
          label: `[AI] ${t("plugin.ai.actions.explain-code")}`,
          precondition: "!bb.ai.contentEmpty",
          contextMenuGroupId: "2_ai_assistant",
          contextMenuOrder: 1,
          run: () => invoke("explain-code"),
        })
      );
    }
    if (actions.includes("find-problems")) {
      subscriptions.push(
        editor.addAction({
          id: "find-problems",
          label: `[AI] ${t("plugin.ai.actions.find-problems")}`,
          precondition: "!bb.ai.contentEmpty",
          contextMenuGroupId: "2_ai_assistant",
          contextMenuOrder: 2,
          run: () => invoke("find-problems"),
        })
      );
    }
    if (actions.includes("new-chat")) {
      subscriptions.push(
        editor.addAction({
          id: "new-chat-using-selection",
          label: `[AI] ${t("plugin.ai.actions.new-chat-using-selection")}`,
          precondition: "!bb.ai.selectedContentEmpty",
          contextMenuGroupId: "2_ai_assistant",
          contextMenuOrder: 2,
          run: () => invoke("new-chat"),
        })
      );
    }
    return () => {
      subscriptions.forEach((sub) => sub.dispose());
    };
  }, [monaco, editor, aiEnabled, actions, activeStatement, t]);
}
