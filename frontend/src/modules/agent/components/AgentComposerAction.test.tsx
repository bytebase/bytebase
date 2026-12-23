import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Send } from "lucide-react";
import { createRef } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { AgentComposerAction } from "./AgentComposerAction";

afterEach(cleanup);

describe("AgentComposerAction", () => {
  test("keeps the full accessible command while compacting its visible label", () => {
    render(<AgentComposerAction icon={Send}>Queue this follow-up question after the current response</AgentComposerAction>);
    const button = screen.getByRole("button", { name: "Queue this follow-up question after the current response" });
    expect(button).toHaveClass("h-7", "w-7", "px-0", "@lg/agent-composer:w-auto", "@lg/agent-composer:px-2", "max-w-32");
    expect(button).not.toHaveClass("h-auto", "whitespace-normal", "wrap-anywhere");
    expect(button.querySelector("span")).toHaveClass("hidden", "truncate", "@lg/agent-composer:block");
    expect(button.querySelector("svg")).toHaveAttribute("width", "16");
    expect(button.querySelector("svg")).toHaveClass("@lg/agent-composer:size-3.5");
  });

  test("preserves submit semantics, refs, and disabled commands", () => {
    const ref = createRef<HTMLButtonElement>();
    const onSubmit = vi.fn(event => event.preventDefault());
    const view = render(<form onSubmit={onSubmit}><AgentComposerAction type="submit" icon={Send} ref={ref}>Send</AgentComposerAction></form>);
    expect(ref.current).toBe(screen.getByRole("button", { name: "Send" }));
    fireEvent.click(ref.current!);
    expect(onSubmit).toHaveBeenCalledOnce();
    view.rerender(<form onSubmit={onSubmit}><AgentComposerAction type="submit" icon={Send} ref={ref} disabled>Send</AgentComposerAction></form>);
    fireEvent.click(ref.current!);
    expect(onSubmit).toHaveBeenCalledOnce();
  });
});
