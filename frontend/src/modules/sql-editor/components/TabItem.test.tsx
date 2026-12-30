import type { ReactElement } from "react";
import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { Sheet, SheetContent, SheetTitle } from "@/components/ui/sheet";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

const mocks = vi.hoisted(() => ({
  useTranslation: vi.fn(() => ({ t: (key: string) => key })),
  useSQLEditorStore: vi.fn(),
  currentAsidePanelTab: "SAVED_QUERY" as string,
}));

vi.mock("react-i18next", () => ({
  useTranslation: mocks.useTranslation,
}));

vi.mock("@/modules/sql-editor/store", () => ({
  useSQLEditorStore: mocks.useSQLEditorStore,
}));

let TabItem: typeof import("./TabItem").TabItem;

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

beforeEach(async () => {
  vi.clearAllMocks();
  mocks.currentAsidePanelTab = "SAVED_QUERY";
  mocks.useSQLEditorStore.mockImplementation(
    (selector: (s: { asidePanelTab: string }) => unknown) =>
      selector({ asidePanelTab: mocks.currentAsidePanelTab })
  );
  ({ TabItem } = await import("./TabItem"));
});

describe("TabItem", () => {
  test("Escape dismisses the navigation drawer while a tab tooltip is open", async () => {
    function Navigation() {
      const [open, setOpen] = useState(true);
      return (
        <Sheet open={open} onOpenChange={setOpen}>
          <SheetContent keepMounted>
            <SheetTitle>Navigation</SheetTitle>
            <TabItem tab="SAVED_QUERY" onClick={() => {}} />
          </SheetContent>
        </Sheet>
      );
    }

    const { render, unmount } = renderIntoContainer(<Navigation />);
    try {
      await act(async () => render());
      const dialog = document.querySelector<HTMLElement>('[role="dialog"]')!;
      const button = dialog.querySelector<HTMLButtonElement>("button")!;
      await act(async () => button.focus());
      await vi.waitFor(() =>
        expect(button.parentElement?.hasAttribute("data-popup-open")).toBe(true)
      );

      await act(async () => {
        button.dispatchEvent(
          new KeyboardEvent("keydown", {
            key: "Escape",
            bubbles: true,
            cancelable: true,
          })
        );
      });

      await vi.waitFor(() => expect(dialog.hasAttribute("data-open")).toBe(false));
    } finally {
      unmount();
    }
  });

  test("renders label for SAVED_QUERY tab", () => {
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="SAVED_QUERY" onClick={() => {}} />
    );
    render();
    expect(container.textContent).toContain("saved-query.self");
    expect(container.querySelector("button")).not.toBeNull();
    unmount();
  });

  test("renders label for SCHEMA tab", () => {
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="SCHEMA" onClick={() => {}} />
    );
    render();
    expect(container.textContent).toContain("common.schema");
    unmount();
  });

  test("renders label for HISTORY tab", () => {
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="HISTORY" onClick={() => {}} />
    );
    render();
    expect(container.textContent).toContain("common.history");
    unmount();
  });

  test("renders label for ACCESS tab", () => {
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="ACCESS" onClick={() => {}} />
    );
    render();
    expect(container.textContent).toContain("sql-editor.access-grants");
    unmount();
  });

  test("applies active class when asidePanelTab matches", () => {
    mocks.currentAsidePanelTab = "SCHEMA";
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="SCHEMA" onClick={() => {}} />
    );
    render();
    const button = container.querySelector("button");
    expect(button).toHaveAttribute("aria-pressed", "true");
    expect(button).toHaveClass("bg-choice-bg", "text-choice-bg-text");
    unmount();
  });

  test("does NOT apply active class when asidePanelTab differs", () => {
    mocks.currentAsidePanelTab = "SAVED_QUERY";
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="SCHEMA" onClick={() => {}} />
    );
    render();
    const button = container.querySelector("button");
    expect(button).toHaveAttribute("aria-pressed", "false");
    expect(button).toHaveClass("text-control", "hover:bg-control-bg");
    expect(button).not.toHaveClass("bg-selected");
    unmount();
  });

  test("calls onClick when button is clicked", () => {
    const handler = vi.fn();
    const { container, render, unmount } = renderIntoContainer(
      <TabItem tab="SCHEMA" onClick={handler} />
    );
    render();
    act(() => {
      container.querySelector("button")?.click();
    });
    expect(handler).toHaveBeenCalledTimes(1);
    unmount();
  });
});
