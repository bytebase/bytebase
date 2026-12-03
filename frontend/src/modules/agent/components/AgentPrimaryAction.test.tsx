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

describe("AgentPrimaryAction", () => {
  test("uses a compact trailing preview icon for view actions", () => {
    const container = render(<AgentPrimaryAction actionKind="view">View suggestion</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expect(button.firstElementChild).toHaveTextContent("View suggestion");
    expect(button.lastElementChild).toHaveClass("lucide-eye", "size-4", "shrink-0");
  });
  test("uses a compact persistent accent tint with a trailing navigation icon", () => {
    const click = vi.fn();
    const container = render(<AgentPrimaryAction onClick={click}>Open rule draft</AgentPrimaryAction>);
    const button = container.querySelector("button")!;
    expect(button).toHaveClass("h-auto", "min-h-7", "py-1", "text-xs", "text-accent", "bg-accent/10", "hover:bg-accent/15", "gap-1.5");
    expect(button).not.toHaveClass("bg-transparent", "border", "h-7", "hover:underline");
    expect(button.title).toBe("Open rule draft");
    expect(button.querySelector("span")).toHaveClass("min-w-0", "wrap-anywhere");
    expect(button.querySelector("span")).not.toHaveClass("truncate");
    expect(button.lastElementChild).toHaveClass("lucide-arrow-up-right", "size-4", "shrink-0");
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
    expect(button).toHaveClass("h-auto", "min-h-7", "py-1", "text-xs");
    if (icon) expect(button.querySelector("svg")).toHaveClass(icon, "size-4");
    else expect(button.querySelector("svg")).toBeNull();
    expect(button.disabled).toBe(disabled);
    act(() => button.click());
    expect(click).toHaveBeenCalledTimes(disabled ? 0 : 1);
  });

  test("renders an idle Apply link as text only without changing navigation", () => {
    const container = render(<AgentPrimaryActionLink actionKind="apply" to="/settings/global-masking">Apply to draft</AgentPrimaryActionLink>);
    const link = container.querySelector("a")!;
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
    expect(link.querySelector("svg")).toHaveClass(icon, "size-4");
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
    expect(link).toHaveClass("h-auto", "min-h-7", "py-1", "text-accent", "bg-accent/10", "hover:bg-accent/15");
    expect(link).not.toHaveClass("bg-transparent", "border");
    expect(link.title).toBe("Open masking settings");
    expect(link.lastElementChild).toHaveClass("lucide-arrow-up-right", "size-4");
    act(() => link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true, metaKey: true })));
    expect(mocks.push).not.toHaveBeenCalled();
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

    expect(action).toHaveClass("h-auto", "min-h-7", "min-w-0", "max-w-full", "py-1", "whitespace-normal");
    expect(action).not.toHaveClass("whitespace-nowrap");
    expect(content).toHaveTextContent(label);
    expect(content).toHaveClass("min-w-0", "wrap-anywhere");
    expect(content).not.toHaveClass("truncate");
    expect(action.lastElementChild).toHaveClass("size-4", "shrink-0");
  });
});
