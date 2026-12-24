import { act, type ReactElement } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import { AlertActions } from "@/components/ui/alert";
import { AgentPrimaryAction, AgentPrimaryActionLink } from "./AgentPrimaryAction";

const mocks = vi.hoisted(() => ({ push: vi.fn() }));
vi.mock("@/app/router", () => ({
  router: { resolve: () => ({ href: "/settings/global-masking" }), push: mocks.push },
}));

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const roots: Root[] = [];
function render(element: ReactElement) {
  const container = document.createElement("div");
  const root = createRoot(container);
  roots.push(root);
  act(() => root.render(element));
  return container;
}
afterEach(() => {
  act(() => { for (const root of roots.splice(0)) root.unmount(); });
  vi.clearAllMocks();
});

function expectResponseCommand(action: Element) {
  expect(action).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "text-xs", "leading-4", "gap-1.5");
  expect(action).not.toHaveClass("h-7", "h-8", "min-h-8", "px-3", "py-1.5", "text-compact", "leading-5", "gap-2");
}

function expectTrailingIcon(action: Element, iconClass: string) {
  const icon = action.lastElementChild!;
  expect(icon).toHaveClass(iconClass, "shrink-0");
  expect(icon).toHaveAttribute("width", "14");
  expect(icon).toHaveAttribute("height", "14");
  expect(Array.from(icon.classList).filter((name) => name.startsWith("size-"))).toEqual([]);
}

