import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { act, createRef, useRef } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import {
  HoverStateProvider,
  useHoverActions,
  useHoverState,
} from "./hover-state";
import {
  SchemaContextMenu,
  type SchemaContextMenuHandle,
} from "./SchemaContextMenu";
import type { TreeNode } from "./schemaTree";

const mocks = vi.hoisted(() => ({
  useSchemaPaneContextMenu: vi.fn(),
}));

vi.mock("./actions", () => ({
  useSchemaPaneContextMenu: mocks.useSchemaPaneContextMenu,
}));

const makeNode = (table = "users"): TreeNode =>
  ({
    key: `table/${table}`,
    meta: {
      type: "table",
      target: {
        database: "instances/i/databases/db",
        schema: "",
        table,
      },
    },
  }) as unknown as TreeNode;

const noopDeps = {
  availableActions: [],
  setSchemaViewer: () => {},
};

function showMenu(
  ref: React.RefObject<SchemaContextMenuHandle | null>,
  node = makeNode()
) {
  act(() => {
    ref.current?.show(node, {
      preventDefault: () => {},
      stopPropagation: () => {},
      clientX: 10,
      clientY: 20,
    } as React.MouseEvent);
  });
}

function HoverMenu() {
  const hover = useHoverActions();
  const { state } = useHoverState();
  const ref = useRef<SchemaContextMenuHandle>(null);
  return (
    <>
      <button
        type="button"
        onMouseEnter={() =>
          hover.update(
            { database: "instances/i/databases/db", table: "users" },
            "before"
          )
        }
        onContextMenu={(event) => ref.current?.show(makeNode(), event)}
      >
        Schema row
      </button>
      <output data-testid="hover-state">{state?.table ?? ""}</output>
      <SchemaContextMenu
        ref={ref}
        {...noopDeps}
        onOpenChange={hover.setMenuOpen}
      />
    </>
  );
}

beforeEach(() => {
  vi.clearAllMocks();
  mocks.useSchemaPaneContextMenu.mockImplementation((node: TreeNode | null) =>
    node ? [{ key: "copy-name", label: "Copy", icon: null }] : []
  );
});

afterEach(() => {
  cleanup();
  vi.useRealTimers();
});

