import { act, type ComponentProps } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { AgentDraftAction, AgentDraftActionControl } from "./AgentDraftAction";

vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));
vi.mock("@/app/router", () => ({ router: { resolve: () => ({ href: "/" }), push: vi.fn() } }));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const roots: Root[] = [];
const containers: HTMLElement[] = [];
function render(props: Partial<ComponentProps<typeof AgentDraftAction>> = {}) {
  const container = document.createElement("div");
  document.body.append(container);
  containers.push(container);
  const root = createRoot(container);
  roots.push(root);
  const click = vi.fn();
  const initial = { children: "Apply to draft", actionKind: "apply" as const, blockedMessage: "Prepare a new draft.", onClick: click, ...props };
  act(() => root.render(<AgentDraftAction {...initial} />));
  return { container, root, click, initial, button: container.querySelector("button")! };
}
afterEach(() => {
  act(() => { for (const root of roots.splice(0)) root.unmount(); });
  for (const container of containers.splice(0)) container.remove();
});

describe("AgentDraftAction", () => {
  test("keeps the original action before a failure", () => {
    const { container, button } = render();
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(button).toHaveTextContent("Apply to draft");
    expect(button).toBeEnabled();
  });

  test("disables a blocked action and exposes its reason without replay", () => {
    const { container, button, click } = render({ failure: "blocked" });
    expect(container.querySelector('[role="alert"]')).toHaveTextContent("Prepare a new draft.");
    expect(button).toBeDisabled();
    expect(button.title).toBe("Prepare a new draft.");
    act(() => button.click());
    expect(click).not.toHaveBeenCalled();
  });

  test("uses a neutral Retry and matching temporary guidance", () => {
    const { container, button, click } = render({ failure: "retryable" });
    const warning = container.querySelector('[role="alert"]')!;
    expect(warning).toHaveTextContent("agent.draft-handoff.retry-hint");
    expect(warning).toHaveClass("bg-warning/10", "text-main");
    expect(warning.querySelector('[data-slot="alert-footer"] [data-slot="alert-actions"]')).toContainElement(button);
    expect(container.querySelectorAll("button")).toHaveLength(1);
    expect(button).toHaveTextContent("common.retry");
    expect(button).toHaveClass("border", "text-control");
    expect(button).not.toHaveClass("bg-accent/10");
    expect(button).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "gap-1.5", "text-xs", "leading-4");
    expect(button.firstElementChild).toHaveTextContent("common.retry");
    expect(button.lastElementChild).toHaveClass("lucide-refresh-cw", "shrink-0");
    expect(button.lastElementChild).toHaveAttribute("width", "14");
    act(() => button.click());
    expect(click).toHaveBeenCalledOnce();
  });

  test("does not offer Retry when the draft has disappeared", () => {
    const { container, button } = render({ failure: "retryable", disabled: true });
    expect(container.querySelector('[role="alert"]')).toHaveTextContent("Prepare a new draft.");
    expect(button).toHaveTextContent("Apply to draft");
    expect(button).toBeDisabled();
  });

  test("keeps keyboard focus on the command when it moves into the alert", () => {
    const { container, root, initial, button } = render();
    button.focus();
    act(() => button.click());
    act(() => root.render(<AgentDraftAction {...initial} loading />));
    act(() => root.render(<AgentDraftAction {...initial} failure="retryable" retryLabel="Retry selector" />));
    const retry = container.querySelector('[data-slot="alert-actions"] button');
    expect(retry).toHaveFocus();
    expect(retry).toHaveTextContent("Retry selector");
    expect(container.querySelectorAll("button")).toHaveLength(1);
  });

  test("does not reclaim focus after the user leaves a pending action", () => {
    const { container, root, initial, button } = render();
    const input = document.createElement("input");
    container.after(input);
    containers.push(input);
    button.focus();
    act(() => button.click());
    act(() => root.render(<AgentDraftAction {...initial} loading />));
    input.focus();
    input.blur();
    act(() => root.render(<AgentDraftAction {...initial} failure="retryable" />));
    expect(container.querySelector("button")).not.toHaveFocus();
  });

  test.each(["blocked", "retryable"] as const)("keeps completion final after %s and hides obsolete failures", (failure) => {
    const { container, button } = render({ completed: true, failure, children: "Applied to draft" });
    expect(container.querySelector('[role="alert"]')).toBeNull();
    expect(button).toHaveTextContent("Applied to draft");
    expect(button).toBeDisabled();
    expect(button.title).toBe("Applied to draft");
  });

  test("disables Retry while its member-requested attempt is pending", () => {
    const { button } = render({ failure: "retryable", loading: true });
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(button).toBeDisabled();
  });

  test("keeps a temporarily disabled retry mode distinct from a blocked proposal", () => {
    const { root, initial, container } = render();
    act(() => root.render(<AgentDraftActionControl {...initial} failure="retryable" disabled />));
    const button = container.querySelector("button")!;
    expect(button).toHaveTextContent("common.retry");
    expect(button.title).toBe("common.retry");
    expect(button).toBeDisabled();
  });
});
