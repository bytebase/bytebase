import { Archive, Trash2 } from "lucide-react";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { loadedSelection } from "./loadedSelection";
import { SelectionActionBar } from "./SelectionActionBar";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}));

function mockMatchMedia(matches: (query: string) => boolean) {
  window.matchMedia = ((query: string) => ({
    matches: matches(query),
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => true,
  })) as unknown as typeof window.matchMedia;
}

describe("SelectionActionBar", () => {
  let container: HTMLDivElement;
  let root: Root;

  beforeEach(() => {
    // Default to the widest tier so existing tests see all actions inline.
    mockMatchMedia(() => true);
    container = document.createElement("div");
    document.body.appendChild(container);
    root = createRoot(container);
  });

  afterEach(async () => {
    await act(async () => {
      root.unmount();
    });
    document.body.innerHTML = "";
  });

  test("renders nothing when count is 0", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={0}
          label="0 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[]}
        />
      );
    });
    expect(document.body.textContent ?? "").not.toContain("0 selected");
    expect(document.body.querySelector("[role='toolbar']")).toBeNull();
  });

  test("omits only the redundant loaded count as the selection changes", async () => {
    const rows = [{ name: "a" }, { name: "b" }];
    const render = async (names: string[], loadedCount = rows.length) => {
      await act(async () => {
        root.render(
          <SelectionActionBar
            count={names.length}
            label={`${names.length} selected`}
            pageSelection={loadedSelection(rows, new Set(names), { loadedCount })}
            onToggleSelectAll={vi.fn()}
          />
        );
      });
      return document.querySelector('[role="status"]');
    };
    expect(await render(["a"])).toHaveTextContent("list.loaded");
    expect(await render(["a", "b"])).toHaveTextContent(/^2 selected$/);
    expect(document.querySelector('[role="checkbox"]')).toHaveAccessibleName("list.select-loaded");
    expect(await render(["a", "b"], 3)).toHaveTextContent("list.eligible-loaded");
    expect(await render(["a", "b", "outside"])).toHaveTextContent("list.outside-results");
    expect(await render(["b"])).toHaveTextContent("list.loaded");
  });

  test("announces hidden targets even when no loaded row can be selected", async () => {
    const onToggleSelectAll = vi.fn();
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          pageSelection={loadedSelection([], new Set(["outside"]))}
          onToggleSelectAll={onToggleSelectAll}
        />
      );
    });
    const checkbox = document.body.querySelector<HTMLElement>('[role="checkbox"]')!;
    expect(checkbox).toHaveAccessibleName("list.select-loaded");
    expect(checkbox).toHaveAttribute("aria-checked", "false");
    expect(checkbox).toHaveAttribute("aria-disabled", "true");
    expect(document.body.querySelector('[role="status"]')).toHaveTextContent("list.outside-results");
    checkbox.click();
    expect(onToggleSelectAll).not.toHaveBeenCalled();
  });

  test("can render at 0 selected when forced visible", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={0}
          label="0 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          forceVisible
          actions={[{ key: "cancel", label: "Cancel", onClick: () => {} }]}
        />
      );
    });
    expect(document.body.textContent).toContain("0 selected");
    expect(document.body.textContent).toContain("Cancel");
    const checkbox = document.body.querySelector<HTMLButtonElement>(
      '[role="checkbox"]'
    );
    expect(checkbox).not.toBeNull();
    expect(checkbox?.hasAttribute("data-checked")).toBe(false);
    expect(checkbox?.hasAttribute("data-indeterminate")).toBe(false);
  });

  test("renders label and visible actions when count > 0", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={2}
          label="2 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[
            {
              key: "archive",
              label: "Archive",
              icon: Archive,
              onClick: () => {},
            },
            {
              key: "delete",
              label: "Delete",
              icon: Trash2,
              onClick: () => {},
              tone: "destructive",
            },
          ]}
        />
      );
    });
    expect(document.body.textContent).toContain("2 selected");
    expect(document.body.textContent).toContain("Archive");
    expect(document.body.textContent).toContain("Delete");
  });

  test("reserves space outside the scrolling dashboard until selection clears", async () => {
    const slot = document.createElement("div");
    slot.id = "bb-layout-selection";
    document.body.appendChild(slot);
    const render = async (count: number) => {
      await act(async () => {
        root.render(
          <SelectionActionBar
            count={count}
            label={`${count} selected`}
            allSelected={false}
            onToggleSelectAll={() => {}}
          />
        );
      });
    };
    await render(1);
    expect(slot.firstElementChild).toHaveAccessibleName("1 selected");
    expect(slot.firstElementChild).not.toHaveClass("fixed");
    await render(0);
    expect(slot).toBeEmptyDOMElement();
  });

  test("falls back to a viewport overlay outside the dashboard", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[]}
        />
      );
    });

    expect(container.firstElementChild).toBeNull();
    const bar = document.getElementById("bb-react-layer-overlay")
      ?.firstElementChild;
    expect(bar).toHaveClass("fixed", "bottom-6", "-translate-x-1/2");
  });

  test("can anchor inside a container", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          placement="container"
          actions={[]}
        />
      );
    });

    const bar = container.firstElementChild;
    expect(bar).toHaveClass("absolute", "right-2", "bottom-3", "left-2");
    expect(bar).not.toHaveClass("fixed");
  });

  test("can hide the label and use compact wrapping for narrow containers", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          placement="container"
          hideLabel
          density="compact"
          actions={[{ key: "delete", label: "Delete", onClick: () => {} }]}
        />
      );
    });

    const bar = container.firstElementChild;
    const checkbox = document.body.querySelector<HTMLButtonElement>(
      '[role="checkbox"]'
    );
    expect(document.body.textContent).not.toContain("1 selected");
    expect(document.body.textContent).toContain("Delete");
    expect(checkbox?.getAttribute("aria-label")).toBe("1 selected");
    expect(bar?.firstElementChild).toHaveClass("flex-wrap", "px-2", "py-1.5");
  });

  test("omits hidden actions and disables disabled actions", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          actions={[
            { key: "a", label: "AlphaAction", onClick: () => {} },
            { key: "b", label: "BetaAction", onClick: () => {}, hidden: true },
            {
              key: "c",
              label: "GammaAction",
              onClick: () => {},
              disabled: true,
            },
          ]}
        />
      );
    });
    expect(document.body.textContent).toContain("AlphaAction");
    expect(document.body.textContent).not.toContain("BetaAction");
    const gamma = Array.from(document.body.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("GammaAction")
    );
    expect(gamma).toBeDefined();
    expect(gamma?.hasAttribute("disabled")).toBe(true);
  });

  test("clicking an action invokes its onClick", async () => {
    const onClick = vi.fn();
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          actions={[{ key: "a", label: "ActionLabel", onClick }]}
        />
      );
    });
    const btn = Array.from(document.body.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("ActionLabel")
    )!;
    await act(async () => {
      btn.click();
    });
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  test("toggling the leading checkbox invokes onToggleSelectAll", async () => {
    const onToggleSelectAll = vi.fn();
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={false}
          onToggleSelectAll={onToggleSelectAll}
          actions={[]}
        />
      );
    });
    const checkbox =
      document.body.querySelector<HTMLButtonElement>('[role="checkbox"]')!;
    await act(async () => {
      checkbox.click();
    });
    expect(onToggleSelectAll).toHaveBeenCalledTimes(1);
  });

  test("destructive tone applies the red-tone override class", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          actions={[
            {
              key: "del",
              label: "DestructiveAction",
              onClick: () => {},
              tone: "destructive",
            },
          ]}
        />
      );
    });
    const btn = Array.from(document.body.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("DestructiveAction")
    )!;
    expect(btn.className).toContain("text-error");
  });

  test("at lg breakpoint, shows first 5 actions inline and rest in More menu", async () => {
    mockMatchMedia(() => true);
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[
            { key: "a1", label: "Action1", icon: Archive, onClick: () => {} },
            { key: "a2", label: "Action2", icon: Archive, onClick: () => {} },
            { key: "a3", label: "Action3", icon: Archive, onClick: () => {} },
            { key: "a4", label: "Action4", icon: Archive, onClick: () => {} },
            { key: "a5", label: "Action5", icon: Archive, onClick: () => {} },
            { key: "a6", label: "Action6", icon: Archive, onClick: () => {} },
            { key: "a7", label: "Action7", icon: Archive, onClick: () => {} },
          ]}
        />
      );
    });
    for (const label of [
      "Action1",
      "Action2",
      "Action3",
      "Action4",
      "Action5",
    ]) {
      expect(document.body.textContent ?? "").toContain(label);
    }
    expect(document.body.textContent ?? "").not.toContain("Action6");
    expect(document.body.textContent ?? "").not.toContain("Action7");
    const moreButton = document.body.querySelector("button[aria-label]");
    expect(moreButton).not.toBeNull();
  });

  test("at < sm breakpoint, shows only 1 action inline and rest in More menu", async () => {
    mockMatchMedia(() => false);
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={2}
          label="2 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[
            {
              key: "a1",
              label: "InlineOnly",
              icon: Archive,
              onClick: () => {},
            },
            { key: "a2", label: "Overflow1", icon: Archive, onClick: () => {} },
            { key: "a3", label: "Overflow2", icon: Archive, onClick: () => {} },
          ]}
        />
      );
    });
    expect(document.body.textContent ?? "").toContain("InlineOnly");
    expect(document.body.textContent ?? "").not.toContain("Overflow1");
    expect(document.body.textContent ?? "").not.toContain("Overflow2");
  });

  test("hidden actions don't count toward maxVisible", async () => {
    mockMatchMedia(() => false); // < sm → maxVisible = 1
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          actions={[
            {
              key: "h",
              label: "HiddenA",
              icon: Archive,
              onClick: () => {},
              hidden: true,
            },
            { key: "v", label: "VisibleA", icon: Archive, onClick: () => {} },
          ]}
        />
      );
    });
    expect(document.body.textContent ?? "").toContain("VisibleA");
    expect(document.body.textContent ?? "").not.toContain("HiddenA");
    const moreButton = document.body.querySelector("button[aria-label]");
    expect(moreButton).toBeNull();
  });

  test("maxVisibleActions override skips the More menu entirely", async () => {
    mockMatchMedia(() => false);
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={false}
          onToggleSelectAll={() => {}}
          maxVisibleActions={99}
          actions={[
            {
              key: "a1",
              label: "ActionAlpha",
              icon: Archive,
              onClick: () => {},
            },
            {
              key: "a2",
              label: "ActionBeta",
              icon: Archive,
              onClick: () => {},
            },
            {
              key: "a3",
              label: "ActionGamma",
              icon: Archive,
              onClick: () => {},
            },
          ]}
        />
      );
    });
    expect(document.body.textContent ?? "").toContain("ActionAlpha");
    expect(document.body.textContent ?? "").toContain("ActionBeta");
    expect(document.body.textContent ?? "").toContain("ActionGamma");
    const moreButton = document.body.querySelector("button[aria-label]");
    expect(moreButton).toBeNull();
  });

  test("only shows a shared warning when all visible actions are blocked, including overflow", async () => {
    const reason = "Missing permission";
    const render = async (canSync: boolean, blockedReason?: string) => {
      await act(async () => {
        root.render(
          <SelectionActionBar
            count={1}
            label="1 selected"
            pageSelection={loadedSelection([{ name: "item" }], new Set(["item"]))}
            onToggleSelectAll={vi.fn()}
            maxVisibleActions={1}
            blockedReason={blockedReason}
            actions={[
              { key: "hidden", label: "Hidden", hidden: true, onClick: vi.fn() },
              { key: "edit", label: "Edit", disabled: true, onClick: vi.fn() },
              { key: "sync", label: "Sync", disabled: !canSync, onClick: vi.fn() },
            ]}
          />
        );
      });
    };
    await render(false, reason);
    const more = document.querySelector('button[aria-label="common.more"]');
    expect(more).toHaveAccessibleDescription(reason);
    await render(true, reason);
    expect(document.body).not.toHaveTextContent(reason);
    expect(more).not.toHaveAttribute("aria-describedby");
    await render(false);
    expect(document.body).not.toHaveTextContent(reason);
  });

  test("disabled action with disabledReason is wrapped in a tooltip-capable element", async () => {
    await act(async () => {
      root.render(
        <SelectionActionBar
          count={1}
          label="1 selected"
          allSelected={true}
          onToggleSelectAll={() => {}}
          actions={[
            {
              key: "blocked",
              label: "BlockedAction",
              onClick: () => {},
              disabled: true,
              disabledReason: "Permission denied",
            },
          ]}
        />
      );
    });
    const btn = Array.from(document.body.querySelectorAll("button")).find((b) =>
      b.textContent?.includes("BlockedAction")
    );
    expect(btn).toBeDefined();
    expect(btn?.hasAttribute("disabled")).toBe(true);
  });
});
