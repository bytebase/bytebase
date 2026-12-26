import { fireEvent, renderHook } from "@testing-library/react";
import { expect, test } from "vitest";
import { useKeyboardNavigation } from "./useKeyboardNavigation";

test("distinguishes Tab navigation from typing after a pointer press, including in portals", () => {
  const { unmount } = renderHook(useKeyboardNavigation);
  const input = document.createElement("input");
  document.body.append(input);
  const keyboard = () =>
    document.documentElement.hasAttribute("data-keyboard-navigation");
  try {
    fireEvent.keyDown(document.body, { key: "Tab" });
    expect(keyboard()).toBe(true);
    fireEvent.pointerDown(input);
    fireEvent.keyDown(input, { key: "a" });
    expect(keyboard()).toBe(false);
    fireEvent.keyDown(input, { key: "Tab", shiftKey: true });
    expect(keyboard()).toBe(true);
  } finally {
    input.remove();
    unmount();
  }
  fireEvent.keyDown(document.body, { key: "Tab" });
  expect(keyboard()).toBe(false);
});

test.each(["input", "textarea"])(
  "editing shortcuts preserve the current focus mode for %s",
  (tag) => {
    const { unmount } = renderHook(useKeyboardNavigation);
    const field = document.createElement(tag);
    document.body.append(field);
    const root = document.documentElement;
    try {
      fireEvent.pointerDown(field);
      for (const event of [
        { key: "Control", ctrlKey: true },
        { key: "a", ctrlKey: true },
        { key: "Meta", metaKey: true },
        { key: "v", metaKey: true },
      ]) {
        fireEvent.keyDown(field, event);
        expect(root).not.toHaveAttribute("data-keyboard-navigation");
      }
      fireEvent.keyDown(field, { key: "Tab" });
      fireEvent.keyDown(field, { key: "c", metaKey: true });
      expect(root).toHaveAttribute("data-keyboard-navigation");
    } finally {
      field.remove();
      unmount();
    }
  }
);