describe("AgentPrimaryAction", () => {
  test.each(
    (["open", "view", "retry"] as const).flatMap((actionKind) =>
      [false, true].map((link) => ({ actionKind, link }))
    )
  )("can hide the idle $actionKind icon without changing sizing or activation for link=$link", ({ actionKind, link }) => {
    const click = vi.fn();
    const container = render(link
      ? <AgentPrimaryActionLink actionKind={actionKind} showIcon={false} to="/settings/global-masking" onClick={click}>Review SQL fix</AgentPrimaryActionLink>
      : <AgentPrimaryAction actionKind={actionKind} showIcon={false} onClick={click}>Review SQL fix</AgentPrimaryAction>);
    const action = container.querySelector<HTMLButtonElement | HTMLAnchorElement>("button, a")!;

    expectResponseCommand(action);
    expect(action).toHaveTextContent("Review SQL fix");
    expect(action.title).toBe("Review SQL fix");
    expect(action.querySelector("svg")).toBeNull();
    expect(action).not.toHaveAttribute("showIcon");
    act(() => action.click());
    expect(click).toHaveBeenCalledOnce();
    expect(mocks.push).toHaveBeenCalledTimes(link ? 1 : 0);
  });

  test.each(
    [
      { loading: true, completed: false, icon: "lucide-loader-circle" },
      { loading: false, completed: true, icon: "lucide-check" },
    ].flatMap((presentation) => [false, true].map((link) => ({ ...presentation, link })))
  )("retains $icon status feedback with hidden action icons for link=$link", ({ icon, link, ...presentation }) => {
    const click = vi.fn();
    const container = render(link
      ? <AgentPrimaryActionLink actionKind="view" showIcon={false} {...presentation} to="/settings/global-masking" onClick={click}>Review SQL fix</AgentPrimaryActionLink>
      : <AgentPrimaryAction actionKind="view" showIcon={false} {...presentation} onClick={click}>Review SQL fix</AgentPrimaryAction>);
    const action = container.querySelector<HTMLButtonElement | HTMLAnchorElement>("button, a")!;

    expectResponseCommand(action);
    expectTrailingIcon(action, icon);
    if (link) expect(action).toHaveAttribute("aria-disabled", "true");
    else expect(action).toBeDisabled();
    act(() => action.click());
    expect(click).not.toHaveBeenCalled();
    expect(mocks.push).not.toHaveBeenCalled();
  });

  test.each([false, true])("keeps a secondary view action transparent with regular sizing for link=%s", (link) => {
    const control = link
      ? <AgentPrimaryActionLink emphasis="secondary" actionKind="view" to="/settings/global-masking">View suggestion</AgentPrimaryActionLink>
      : <AgentPrimaryAction emphasis="secondary" actionKind="view">View suggestion</AgentPrimaryAction>;
    const container = render(<AlertActions>{control}</AlertActions>);
    const action = container.querySelector("button, a")!;
    expectResponseCommand(action);
    expect(action).toHaveClass("border", "border-control-border", "bg-transparent", "text-control");
    expect(action).not.toHaveClass("bg-accent/10", "bg-control-bg", "bg-background", "text-accent");
    expect(action).not.toHaveAttribute("data-agent-primary-action");
    expect(action).toHaveAttribute("data-agent-secondary-action");
    expectTrailingIcon(action, "lucide-eye");
  });

  test("uses a neutral retry command with a trailing retry icon", () => {
    const click = vi.fn();
    const container = render(<AgentPrimaryAction actionKind="retry" onClick={click}>Retry</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expectResponseCommand(button);
    expect(button).toHaveClass("border", "bg-transparent", "text-control");
    expect(button).not.toHaveClass("bg-accent/10", "text-accent");
    expectTrailingIcon(button, "lucide-refresh-cw");
    act(() => button.click());
    expect(click).toHaveBeenCalledOnce();
  });
  test("uses the regular response-command contract for view actions", () => {
    const container = render(<AgentPrimaryAction actionKind="view">View suggestion</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expectResponseCommand(button);
    expect(button.firstElementChild).toHaveTextContent("View suggestion");
    expectTrailingIcon(button, "lucide-eye");
  });
  test("uses a regular response command with a persistent accent tint and navigation icon", () => {
    const click = vi.fn();
    const container = render(<AgentPrimaryAction onClick={click}>Open rule draft</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expectResponseCommand(button);
    expect(button).toHaveClass("text-accent", "bg-accent/10", "hover:bg-accent/15");
    expect(button).not.toHaveClass("bg-transparent", "border", "hover:underline");
    expect(button.title).toBe("Open rule draft");
    expect(button.querySelector("span")).toHaveClass("min-w-0", "wrap-anywhere");
    expect(button.querySelector("span")).not.toHaveClass("truncate");
    expectTrailingIcon(button, "lucide-arrow-up-right");
    act(() => button.click());
    expect(click).toHaveBeenCalledOnce();
  });

  test.each([
    { actionKind: "apply" as const, loading: false, completed: false, icon: null, disabled: false },
    { actionKind: "apply" as const, loading: true, completed: false, icon: "lucide-loader-circle", disabled: true },
    { actionKind: "apply" as const, loading: false, completed: true, icon: "lucide-check", disabled: true },
  ])("keeps content-sized controls for $icon", ({ icon, disabled, ...presentation }) => {
    const click = vi.fn();
    const container = render(<AgentPrimaryAction {...presentation} onClick={click}>Apply to draft</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expectResponseCommand(button);
    if (icon) expectTrailingIcon(button, icon);
    else expect(button.querySelector("svg")).toBeNull();
    expect(button.disabled).toBe(disabled);
    act(() => button.click());
    expect(click).toHaveBeenCalledTimes(disabled ? 0 : 1);
  });

  test("renders an idle Apply link as text only without changing navigation", () => {
    const container = render(<AgentPrimaryActionLink actionKind="apply" to="/settings/global-masking">Apply to draft</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
    expectResponseCommand(link);
    expect(link).toHaveTextContent("Apply to draft");
    expect(link.title).toBe("Apply to draft");
    expect(link.querySelector("svg")).toBeNull();
    act(() => link.click());
    expect(mocks.push).toHaveBeenCalledWith("/settings/global-masking");
  });

  test.each([
    { loading: true, completed: false, icon: "lucide-loader-circle" },
    { loading: false, completed: true, icon: "lucide-check" },
  ])("preserves $icon feedback for Apply links", ({ icon, ...presentation }) => {
    const container = render(<AgentPrimaryActionLink actionKind="apply" {...presentation} to="/settings/global-masking">Apply to draft</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
    expectResponseCommand(link);
    expectTrailingIcon(link, icon);
    expect(link.getAttribute("aria-disabled")).toBe("true");
    act(() => link.click());
    expect(mocks.push).not.toHaveBeenCalled();
  });

  test("retains an explicit disabled state", () => {
    const container = render(<AgentPrimaryAction disabled>Open rule draft</AgentPrimaryAction>);
    expect(container.querySelector("button")?.disabled).toBe(true);
  });

  test("preserves native navigation and modified-click behavior for links", () => {
    const container = render(<AgentPrimaryActionLink to="/settings/global-masking">Open masking settings</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
    expect(link.getAttribute("href")).toBe("/settings/global-masking");
    expectResponseCommand(link);
    expect(link).toHaveClass("text-accent", "bg-accent/10", "hover:bg-accent/15");
    expect(link).not.toHaveClass("bg-transparent", "border");
    expect(link.title).toBe("Open masking settings");
    expectTrailingIcon(link, "lucide-arrow-up-right");
    act(() => link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, metaKey: true })));
    expect(mocks.push).not.toHaveBeenCalled();
    act(() => link.click());
    expect(mocks.push).toHaveBeenCalledWith("/settings/global-masking");
  });

  test("uses the same regular command and neutral retry presentation for links", () => {
    const container = render(<AgentPrimaryActionLink actionKind="retry" to="/settings/global-masking">Retry</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
    expectResponseCommand(link);
    expect(link).toHaveClass("border", "bg-transparent", "text-control");
    expect(link).not.toHaveClass("bg-accent/10", "text-accent");
    expectTrailingIcon(link, "lucide-refresh-cw");
    act(() => link.click());
    expect(mocks.push).toHaveBeenCalledWith("/settings/global-masking");
  });

  test("retains the opted-in neutral alert presentation for links", () => {
    const container = render(
      <AlertActions>
        <AgentPrimaryActionLink to="/settings/global-masking">
          Open masking settings
        </AgentPrimaryActionLink>
      </AlertActions>
    );
    const link = container.querySelector("a")!;

    expect(link).toHaveClass("border", "border-control-border", "bg-background", "text-control", "hover:bg-control-bg-hover", "hover:text-control-hover");
    expect(link).not.toHaveClass("bg-accent/10", "text-accent", "hover:bg-accent/15");
    act(() => link.click());
    expect(mocks.push).toHaveBeenCalledWith("/settings/global-masking");
  });

  test("does not navigate a loading link", () => {
    const container = render(<AgentPrimaryActionLink to="/settings/global-masking" loading>Open masking settings</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
    expect(link.getAttribute("aria-disabled")).toBe("true");
    act(() => link.click());
    expect(mocks.push).not.toHaveBeenCalled();
  });

  test.each([false, true])("wraps a long label without clipping or shrinking its icon for link=%s", (link) => {
    const label = "Open the workspace AI assistant configuration settings and review the current provider";
    const container = render(link
      ? <AgentPrimaryActionLink to="/settings/global-masking">{label}</AgentPrimaryActionLink>
      : <AgentPrimaryAction>{label}</AgentPrimaryAction>);
    const action = container.querySelector("button, a")!;
    const content = action.querySelector("span")!;

    expectResponseCommand(action);
    expect(action).toHaveClass("min-w-0", "max-w-full", "whitespace-normal");
    expect(action).not.toHaveClass("whitespace-nowrap");
    expect(content).toHaveTextContent(label);
    expect(content).toHaveClass("min-w-0", "wrap-anywhere");
    expect(content).not.toHaveClass("truncate");
    expectTrailingIcon(action, "lucide-arrow-up-right");
  });
});