describe("SchemaContextMenu", () => {
  test("renders nothing and reports no opening when the menu has no items", () => {
    mocks.useSchemaPaneContextMenu.mockReturnValue([]);
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    const { container } = render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );

    showMenu(ref);

    expect(container).toBeEmptyDOMElement();
    expect(screen.queryByRole("menu")).toBeNull();
    expect(onOpenChange).not.toHaveBeenCalled();
  });

  test("renders one item per hook result and selection invokes the action and closes", async () => {
    const select = vi.fn();
    mocks.useSchemaPaneContextMenu.mockImplementation((node: TreeNode | null) =>
      node
        ? [{ key: "copy-name", label: "Copy", icon: null, onSelect: select }]
        : []
    );
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );

    showMenu(ref);
    const item = await screen.findByRole("menuitem", { name: "Copy" });
    expect(screen.getAllByRole("menuitem")).toHaveLength(1);
    fireEvent.click(item);

    expect(select).toHaveBeenCalledExactlyOnceWith();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });

  test("renders a real nested submenu without closing the root until selection", async () => {
    const select = vi.fn();
    mocks.useSchemaPaneContextMenu.mockImplementation((node: TreeNode | null) =>
      node
        ? [
            {
              key: "generate-sql",
              label: "Generate SQL",
              icon: null,
              children: [
                {
                  key: "generate-sql--select",
                  label: "SELECT",
                  icon: null,
                  onSelect: select,
                },
              ],
            },
          ]
        : []
    );
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );

    showMenu(ref);
    const trigger = await screen.findByRole("menuitem", { name: "Generate SQL" });
    fireEvent.keyDown(trigger, { key: "ArrowRight" });
    const item = await screen.findByRole("menuitem", { name: "SELECT" });
    expect(onOpenChange.mock.calls).toEqual([[true]]);
    fireEvent.click(item);

    expect(select).toHaveBeenCalledExactlyOnceWith();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });

  test("real menu opening cancels pending hover, suppresses updates, and requires a fresh hover after Escape", () => {
    vi.useFakeTimers();
    render(
      <HoverStateProvider>
        <HoverMenu />
      </HoverStateProvider>
    );
    const row = screen.getByRole("button", { name: "Schema row" });
    const hover = screen.getByTestId("hover-state");

    fireEvent.mouseEnter(row);
    act(() => vi.advanceTimersByTime(500));
    fireEvent.contextMenu(row);
    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeInTheDocument();
    act(() => vi.advanceTimersByTime(1000));
    expect(hover).toBeEmptyDOMElement();

    fireEvent.mouseLeave(row);
    fireEvent.mouseEnter(row);
    act(() => vi.advanceTimersByTime(1000));
    expect(hover).toBeEmptyDOMElement();

    fireEvent.keyDown(screen.getByRole("menuitem", { name: "Copy" }), {
      key: "Escape",
    });
    act(() => vi.advanceTimersByTime(1000));
    expect(screen.queryByRole("menu")).toBeNull();
    expect(hover).toBeEmptyDOMElement();

    fireEvent.mouseLeave(row);
    fireEvent.mouseEnter(row);
    act(() => vi.advanceTimersByTime(999));
    expect(hover).toBeEmptyDOMElement();
    act(() => vi.advanceTimersByTime(1));
    expect(hover).toHaveTextContent("users");
  });

  test("real menu opening clears an already visible hover", () => {
    vi.useFakeTimers();
    render(
      <HoverStateProvider>
        <HoverMenu />
      </HoverStateProvider>
    );
    const row = screen.getByRole("button", { name: "Schema row" });
    fireEvent.mouseEnter(row);
    act(() => vi.advanceTimersByTime(1000));
    expect(screen.getByTestId("hover-state")).toHaveTextContent("users");

    fireEvent.contextMenu(row);

    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeInTheDocument();
    expect(screen.getByTestId("hover-state")).toBeEmptyDOMElement();
  });

  test("callback changes do not report closure while open and imperative hide uses the current callback", () => {
    const ref = createRef<SchemaContextMenuHandle>();
    const first = vi.fn();
    const latest = vi.fn();
    const { rerender } = render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={first} />
    );
    showMenu(ref);
    expect(first.mock.calls).toEqual([[true]]);

    rerender(<SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={latest} />);
    expect(first.mock.calls).toEqual([[true]]);
    expect(latest).not.toHaveBeenCalled();
    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeInTheDocument();

    act(() => ref.current?.hide());
    expect(first.mock.calls).toEqual([[true]]);
    expect(latest.mock.calls).toEqual([[false]]);
  });

  test("unmounting an open menu releases its current callback", () => {
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    const { unmount } = render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );
    showMenu(ref);

    unmount();

    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });

  test("repeated show preserves the trigger's toggle behavior", () => {
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );
    showMenu(ref);
    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeInTheDocument();

    showMenu(ref, makeNode("events"));

    expect(screen.queryByRole("menu")).toBeNull();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });

  test("retargeting to an empty menu reports closure without reopening", () => {
    mocks.useSchemaPaneContextMenu.mockImplementation((node: TreeNode | null) =>
      node && node.key !== "table/empty"
        ? [{ key: "copy-name", label: "Copy", icon: null }]
        : []
    );
    const ref = createRef<SchemaContextMenuHandle>();
    const onOpenChange = vi.fn();
    render(
      <SchemaContextMenu ref={ref} {...noopDeps} onOpenChange={onOpenChange} />
    );
    showMenu(ref);
    expect(screen.getByRole("menuitem", { name: "Copy" })).toBeInTheDocument();
    expect(onOpenChange.mock.calls).toEqual([[true]]);

    showMenu(ref, makeNode("empty"));

    expect(screen.queryByRole("menu")).toBeNull();
    expect(onOpenChange.mock.calls).toEqual([[true], [false]]);
  });
});
