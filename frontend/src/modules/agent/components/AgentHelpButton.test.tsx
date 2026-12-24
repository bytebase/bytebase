import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { AlertActions } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { AgentHelpButton } from "./AgentHelpButton";

afterEach(cleanup);

describe("AgentHelpButton", () => {
  test("uses compact wrapping commands in alert footers without changing icon help", () => {
    render(<AlertActions>
      <AgentHelpButton size="sm">Ask Agent about this failure</AgentHelpButton>
      <AgentHelpButton size="sm" iconOnly>Compact help</AgentHelpButton>
    </AlertActions>);
    const help = screen.getByRole("button", { name: "Ask Agent about this failure" });
    expect(help).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "text-xs", "leading-4", "gap-1.5", "whitespace-normal", "wrap-anywhere");
    expect(help).not.toHaveClass("h-7", "min-h-8", "text-compact", "whitespace-nowrap");
    expect(help.querySelector("span")).toHaveClass("wrap-anywhere");
    expect(help.querySelector("span")).not.toHaveClass("truncate");
    expect(help.querySelector("svg")).toHaveAttribute("width", "14");
    expect(help.querySelector("svg")).toHaveAttribute("height", "14");
    expect(screen.getByRole("button", { name: "Compact help" })).toHaveClass("h-7", "w-7", "px-0", "text-xs");
    expect(screen.getByRole("button", { name: "Compact help" }).querySelector("svg")).toHaveAttribute("width", "16");
  });

  test.each([false, true])("uses neutral alert action styling with iconOnly=%s", (iconOnly) => {
    const click = vi.fn();
    render(<AlertActions><AgentHelpButton size="sm" iconOnly={iconOnly} onClick={click}>Ask Agent</AgentHelpButton></AlertActions>);
    const help = screen.getByRole("button", { name: "Ask Agent" });
    expect(help).toHaveClass("border", "border-control-border", "bg-background", "text-control", "hover:bg-control-bg-hover", "hover:text-control-hover");
    expect(help).not.toHaveClass("bg-transparent", "text-accent", "hover:bg-accent/10");
    if (iconOnly) expect(help).toHaveClass("w-7", "px-0");
    fireEvent.click(help);
    expect(click).toHaveBeenCalledOnce();
  });

  test.each([false, true])(
    "supports neutral outline styling with iconOnly=%s",
    (iconOnly) => {
      render(
        <AgentHelpButton appearance="outline" size="sm" iconOnly={iconOnly}>
          Agent
        </AgentHelpButton>
      );
      const help = screen.getByRole("button", { name: "Agent" });
      expect(help).toHaveClass(
        "h-7",
        "border",
        "border-control-border",
        "text-control",
        "bg-transparent"
      );
      expect(help).not.toHaveClass("text-accent", "hover:bg-accent/10");
      expect(help.querySelector("svg")).toHaveClass("shrink-0");
      if (iconOnly) {
        expect(help).toHaveClass("w-7", "px-0");
        expect(help).toHaveTextContent("");
        expect(help.querySelector("svg")).toHaveAttribute("width", "16");
      } else {
        expect(help).toHaveClass("gap-1.5");
        expect(help).toHaveTextContent("Agent");
        expect(help.querySelector("svg")).toHaveAttribute("width", "14");
      }
    }
  );

  test("matches ordinary page commands with neutral ghost styling", () => {
    const click = vi.fn();
    render(<><AgentHelpButton onClick={click}>Ask Agent</AgentHelpButton><Button>Create rule</Button></>);
    const help = screen.getByRole("button", { name: "Ask Agent" });
    expect(help).toHaveClass("h-8", "px-3", "text-compact", "gap-1.5", "text-control", "bg-transparent");
    expect(screen.getByRole("button", { name: "Create rule" })).toHaveClass("h-8", "px-3", "text-compact", "gap-1.5");
    expect(help).not.toHaveClass("border", "h-auto");
    expect(help.querySelector("svg")).toHaveAttribute("width", "16");
    expect(help.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    expect(help).toHaveAttribute("type", "button");
    fireEvent.click(help);
    expect(click).toHaveBeenCalledOnce();
  });

  test.each([
    ["xs", "h-6", "text-xs", "14"],
    ["sm", "h-7", "text-xs", "14"],
    ["md", "h-8", "text-compact", "16"],
    ["lg", "h-10", "text-sm", "20"],
  ] as const)("uses the labeled %s icon recipe without changing button size", (size, height, text, icon) => {
    render(<AgentHelpButton size={size}>Ask Agent</AgentHelpButton>);
    const help = screen.getByRole("button", { name: "Ask Agent" });
    expect(help).toHaveClass(height, text);
    expect(help.querySelector("svg")).toHaveAttribute("width", icon);
    expect(help.querySelector("svg")).toHaveAttribute("height", icon);
    expect(help).toHaveTextContent("Ask Agent");
  });

  test.each([
    ["xs", "h-6", "w-6", "14"],
    ["sm", "h-7", "w-7", "16"],
    ["md", "h-8", "w-8", "16"],
    ["lg", "h-10", "w-10", "20"],
  ] as const)("keeps %s icon-only help square and labeled", (size, height, width, icon) => {
    render(<AgentHelpButton size={size} iconOnly>Help with expression</AgentHelpButton>);
    const help = screen.getByRole("button", { name: "Help with expression" });
    expect(help).toHaveClass(height, width, "px-0", "text-control");
    expect(help).toHaveTextContent("");
    expect(help).toHaveAttribute("title", "Help with expression");
    expect(help.querySelector("svg")).toHaveAttribute("width", icon);
  });

  test("bounds long localized labels and preserves disabled behavior", () => {
    const click = vi.fn();
    const label = "Ask Agent to review this masking rule and its database scope";
    render(<AgentHelpButton disabled onClick={click}>{label}</AgentHelpButton>);
    const help = screen.getByRole("button", { name: label });
    expect(help).toHaveClass("max-w-full", "min-w-0");
    expect(help.querySelector("span")).toHaveClass("min-w-0", "truncate");
    expect(help).toBeDisabled();
    fireEvent.click(help);
    expect(click).not.toHaveBeenCalled();
  });
});
