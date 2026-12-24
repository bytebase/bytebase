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
