import type { ReactElement } from "react";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  projectData: { name: "projects/proj1", allowJustInTimeAccess: false } as {
    name: string;
    allowJustInTimeAccess: boolean;
  },
  hasFeature: vi.fn(() => true),
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/stores/app", () => {
  const state = { hasFeature: mocks.hasFeature };
  return {
    useAppStore: Object.assign(
      (selector: (s: typeof state) => unknown) => selector(state),
      { getState: () => state }
    ),
  };
});

vi.mock("@/hooks/useAppProject", () => ({
  useAppProject: () => mocks.projectData,
}));

vi.mock("@/types/proto-es/v1/subscription_service_pb", () => ({
  PlanFeature: { FEATURE_JIT: 5 },
}));

vi.mock("@/components/ui/button", () => ({
  Button: ({
    children,
    onClick,
    disabled,
  }: {
    children: React.ReactNode;
    onClick?: () => void;
    disabled?: boolean;
  }) => (
    <button disabled={disabled} onClick={onClick} data-testid="jit-button">
      {children}
    </button>
  ),
}));

vi.mock("@/components/ui/popover", () => ({
  Popover: ({ children }: { children: React.ReactNode }) => (
    <div data-testid="popover-root">{children}</div>
  ),
  PopoverTrigger: ({
    children,
    openOnHover,
    delay,
    nativeButton,
    ...props
  }: React.ButtonHTMLAttributes<HTMLButtonElement> & {
    openOnHover?: boolean;
    delay?: number;
    nativeButton?: boolean;
  }) => (
    <button
      type="button"
      data-testid="popover-trigger"
      data-open-on-hover={String(openOnHover ?? false)}
      data-delay={delay}
      data-native-button={nativeButton === undefined ? "default" : String(nativeButton)}
      {...props}
    >
      {children}
    </button>
  ),
  PopoverContent: ({
    children,
    ...props
  }: React.HTMLAttributes<HTMLDivElement>) => (
    <div data-testid="popover-content" {...props}>
      {children}
    </div>
  ),
}));

vi.mock("./AccessGrantRequestDrawer", () => ({
  AccessGrantRequestDrawer: ({
    onClose,
    unmask,
  }: {
    onClose: () => void;
    unmask?: boolean;
  }) => (
    <div data-testid="access-grant-drawer" data-unmask={String(unmask)}>
      <button data-close-btn onClick={onClose}>
        Close
      </button>
    </div>
  ),
}));

// Stub ResizeObserver
globalThis.ResizeObserver = class ResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
};

let MaskingReasonPopover: typeof import("./MaskingReasonPopover").MaskingReasonPopover;

const renderIntoContainer = (element: ReactElement) => {
  const container = document.createElement("div");
  const root = createRoot(container);
  document.body.appendChild(container);
  return {
    container,
    render: () => {
      act(() => {
        root.render(element);
      });
    },
    unmount: () => {
      act(() => {
        root.unmount();
      });
      container.remove();
    },
  };
};

const makeReason = (overrides?: {
  semanticTypeIcon?: string;
  semanticTypeTitle?: string;
  algorithm?: string;
  context?: string;
  classificationLevel?: string;
}) =>
  ({
    semanticTypeIcon: overrides?.semanticTypeIcon ?? "",
    semanticTypeTitle: overrides?.semanticTypeTitle ?? "",
    algorithm: overrides?.algorithm ?? "",
    context: overrides?.context ?? "",
    classificationLevel: overrides?.classificationLevel ?? "",
  }) as unknown as import("@/types/proto-es/v1/sql_service_pb").MaskingReason;

const setupDefaultMocks = (allowJIT = false) => {
  mocks.useTranslation.mockReturnValue({ t: (key: string) => key });
  mocks.projectData = {
    name: "projects/proj1",
    allowJustInTimeAccess: allowJIT,
  };
  mocks.hasFeature.mockReturnValue(true);
};

beforeEach(async () => {
  vi.clearAllMocks();
  setupDefaultMocks();
  ({ MaskingReasonPopover } = await import("./MaskingReasonPopover"));
});

afterEach(() => {
  document.body.innerHTML = "";
});

