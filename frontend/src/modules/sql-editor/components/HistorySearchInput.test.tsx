import type { ReactElement } from "react";
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

import { HistorySearchInput } from "./HistorySearchInput";

describe("HistorySearchInput", () => {
  let container: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;

  beforeEach(() => {
    vi.useFakeTimers();
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(() => {
    act(() => root.unmount());
    container.remove();
    vi.useRealTimers();
  });

  const render = (element: ReactElement) => {
    act(() => root.render(element));
    return container.querySelector("input") as HTMLInputElement;
  };

  const type = (input: HTMLInputElement, value: string) => {
    act(() => {
      Object.getOwnPropertyDescriptor(
        HTMLInputElement.prototype,
        "value"
      )?.set?.call(input, value);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  };

  const paste = (input: HTMLInputElement, text: string) => {
    const event = new Event("paste", { bubbles: true, cancelable: true });
    Object.defineProperty(event, "clipboardData", {
      value: { getData: (format: string) => (format === "text/plain" ? text : "") },
    });
    act(() => {
      input.dispatchEvent(event);
    });
    return event;
  };

  test("renders a single-line search control with the supplied placeholder", () => {
    const input = render(
      <HistorySearchInput value="" onChange={() => {}} placeholder="Search SQL" />
    );
    expect(input).not.toBeNull();
    expect(input.placeholder).toBe("Search SQL");
    expect(container.querySelector("textarea")).toBeNull();
  });

  test("shows typing immediately and emits the latest value after 300 ms", () => {
    const onChange = vi.fn();
    const input = render(<HistorySearchInput value="" onChange={onChange} />);

    type(input, "SEL");
    act(() => vi.advanceTimersByTime(200));
    type(input, "SELECT");
    expect(input.value).toBe("SELECT");
    act(() => vi.advanceTimersByTime(299));
    expect(onChange).not.toHaveBeenCalled();
    act(() => vi.advanceTimersByTime(1));
    expect(onChange).toHaveBeenCalledExactlyOnceWith("SELECT");
  });

  test.each([
    ["SELECT\n*\nFROM\norders", "SELECT * FROM orders"],
    ["SELECT\r\n\tid\r\nFROM\torders", "SELECT id FROM orders"],
  ])("normalizes pasted SQL whitespace before insertion: %s", (text, expected) => {
    const onChange = vi.fn();
    const input = render(<HistorySearchInput value="" onChange={onChange} />);

    const event = paste(input, text);
    expect(event.defaultPrevented).toBe(true);
    expect(input.value).toBe(expected);
    expect(onChange).not.toHaveBeenCalled();
    act(() => vi.advanceTimersByTime(300));
    expect(onChange).toHaveBeenCalledExactlyOnceWith(expected);
  });

  test("replaces the current selection without joining tokens at newline boundaries", () => {
    const onChange = vi.fn();
    const input = render(
      <HistorySearchInput value="SELECT old FROM orders" onChange={onChange} />
    );
    input.setSelectionRange(6, 11);

    paste(input, "\r\naccount_id\n");

    expect(input.value).toBe("SELECT account_id FROM orders");
    expect(input.selectionStart).toBe(18);
    expect(input.selectionEnd).toBe(18);
    act(() => vi.advanceTimersByTime(300));
    expect(onChange).toHaveBeenCalledExactlyOnceWith(
      "SELECT account_id FROM orders"
    );
  });

  test("inserts normalized text at the caret while preserving surrounding text", () => {
    const onChange = vi.fn();
    const input = render(
      <HistorySearchInput value="SELECT FROM orders" onChange={onChange} />
    );
    input.setSelectionRange(7, 7);

    paste(input, "id,\n\tname\n");

    expect(input.value).toBe("SELECT id, name FROM orders");
    expect(input.selectionStart).toBe(16);
    act(() => vi.advanceTimersByTime(300));
    expect(onChange).toHaveBeenCalledExactlyOnceWith("SELECT id, name FROM orders");
  });

  test("clears a pending draft immediately before the controlled value catches up", () => {
    const onChange = vi.fn();
    const input = render(<HistorySearchInput value="" onChange={onChange} />);
    expect(container.querySelector("[data-clear-search]")).toBeNull();

    type(input, "SELECT pending");
    act(() => vi.advanceTimersByTime(200));
    const clear = container.querySelector(
      "[data-clear-search]"
    ) as HTMLButtonElement;
    expect(clear).not.toBeNull();
    act(() => clear.click());

    const clearedInput = container.querySelector("input") as HTMLInputElement;
    expect(clearedInput.value).toBe("");
    expect(document.activeElement).toBe(clearedInput);
    expect(container.querySelector("[data-clear-search]")).toBeNull();
    expect(onChange).toHaveBeenCalledExactlyOnceWith("");
    act(() => vi.advanceTimersByTime(600));
    expect(onChange).toHaveBeenCalledExactlyOnceWith("");
  });

  test("clears the controlled search value and keeps input focus", () => {
    const onChange = vi.fn();
    function ControlledSearch() {
      const [value, setValue] = useState("SELECT 1");
      return (
        <HistorySearchInput
          value={value}
          onChange={(next) => {
            setValue(next);
            onChange(next);
          }}
        />
      );
    }
    render(<ControlledSearch />);
    const clear = container.querySelector(
      "[data-clear-search]"
    ) as HTMLButtonElement;
    expect(clear.getAttribute("aria-label")).toBe("common.clear");
    expect(clear.querySelector("svg")).toHaveAttribute("width", "14");
    expect(clear.querySelector("svg")).toHaveAttribute("height", "14");
    act(() => clear.click());

    const input = container.querySelector("input") as HTMLInputElement;
    expect(input.value).toBe("");
    expect(document.activeElement).toBe(input);
    expect(onChange).toHaveBeenCalledExactlyOnceWith("");
  });

  test("synchronizes an external value change and cancels the pending draft", () => {
    const onChange = vi.fn();
    const input = render(<HistorySearchInput value="old" onChange={onChange} />);
    type(input, "pending");
    render(<HistorySearchInput value="updated" onChange={onChange} />);

    expect(input.value).toBe("updated");
    act(() => vi.advanceTimersByTime(300));
    expect(onChange).not.toHaveBeenCalled();
  });
});
