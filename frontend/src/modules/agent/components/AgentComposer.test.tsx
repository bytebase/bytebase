import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { createRef } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { AgentComposer } from "./AgentComposer";

afterEach(cleanup);

test("wraps commands before their context column becomes unreadably narrow", () => {
  render(
    <AgentComposer footer={<span>Context and chat tokens</span>} action={<button type="button">Queue</button>}>
      <textarea aria-label="Question" />
    </AgentComposer>
  );
  const context = screen.getByText("Context and chat tokens").parentElement;
  expect(context).toHaveClass("min-w-0", "flex-1", "basis-40", "empty:hidden");
  expect(context?.parentElement).toHaveClass("flex-wrap", "justify-end");
});

test("bounds the composer action slot without changing its ref or command", () => {
  const ref = createRef<HTMLButtonElement>();
  const onClick = vi.fn();
  render(
    <AgentComposer
      footer={<span>Current context</span>}
      action={<button type="button" ref={ref} onClick={onClick}>Send a long localized question</button>}
    >
      <textarea aria-label="Question" />
    </AgentComposer>
  );
  const command = screen.getByRole("button");
  expect(command.parentElement).toHaveClass("min-w-0", "max-w-full", "shrink-0");
  expect(ref.current).toBe(command);
  fireEvent.click(command);
  expect(onClick).toHaveBeenCalledOnce();
  expect(screen.getByRole("textbox", { name: "Question" })).toBeEnabled();
});