describe("MaskingReasonPopover", () => {
  test("renders keyboard-accessible native button trigger with aria-label, expanded hit area, and stops click bubbling", () => {
    const onTableClick = vi.fn();
    const onTriggerClick = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <div onClick={onTableClick}>
        <MaskingReasonPopover
          reason={makeReason()}
          onClick={onTriggerClick}
        />
      </div>
    );
    render();

    const trigger = container.querySelector<HTMLButtonElement>(
      "button[data-testid='popover-trigger']"
    );
    expect(trigger).not.toBeNull();
    expect(trigger?.getAttribute("type")).toBe("button");
    expect(trigger?.getAttribute("aria-label")).toBe("masking.reason.title");
    expect(trigger?.getAttribute("data-native-button")).toBe("default");
    expect(trigger?.className).toContain("after:-inset-2");

    act(() => {
      trigger?.click();
    });

    expect(onTriggerClick).toHaveBeenCalledTimes(1);
    expect(onTableClick).not.toHaveBeenCalled();
    unmount();
  });

  test("popover trigger has openOnHover enabled with 100ms delay", () => {
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover reason={makeReason()} />
    );
    render();

    const trigger = container.querySelector("[data-testid='popover-trigger']");
    expect(trigger).not.toBeNull();
    expect(trigger?.getAttribute("data-open-on-hover")).toBe("true");
    expect(trigger?.getAttribute("data-delay")).toBe("100");
    unmount();
  });

  test("shows masking reason title in popover content", () => {
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover reason={makeReason()} />
    );
    render();

    const content = container.querySelector("[data-testid='popover-content']");
    expect(content?.textContent).toContain("masking.reason.title");
    unmount();
  });

  test("clicking popover content does not bubble to result table", () => {
    const onTableClick = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <div onClick={onTableClick}>
        <MaskingReasonPopover reason={makeReason()} />
      </div>
    );
    render();

    const content = container.querySelector(
      "[data-testid='popover-content']"
    ) as HTMLDivElement;
    expect(content).not.toBeNull();

    act(() => {
      content.click();
    });

    expect(onTableClick).not.toHaveBeenCalled();
    unmount();
  });

  test("shows semantic type when provided", () => {
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover
        reason={makeReason({ semanticTypeTitle: "Email" })}
      />
    );
    render();

    expect(container.textContent).toContain("Email");
    expect(container.textContent).toContain("masking.reason.semantic-type");
    unmount();
  });

  test("translates Hash (SHA-256) algorithm label", () => {
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover
        reason={makeReason({ algorithm: "Hash (SHA-256)" })}
      />
    );
    render();

    expect(container.textContent).toContain("masking.algorithms.hash-sha256");
    unmount();
  });

  test("wraps a long masking context within the popover", () => {
    const context = "Column-level semantic type: sample-" + "x".repeat(500);
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover reason={makeReason({ context })} />
    );
    render();

    const contextValue = Array.from(container.querySelectorAll("span")).find(
      (element) => element.textContent === context
    );
    expect(contextValue?.className).toContain("wrap-anywhere");
    unmount();
  });

  test("does not show the request-unmask button when JIT not available", () => {
    setupDefaultMocks(false);
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover reason={makeReason()} statement="SELECT * FROM t" />
    );
    render();

    const buttons = container.querySelectorAll("[data-testid='jit-button']");
    const jitBtn = Array.from(buttons).find((b) =>
      b.textContent?.includes("sql-editor.request-unmask")
    );
    expect(jitBtn).toBeUndefined();
    unmount();
  });

  test("shows the request-unmask button and opens drawer when JIT available and statement provided", async () => {
    setupDefaultMocks(true);
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover
        reason={makeReason()}
        statement="SELECT * FROM t"
        database="instances/inst1/databases/db1"
      />
    );
    render();

    expect(
      container.querySelector("[data-testid='access-grant-drawer']")
    ).toBeNull();

    const jitBtn = container.querySelector(
      "[data-testid='jit-button']"
    ) as HTMLButtonElement;
    expect(jitBtn).not.toBeNull();
    expect(jitBtn.textContent).toContain("sql-editor.request-unmask");

    await act(async () => {
      jitBtn.click();
    });

    const drawer = container.querySelector(
      "[data-testid='access-grant-drawer']"
    );
    expect(drawer).not.toBeNull();
    expect(drawer?.getAttribute("data-unmask")).toBe("true");
    unmount();
  });

  test.each([
    {
      name: "global masking rule without a semantic type",
      context: "Global masking rule: Mask phone numbers",
    },
    { name: "multi-source column", context: "Multiple source columns" },
  ])("renders the $name reason with its algorithm, context, and unmask action", ({
    context,
  }) => {
    setupDefaultMocks(true);
    const { container, render, unmount } = renderIntoContainer(
      <MaskingReasonPopover
        reason={makeReason({ algorithm: "Full mask", context })}
        statement="SELECT * FROM t"
        database="instances/inst1/databases/db1"
      />
    );
    render();

    const trigger = container.querySelector("[data-testid='popover-trigger']");
    expect(trigger).not.toBeNull();
    expect(trigger?.querySelector("img")).toBeNull();
    const content = container.querySelector("[data-testid='popover-content']");
    expect(content?.textContent).toContain("masking.algorithms.full-mask");
    expect(content?.textContent).toContain(context);
    expect(content?.textContent).not.toContain("masking.reason.semantic-type");
    expect(
      container.querySelector("[data-testid='jit-button']")?.textContent
    ).toContain("sql-editor.request-unmask");
    unmount();
  });
});
