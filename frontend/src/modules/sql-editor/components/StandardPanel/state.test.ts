import { cleanup, fireEvent, render, waitFor } from "@testing-library/react";
import { createElement, useEffect, useState } from "react";
import { afterEach, expect, test, vi } from "vitest";
import type { IStandaloneCodeEditor } from "@/components/monaco/types";
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetTitle,
} from "@/components/ui/sheet";
import {
  activeSQLEditorRef,
  registerSQLEditorFocusTarget,
  requestSQLEditorFocus,
} from "./state";

const disposers: (() => void)[] = [];
const nodes: HTMLElement[] = [];

function target(tabId = "draft", attached = true) {
  const node = document.createElement("div");
  nodes.push(node);
  if (attached) document.body.appendChild(node);
  const focus = vi.fn();
  const editor = {
    getDomNode: () => node,
    focus,
  } as unknown as IStandaloneCodeEditor;
  activeSQLEditorRef.value = editor;
  const register = () => {
    const dispose = registerSQLEditorFocusTarget(tabId, editor);
    disposers.push(dispose);
    return dispose;
  };
  return { node, editor, focus, register };
}

afterEach(() => {
  cleanup();
  requestSQLEditorFocus({ tabId: "discard", isCurrent: () => false });
  for (const dispose of disposers.splice(0)) dispose();
  for (const node of nodes.splice(0)) node.remove();
  activeSQLEditorRef.value = undefined;
});

test("focuses a ready native editor once without editing or changing selection", () => {
  const editor = target();
  editor.register();
  expect(requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true })).toBe(
    true
  );
  editor.register();
  expect(editor.focus).toHaveBeenCalledOnce();
});

test("waits for the matching native editor when Monaco mounts after the drawer closes", () => {
  expect(requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true })).toBe(
    false
  );
  const editor = target();
  editor.register();
  expect(editor.focus).toHaveBeenCalledOnce();
});

test("does not consume a pending request for another tab's native editor", () => {
  requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true });
  const other = target("other");
  other.register();
  expect(other.focus).not.toHaveBeenCalled();
  const editor = target();
  editor.register();
  expect(editor.focus).toHaveBeenCalledOnce();
});

test("discards an intent whose scope has already changed", () => {
  let current = false;
  requestSQLEditorFocus({ tabId: "draft", isCurrent: () => current });
  current = true;
  const editor = target();
  editor.register();
  expect(editor.focus).not.toHaveBeenCalled();
});

test("revalidates and permanently discards a delayed stale intent", () => {
  let current = true;
  requestSQLEditorFocus({ tabId: "draft", isCurrent: () => current });
  current = false;
  const editor = target();
  editor.register();
  current = true;
  editor.register();
  expect(editor.focus).not.toHaveBeenCalled();
});

test("does not focus a detached old native editor while its replacement loads", () => {
  const old = target("draft", false);
  old.register();
  requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true });
  expect(old.focus).not.toHaveBeenCalled();
  const next = target();
  next.register();
  expect(next.focus).toHaveBeenCalledOnce();
});

test.each(["inert", "aria-hidden", "data-base-ui-inert"])(
  "does not focus through a higher %s layer",
  (attribute) => {
    const editor = target();
    editor.node.setAttribute(
      attribute,
      attribute === "aria-hidden" ? "true" : ""
    );
    editor.register();
    requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true });
    editor.node.removeAttribute(attribute);
    editor.register();
    expect(editor.focus).not.toHaveBeenCalled();
  }
);

test("an old registration cannot unregister a newer native editor", () => {
  const old = target();
  const disposeOld = old.register();
  const next = target();
  next.register();
  disposeOld();
  requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true });
  expect(old.focus).not.toHaveBeenCalled();
  expect(next.focus).toHaveBeenCalledOnce();
});

test("restores a ready editor through the shared Sheet's close lifecycle", async () => {
  const editor = target();
  editor.register();
  function Drawer() {
    const [open, setOpen] = useState(true);
    const [closed, setClosed] = useState(false);
    useEffect(() => {
      if (closed)
        requestSQLEditorFocus({ tabId: "draft", isCurrent: () => true });
    }, [closed]);
    return createElement(
      Sheet,
      {
        open,
        onOpenChange: setOpen,
        onOpenChangeComplete: (next) => {
          if (!next) setClosed(true);
        },
      },
      createElement(
        SheetContent,
        { finalFocus: false },
        createElement(SheetTitle, null, "Select database"),
        createElement(SheetClose, null, "Close drawer")
      )
    );
  }
  const view = render(createElement(Drawer));
  await waitFor(() =>
    expect(editor.node).toHaveAttribute("aria-hidden", "true")
  );
  fireEvent.click(view.getByRole("button", { name: "Close drawer" }));
  await waitFor(() => expect(editor.focus).toHaveBeenCalledOnce());
});
