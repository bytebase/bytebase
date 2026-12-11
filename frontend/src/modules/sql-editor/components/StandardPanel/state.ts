import { type IStandaloneCodeEditor } from "@/components/monaco/types";

// Plain mutable holders — only ever read/written imperatively (no React
// subscription), so a `{ value }` object is enough.
export const activeSQLEditorRef: { value: IStandaloneCodeEditor | undefined } =
  {
    value: undefined,
  };

// Connecting a draft can remount Monaco after the drawer has finished closing.
type EditorFocusRequest = { tabId: string; isCurrent: () => boolean };
let pendingFocus: EditorFocusRequest | undefined;
let focusTarget: { tabId: string; editor: IStandaloneCodeEditor } | undefined;

function flushEditorFocus() {
  if (!pendingFocus) return false;
  if (!pendingFocus.isCurrent()) {
    pendingFocus = undefined;
    return false;
  }
  if (
    !focusTarget ||
    focusTarget.tabId !== pendingFocus.tabId ||
    activeSQLEditorRef.value !== focusTarget.editor
  )
    return false;
  const node = focusTarget.editor.getDomNode();
  if (!node?.isConnected) return false;
  if (
    node.closest(
      '[inert], [aria-hidden="true"], [data-base-ui-inert], [hidden]'
    )
  ) {
    pendingFocus = undefined;
    return false;
  }
  pendingFocus = undefined;
  focusTarget.editor.focus();
  return true;
}

export function requestSQLEditorFocus(request: EditorFocusRequest) {
  pendingFocus = request;
  return flushEditorFocus();
}

export function registerSQLEditorFocusTarget(
  tabId: string,
  editor: IStandaloneCodeEditor
) {
  const target = { tabId, editor };
  focusTarget = target;
  flushEditorFocus();
  return () => {
    if (focusTarget === target) focusTarget = undefined;
  };
}

/**
 * Tracks the live "active statement" — Monaco's delimited statement under
 * the cursor, or the full editor content as fallback. The React
 * `SQLEditor` writes here via `onActiveContentChange`; the React
 * `EditorMain` reads it when the toolbar's "Run" button is pressed.
 */
export const activeStatementRef: { value: string } = { value: "" };
