import { act, createElement, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, test, vi } from "vitest";
import * as alertModule from "./alert";
import { Alert, AlertActions, AlertRetryButton } from "./alert";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  act(() => {
    root.render(element);
  });
  return {
    container,
    unmount: () =>
      act(() => {
        root.unmount();
        container.remove();
      }),
  };
};

describe("Alert", () => {
  afterEach(() => {
    document.body.innerHTML = "";
  });

  test.each([
    ["info", "status"],
    ["warning", "note"],
    ["error", "region"],
    ["warning", "none"],
    ["info", "alert"],
  ] as const)("preserves an explicit role on %s: %s", (variant, role) => {
    const { container, unmount } = renderIntoContainer(
      <Alert variant={variant} role={role} aria-label="Sync">Details</Alert>
    );
    try {
      const message = container.firstElementChild;
      expect(message).toHaveAttribute("role", role);
      expect(message).toHaveAttribute("aria-label", "Sync");
      expect(message).toHaveClass(`bg-${variant}/10`);
      expect(message?.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
    } finally {
      unmount();
    }
  });

  test("renders title and description props as structured content", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Alert, {
        title: "Update available",
        description: "A new version is ready to install.",
      })
    );

    expect(container.textContent).toContain("Update available");
    expect(container.textContent).toContain(
      "A new version is ready to install."
    );
    expect(container.querySelector("h5")?.classList.contains("font-semibold"))
      .toBe(true);
    expect(container.querySelector("h5")?.parentElement).toHaveClass(
      "min-w-0", "wrap-anywhere"
    );

    unmount();
  });

  test.each([
    ["info", "text-info"],
    ["warning", "text-warning-hover"],
    ["error", "text-error"],
  ] as const)("uses neutral copy and a severity icon for %s alerts", (variant, iconColor) => {
    const { container, unmount } = renderIntoContainer(
      <Alert variant={variant} title="Review" description="See details" />
    );
    try {
      const alert = container.querySelector(variant === "info" ? '[role="note"]' : '[role="alert"]')!;
      expect(alert).toHaveClass("text-main", `border-${variant}/40`, `bg-${variant}/10`);
      expect(alert.querySelector(":scope > svg")).toHaveClass(iconColor);
    } finally {
      unmount();
    }
  });

  test("preserves rich descriptions without fading them", () => {
    let clicks = 0;
    const { container, unmount } = renderIntoContainer(
      createElement(Alert, {
        variant: "warning",
        title: "Review required",
        description: createElement(
          "button",
          { type: "button", onClick: () => clicks++ },
          "Review changes"
        ),
      })
    );

    const button = container.querySelector("button");
    expect(button?.parentElement?.classList.contains("opacity-90")).toBe(false);
    act(() => button?.click());
    expect(clicks).toBe(1);

    unmount();
  });

  test("preserves consumer foreground overrides and unstructured content", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(
        Alert,
        { variant: "warning", className: "text-warning-hover" },
        createElement("a", { href: "/settings" }, "Open settings")
      )
    );

    const alert = container.querySelector('[role="alert"]');
    expect(alert?.classList.contains("text-warning-hover")).toBe(true);
    expect(alert?.classList.contains("text-main")).toBe(false);
    expect(alert?.querySelector("a")?.getAttribute("href")).toBe("/settings");

    unmount();
  });

  test("renders a compact caption alert", () => {
    const { container, unmount } = renderIntoContainer(
      createElement(Alert, { appearance: "caption", variant: "warning" }, "Risk")
    );

    const alert = container.querySelector('[role="alert"]');
    expect(alert?.className).toContain("text-xs");
    expect(alert?.className).toContain("border-0");
    expect(alert?.classList.contains("text-main")).toBe(true);
    expect(alert?.querySelector("svg")?.getAttribute("class")).toContain(
      "size-3.5"
    );

    unmount();
  });

  test.each(["info", "warning", "error"] as const)(
    "structured %s captions inherit the compact typography",
    (variant) => {
      const { container, unmount } = renderIntoContainer(
        createElement(Alert, {
          appearance: "caption",
          variant,
          title: "Review paused",
          description: "This policy is paused.",
        })
      );
      try {
        const alert = container.querySelector(variant === "info" ? '[role="note"]' : '[role="alert"]')!;
        const title = alert.querySelector("h5")!;
        const description = title.nextElementSibling!;
        expect(alert).toHaveClass("text-xs", "leading-4", "text-main");
        expect(title).toHaveClass("font-semibold");
        expect(title).not.toHaveClass("leading-5");
        expect(description).toHaveClass("mt-1");
        expect(description).not.toHaveClass("text-sm");
        expect(description).not.toHaveClass("leading-5");
      } finally {
        unmount();
      }
    }
  );

  test.each([undefined, "default", null] as const)("structured framed alerts retain typography and rich content with appearance=%s", (appearance) => {
    let clicks = 0;
    const { container, unmount } = renderIntoContainer(
      createElement(Alert, {
        appearance,
        title: "Review required",
        description: createElement(
          "button",
          { type: "button", onClick: () => clicks++ },
          "Review changes"
        ),
      })
    );
    try {
      expect(container.querySelector('[role="note"]')).toHaveClass(
        "text-sm",
        "leading-5"
      );
      act(() => container.querySelector("button")?.click());
      expect(clicks).toBe(1);
    } finally {
      unmount();
    }
  });

  test("does not export unsupported title and description components", () => {
    expect("AlertTitle" in alertModule).toBe(false);
    expect("AlertDescription" in alertModule).toBe(false);
  });

  test("provides an opt-in wrapping left-aligned action row", () => {
    expect(alertModule.AlertActions).toBeTypeOf("function");
    const { container, unmount } = renderIntoContainer(
      createElement(alertModule.AlertActions, {},
        createElement("button", { type: "button" }, "Retry"))
    );
    try {
      const row = container.querySelector('[data-slot="alert-actions"]');
      expect(row).toHaveClass("justify-start", "flex-wrap", "empty:hidden");
      expect(row?.querySelector("button")).toHaveTextContent("Retry");
    } finally {
      unmount();
    }
  });

  test.each([true, false])("renders a wrapping, non-submitting retry command, disabled=%s", (disabled) => {
    let retries = 0;
    const { container, unmount } = renderIntoContainer(
      <Alert variant="error" actions={
        <AlertActions>
          <AlertRetryButton disabled={disabled} onClick={() => retries++}>
            Retry
          </AlertRetryButton>
        </AlertActions>
      }>Load failed</Alert>
    );
    try {
      const button = container.querySelector("button")!;
      expect(button).toHaveAttribute("type", "button");
      expect(button).toHaveClass("border", "text-control", "h-auto", "min-h-7", "gap-1.5", "whitespace-normal", "wrap-anywhere");
      expect(button.lastChild).toHaveClass("lucide-refresh-cw", "size-3.5", "shrink-0");
      act(() => button.click());
      expect(retries).toBe(disabled ? 0 : 1);
    } finally {
      unmount();
    }
  });

  test("scopes neutral action styling to the opted-in action row", () => {
    const useActionClassName = Reflect.get(alertModule, "useAlertActionClassName") as () => string | undefined;
    expect(useActionClassName).toBeTypeOf("function");
    function Action({ label }: { label: string }) {
      return createElement("button", { className: useActionClassName() }, label);
    }
    const { container, unmount } = renderIntoContainer(
      createElement("div", {},
        createElement(Action, { label: "Outside" }),
        createElement(alertModule.AlertActions, {}, createElement(Action, { label: "Inside" })))
    );
    try {
      const [outside, inside] = container.querySelectorAll("button");
      expect(outside.className).toBe("");
      expect(inside).toHaveClass("border", "border-control-border", "bg-background", "text-control", "hover:bg-control-bg-hover");
    } finally {
      unmount();
    }
  });

  test.each([true, false])("aligns a framed action footer with the title and content, showIcon=%s", (showIcon) => {
    let actions = 0;
    let dismisses = 0;
    const { container, unmount } = renderIntoContainer(
      createElement(Alert, {
        title: "AI Not Configured",
        description: "Configure the workspace provider.",
        showIcon,
        onDismiss: () => dismisses++,
        actions: createElement(alertModule.AlertActions, {},
          createElement("button", { type: "button", onClick: () => actions++ }, "Configure")),
      }, "Additional context")
    );
    try {
      const alert = container.querySelector('[role="note"]')!;
      const footer = alert.querySelector('[data-slot="alert-footer"]')!;
      const content = alert.querySelector("h5")!.parentElement!;
      expect(alert).not.toHaveClass("flex-wrap");
      expect(footer).not.toBeNull();
      expect(footer.parentElement).toBe(content);
      expect(footer).toBe(content.lastElementChild);
      expect(content).toHaveClass("min-w-0", "flex-1");
      expect(footer).toHaveClass("w-full", "min-w-0");
      expect(footer.querySelector('[data-slot="alert-actions"]')).toHaveTextContent("Configure");
      expect(footer).not.toHaveTextContent("Additional context");
      expect(alert.querySelector(":scope > svg") !== null).toBe(showIcon);
      act(() => footer.querySelector("button")?.click());
      const dismiss = alert.querySelector<HTMLButtonElement>('[aria-label="common.dismiss"]')!;
      expect(dismiss).toHaveAttribute("type", "button");
      expect(dismiss).toHaveClass("focus-visible:ring-2");
      expect(dismiss.querySelector("svg")).toHaveAttribute("aria-hidden", "true");
      act(() => dismiss.click());
      expect(actions).toBe(1);
      expect(dismisses).toBe(1);
    } finally {
      unmount();
    }
  });

  test("keeps the existing alert row unchanged when no actions are supplied", () => {
    const { container, unmount } = renderIntoContainer(createElement(Alert, {}, "Message"));
    try {
      const alert = container.querySelector('[role="note"]')!;
      expect(alert).not.toHaveClass("flex-wrap");
      expect(alert.querySelector('[data-slot="alert-footer"]')).toBeNull();
    } finally {
      unmount();
    }
  });
});
