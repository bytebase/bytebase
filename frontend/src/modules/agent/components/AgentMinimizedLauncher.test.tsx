import { screen, within } from "@testing-library/react";
import { act, type ComponentProps } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { AgentMinimizedLauncher } from "./AgentMinimizedLauncher";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) =>
      key === "agent.attention.needs-input" ? "Agent needs your input" : key === "common.close" ? "Close" : "Agent",
  }),
}));

const attentionChats = [
  {
    chatId: "question",
    title: "Investigate query latency",
    prompt: "Which environment should I inspect?",
  },
  {
    chatId: "approval",
    title: "Update project settings",
    prompt: "Allow this project title change?",
  },
];

function getPreview() {
  return screen.getByRole("region", { name: "Agent needs your input" });
}

let resizeCallbacks: (() => void)[];
let disconnects: ReturnType<typeof vi.fn>[];
let rects: Map<Element, DOMRect>;
let cleanups: (() => void)[];

function renderLauncher(
  props: Partial<ComponentProps<typeof AgentMinimizedLauncher>> = {}
) {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  const onOpen = vi.fn();
  const render = (
    nextProps: Partial<ComponentProps<typeof AgentMinimizedLauncher>>
  ) => root.render(<AgentMinimizedLauncher {...nextProps} onOpen={onOpen} />);
  act(() => render(props));
  const button = container.querySelector<HTMLButtonElement>("button")!;
  button.setPointerCapture = vi.fn();
  button.releasePointerCapture = vi.fn();
  const unmount = () => act(() => root.unmount());
  cleanups.push(unmount);
  return { button, onOpen, render, unmount };
}

function createFooter(height: number, left = 0, width = window.innerWidth, slot = "sticky-action-footer") {
  const footer = document.createElement("footer");
  footer.dataset.slot = slot;
  rects.set(
    footer,
    new DOMRect(left, window.innerHeight - height, width, height)
  );
  return footer;
}

function notifyResize() {
  act(() => {
    for (const callback of resizeCallbacks) callback();
  });
}

function pointer(
  button: HTMLButtonElement,
  type: string,
  init: PointerEventInit = {}
) {
  act(() => {
    button.dispatchEvent(
      new PointerEvent(type, {
        bubbles: true,
        button: 0,
        pointerId: 1,
        isPrimary: true,
        clientX: 1564,
        clientY: 964,
        ...init,
      })
    );
  });
}

beforeEach(() => {
  resizeCallbacks = [];
  disconnects = [];
  rects = new Map();
  cleanups = [];
  vi.stubGlobal("innerWidth", 1600);
  vi.stubGlobal("innerHeight", 1000);
  vi.stubGlobal(
    "ResizeObserver",
    class {
      observe = vi.fn();
      disconnect = vi.fn();
      constructor(callback: () => void) {
        resizeCallbacks.push(callback);
        disconnects.push(this.disconnect);
      }
    }
  );
  vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(
    function (this: Element) {
      if (
        this instanceof HTMLButtonElement &&
        this.hasAttribute("data-agent-window")
      ) {
        const bottom = Number.parseFloat(this.style.bottom) || 16;
        const right = Number.parseFloat(this.style.right) || 16;
        return new DOMRect(
          window.innerWidth - right - 40,
          window.innerHeight - bottom - 40,
          40,
          40
        );
      }
      return rects.get(this) ?? new DOMRect();
    }
  );
});

afterEach(() => {
  for (const cleanup of cleanups) cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  document.body.innerHTML = "";
});

describe("AgentMinimizedLauncher", () => {
  test("moves clear of an open sheet and returns without saving the temporary offset", async () => {
    const header = document.createElement("div");
    header.dataset.slot = "sheet-header";
    rects.set(header, new DOMRect(window.innerWidth - 384,0,384,60));
    document.body.append(header);
    const onPositionChange=vi.fn();
    const {button} = renderLauncher({onPositionChange});
    expect(button.style.right).toBe("400px");
    await act(async()=>header.remove());
    expect(button.style.right).toBe("16px");
    expect(onPositionChange).not.toHaveBeenCalled();
  });

  test.each(["pointerup", "pointercancel", "lostpointercapture"])(
    "moves the launcher off the sheet on %s and restores the drop position when it closes",
    async (endEvent) => {
      const header = document.createElement("div");
      header.dataset.slot = "sheet-header";
      rects.set(header, new DOMRect(1216, 0, 384, 60));
      document.body.append(header);
      const onPositionChange = vi.fn();
      const { button } = renderLauncher({ onPositionChange });

      pointer(button, "pointerdown", { clientX: 1180 });
      pointer(button, "pointermove", { clientX: 1480 });
      expect(button.style.right).toBe("100px");
      pointer(button, endEvent, { clientX: 1480 });
      expect(button.style.right).toBe("400px");

      await act(async () => header.remove());
      expect(button.style.right).toBe("100px");
      expect(onPositionChange).toHaveBeenCalledExactlyOnceWith({
        right: 100,
        bottom: 16,
      });
    }
  );

  test("restores a manual position without saving temporary footer displacement", async () => {
    const footer = createFooter(72, 0, 500);
    document.body.appendChild(footer);
    const onPositionChange = vi.fn();
    const { button } = renderLauncher({
      initialPosition: { right: 1316, bottom: 16 },
      onPositionChange,
    });
    expect(button.style.right).toBe("1316px");
    expect(button.style.bottom).toBe("88px");
    notifyResize();
    expect(onPositionChange).not.toHaveBeenCalled();

    await act(async () => footer.remove());
    expect(button.style.bottom).toBe("16px");
    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 1464, clientY: 864 });
    pointer(button, "pointerup");
    expect(onPositionChange).toHaveBeenLastCalledWith({
      right: 1416,
      bottom: 116,
    });
  });

  test("remains a labeled icon button and opens only when clicked", () => {
    const { button, onOpen } = renderLauncher();
    expect(button.type).toBe("button");
    expect(button.getAttribute("aria-label")).toBe("Agent");
    expect(button.title).toBe("Agent");
    expect(button.querySelector(".lucide-bot")).toBeInstanceOf(SVGElement);
    expect(screen.queryByRole("region", { name: "Agent needs your input" })).toBeNull();
    expect(button.style.bottom).toBe("16px");
    expect(onOpen).not.toHaveBeenCalled();
    act(() => button.click());
    expect(onOpen).toHaveBeenCalledOnce();
  });

  test("opens the selected waiting chat without taking action on its request", async () => {
    const onOpenChat = vi.fn();
    const { onOpen } = renderLauncher({ attentionChats, onOpenChat });

    await act(async () => {});
    const preview = getPreview();
    expect(preview.closest('[data-bb-layer-family="agent"]')).not.toBeNull();
    const rows = within(within(preview).getByRole("list")).getAllByRole("button");
    expect(rows).toHaveLength(2);
    expect(rows[0]).toHaveTextContent("Which environment should I inspect?");
    expect(rows[1]).toHaveTextContent("Allow this project title change?");

    await act(async () => rows[1].click());
    expect(onOpenChat).toHaveBeenCalledExactlyOnceWith("approval");
    expect(onOpen).not.toHaveBeenCalled();
    expect(getPreview()).toBe(preview);
  });

  test("Close hides only the notice until a new request arrives", async () => {
    const onOpenChat = vi.fn();
    const { button, render, onOpen } = renderLauncher({ attentionChats, onOpenChat });
    await act(async () => within(getPreview()).getByRole("button", {name:"Close"}).click());
    expect(screen.queryByRole("region")).toBeNull();
    expect(button).toHaveFocus();
    expect(onOpen).not.toHaveBeenCalled();
    expect(onOpenChat).not.toHaveBeenCalled();

    await act(async () => render({attentionChats: [attentionChats[0]], onOpenChat}));
    expect(screen.queryByRole("region")).toBeNull();
    await act(async () => render({attentionChats: [{...attentionChats[0], requestId:"next"}], onOpenChat}));
    expect(getPreview()).toBeVisible();
  });

  test("keeps inline actions clear of the waiting notice and restores position on close", async () => {
    const actions = createFooter(32, 1100, 480, "inline-form-actions");
    rects.set(actions, new DOMRect(1100, 870, 480, 32));
    document.body.append(actions);
    const {button} = renderLauncher({attentionChats, onOpenChat:vi.fn()});
    const preview = getPreview();
    rects.set(preview, new DOMRect(1264, 840, 320, 100));
    act(() => { window.dispatchEvent(new Event("resize")); });
    expect(button.getBoundingClientRect().bottom).toBeLessThan(870);
    await act(async () => within(preview).getByRole("button",{name:"Close"}).click());
    expect(button.style.bottom).toBe("16px");
  });

  test("leaves page focus and Escape alone while a chat is waiting", async () => {
    const pageButton = document.createElement("button");
    document.body.appendChild(pageButton);
    pageButton.focus();
    const onEscape = vi.fn();
    window.addEventListener("keydown", onEscape, { once: true });
    cleanups.push(() => window.removeEventListener("keydown", onEscape));
    renderLauncher({ attentionChats, onOpenChat: vi.fn() });

    await act(async () => {});
    const preview = getPreview();
    expect(document.activeElement).toBe(pageButton);
    expect(
      pageButton.closest('[data-base-ui-inert], [inert], [aria-hidden="true"]')
    ).toBeNull();
    await act(async () => {
      pageButton.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      pageButton.dispatchEvent(new PointerEvent("pointerup", { bubbles: true }));
      pageButton.click();
      const escape = new KeyboardEvent("keydown", {
        key: "Escape",
        bubbles: true,
        cancelable: true,
      });
      pageButton.dispatchEvent(escape);
      expect(escape.defaultPrevented).toBe(false);
    });
    expect(onEscape).toHaveBeenCalledOnce();
    expect(document.activeElement).toBe(pageButton);
    expect(getPreview()).toBe(preview);
  });

  test("keeps preview rows in the tab order after focus moves to the page or launcher", async () => {
    const pageField = document.createElement("input");
    document.body.appendChild(pageField);
    const { button } = renderLauncher({ attentionChats, onOpenChat: vi.fn() });

    await act(async () => {});
    const preview = getPreview();
    const rows = within(within(preview).getByRole("list")).getAllByRole("button");
    for (const outside of [pageField, button]) {
      await act(async () => rows[0].focus());
      expect(rows[0]).toHaveFocus();
      await act(async () => outside.focus());
      expect(outside).toHaveFocus();
      expect(pageField.closest("[data-base-ui-inert], [inert]")).toBeNull();
      expect(rows.map((row) => row.tabIndex)).toEqual([0, 0]);
    }
  });

  test("reflects the current requests and removes the preview when none remain", async () => {
    const onOpenChat = vi.fn();
    const { button, render, onOpen } = renderLauncher({ onOpenChat });

    await act(async () => render({ attentionChats, onOpenChat }));
    expect(within(getPreview()).getAllByRole("listitem")).toHaveLength(2);
    await act(async () =>
      render({
        attentionChats: [{ ...attentionChats[0], prompt: "Which database?" }],
        onOpenChat,
      })
    );
    const row = within(getPreview()).getByRole("listitem");
    expect(row).toHaveTextContent("Which database?");
    expect(row).not.toHaveTextContent("Allow this project title change?");

    await act(async () => render({ attentionChats: [], onOpenChat }));
    expect(screen.queryByRole("region", { name: "Agent needs your input" })).toBeNull();
    expect(screen.getByRole("button", { name: "Agent" })).toBe(button);
    act(() => button.click());
    expect(onOpen).toHaveBeenCalledOnce();
  });

  test("keeps the waiting preview visible when the launcher is dragged", async () => {
    const onOpenChat = vi.fn();
    const { button, onOpen } = renderLauncher({ attentionChats, onOpenChat });
    await act(async () => {});
    const preview = getPreview();

    await act(async () => {
      pointer(button, "pointerdown");
      pointer(button, "pointermove", { clientX: 1364, clientY: 864 });
      pointer(button, "pointerup");
      button.dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 1 }));
    });

    expect(button.style.right).toBe("216px");
    expect(button.style.bottom).toBe("116px");
    expect(getPreview()).toBe(preview);
    expect(onOpen).not.toHaveBeenCalled();
    expect(onOpenChat).not.toHaveBeenCalled();
  });

  test("shows all waiting chats and renders long prompts as plain text", async () => {
    const title = "LongTitle".repeat(50);
    const prompt = '<strong id="unsafe-preview">Which database?</strong>'.repeat(10);
    const { unmount } = renderLauncher({
      attentionChats: Array.from({ length: 8 }, (_, index) => ({
        chatId: `chat-${index}`,
        title: index === 7 ? title : `Chat ${index}`,
        prompt,
      })),
      onOpenChat: vi.fn(),
    });

    await act(async () => {});
    const preview = getPreview();
    const rows = within(within(preview).getByRole("list")).getAllByRole("button");
    expect(rows).toHaveLength(8);
    expect(rows[7]).toHaveTextContent(title);
    expect(rows[7]).toHaveTextContent(prompt);
    expect(preview.querySelector("#unsafe-preview")).toBeNull();
    unmount();
    cleanups = [];
    expect(preview.isConnected).toBe(false);
  });

  test.each(["mouse", "touch", "pen"])(
    "drags with a %s pointer without opening on release",
    (pointerType) => {
      const { button, onOpen } = renderLauncher();
      pointer(button, "pointerdown", { pointerType });
      pointer(button, "pointermove", {
        pointerType,
        clientX: 1364,
        clientY: 864,
      });
      pointer(button, "pointerup", { pointerType });
      act(() => button.dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 1 })));

      expect(button.style.right).toBe("216px");
      expect(button.style.bottom).toBe("116px");
      expect(button.setPointerCapture).toHaveBeenCalledWith(1);
      expect(button.releasePointerCapture).toHaveBeenCalledWith(1);
      expect(onOpen).not.toHaveBeenCalled();
      notifyResize();
      expect(button.style.right).toBe("216px");
      expect(button.style.bottom).toBe("116px");

      pointer(button, "pointerdown");
      pointer(button, "pointerup");
      act(() => button.click());
      expect(onOpen).toHaveBeenCalledOnce();
    }
  );

  test("allows click jitter and keyboard activation after dragging", () => {
    const { button, onOpen } = renderLauncher();
    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 1566, clientY: 966 });
    pointer(button, "pointerup");
    act(() => button.dispatchEvent(new MouseEvent("click", { bubbles: true, detail: 1 })));
    expect(onOpen).toHaveBeenCalledOnce();
    expect(button.style.bottom).toBe("16px");

    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 1364, clientY: 864 });
    pointer(button, "pointerup");
    act(() => button.click());
    expect(onOpen).toHaveBeenCalledTimes(2);
  });

  test("clamps dragging and viewport changes to the visible bounds", () => {
    const { button } = renderLauncher();
    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: -1000, clientY: -1000 });
    expect(button.getBoundingClientRect().left).toBe(16);
    expect(button.getBoundingClientRect().top).toBe(16);
    pointer(button, "pointerup");

    vi.stubGlobal("innerWidth", 390);
    vi.stubGlobal("innerHeight", 844);
    act(() => window.dispatchEvent(new Event("resize")));
    expect(button.getBoundingClientRect().left).toBe(16);
    expect(button.getBoundingClientRect().top).toBe(16);

    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 4000, clientY: 4000 });
    pointer(button, "pointerup");
    expect(button.style.right).toBe("16px");
    expect(button.style.bottom).toBe("16px");
  });

  test.each(["sticky-action-footer", "sheet-footer"])("checks %s collisions at the dragged horizontal position", (slot) => {
    const footer = createFooter(72, 0, 500, slot);
    document.body.appendChild(footer);
    const { button } = renderLauncher();
    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 264 });
    pointer(button, "pointerup");
    expect(button.style.right).toBe("1316px");
    expect(button.style.bottom).toBe("88px");
    expect(button.getBoundingClientRect().bottom).toBeLessThan(footer.getBoundingClientRect().top);
    notifyResize();
    expect(button.style.bottom).toBe("88px");
    pointer(button, "pointerdown");
    pointer(button, "pointermove", { clientX: 2864 });
    pointer(button, "pointerup");
    expect(button.style.right).toBe("16px");
    expect(button.style.bottom).toBe("88px");
  });

  test("ignores secondary pointers and stops when pointer capture is lost", () => {
    const { button } = renderLauncher();
    pointer(button, "pointerdown", { button: 2 });
    pointer(button, "pointermove", { clientX: 1364, clientY: 864 });
    expect(button.style.bottom).toBe("16px");

    pointer(button, "pointerdown");
    pointer(button, "pointermove", { pointerId: 2, clientX: 1364, clientY: 864 });
    expect(button.style.bottom).toBe("16px");
    pointer(button, "lostpointercapture");
    pointer(button, "pointermove", { clientX: 1364, clientY: 864 });
    expect(button.style.bottom).toBe("16px");

    pointer(button, "pointerdown");
    pointer(button, "pointercancel");
    pointer(button, "pointermove", { clientX: 1364, clientY: 864 });
    expect(button.style.bottom).toBe("16px");
  });

  test.each([
    { slot: "sticky-action-footer", width: 1600, height: 1000, footerHeight: 72 },
    { slot: "sticky-action-footer", width: 390, height: 844, footerHeight: 120 },
    { slot: "sheet-footer", width: 1600, height: 1000, footerHeight: 72 },
    { slot: "sheet-footer", width: 390, height: 844, footerHeight: 120 },
  ])(
    "clears an already mounted $slot at $width px without oscillating",
    ({ slot, width, height, footerHeight }) => {
      vi.stubGlobal("innerWidth", width);
      vi.stubGlobal("innerHeight", height);
      const footer = createFooter(footerHeight, 0, width, slot);
      document.body.appendChild(footer);
      const { button } = renderLauncher();
      for (let i = 0; i < 4; i++) {
        expect(button.style.bottom).toBe(`${footerHeight + 16}px`);
        expect(button.getBoundingClientRect().bottom).toBe(
          height - footerHeight - 16
        );
        notifyResize();
      }
    }
  );

  test("tracks footer mount, wrapping, visibility, and removal", async () => {
    const { button } = renderLauncher();
    const footer = createFooter(72);
    await act(async () => {
      document.body.appendChild(footer);
    });
    expect(button.style.bottom).toBe("88px");

    rects.set(footer, new DOMRect(0, 864, 1600, 136));
    notifyResize();
    expect(button.style.bottom).toBe("152px");

    footer.style.display = "none";
    notifyResize();
    expect(button.style.bottom).toBe("16px");
    footer.style.display = "";
    notifyResize();
    expect(button.style.bottom).toBe("152px");

    await act(async () => footer.remove());
    expect(button.style.bottom).toBe("16px");
  });

  test.each([
    { width: 1440, height: 1000, footerLeft: 608 },
    { width: 390, height: 844, footerLeft: 0 },
  ])("docks in free sheet-footer space at $width px without covering actions or the approval caption", async ({ width, height, footerLeft }) => {
    vi.stubGlobal("innerWidth", width);
    vi.stubGlobal("innerHeight", height);
    const footer = createFooter(69, footerLeft, width - footerLeft, "sheet-footer");
    const cancel = document.createElement("button");
    const create = document.createElement("button");
    footer.append(cancel, create);
    rects.set(cancel, new DOMRect(width - 171, height - 53, 71, 36));
    rects.set(create, new DOMRect(width - 92, height - 53, 68, 36));
    const caption = document.createElement("span");
    rects.set(caption, new DOMRect(width - 160, height - 117, 136, 20));
    document.body.append(caption, footer);
    const onPositionChange = vi.fn();
    const { button } = renderLauncher({ onPositionChange });
    const launcher = button.getBoundingClientRect();
    expect(launcher.left).toBe(footerLeft + 16);
    expect(launcher.top).toBeGreaterThanOrEqual(footer.getBoundingClientRect().top);
    for (const element of [cancel, create, caption]) {
      const other = element.getBoundingClientRect();
      expect(launcher.left < other.right && launcher.right > other.left && launcher.top < other.bottom && launcher.bottom > other.top).toBe(false);
    }
    expect(onPositionChange).not.toHaveBeenCalled();
    await act(async () => footer.remove());
    expect(button.style.right).toBe("16px");
    expect(button.style.bottom).toBe("16px");
  });

  test("keeps vertical avoidance when sheet-footer children leave no proven left-side space", () => {
    const footer = createFooter(69, 0, 1600, "sheet-footer");
    const actions = document.createElement("div");
    footer.appendChild(actions);
    rects.set(actions, new DOMRect(24, 947, 1552, 36));
    document.body.appendChild(footer);
    const { button } = renderLauncher();
    expect(button.style.right).toBe("16px");
    expect(button.style.bottom).toBe("85px");
  });

  test.each([
    { event: "transitionend", width: 1600, height: 1000, footerHeight: 72 },
    { event: "transitioncancel", width: 1600, height: 1000, footerHeight: 72 },
    { event: "transitionend", width: 390, height: 844, footerHeight: 120 },
    { event: "transitioncancel", width: 390, height: 844, footerHeight: 120 },
  ])("remeasures an entering footer ancestor on $event at $width px and restores the manual position", ({ event, width, height, footerHeight }) => {
    vi.stubGlobal("innerWidth", width);
    vi.stubGlobal("innerHeight", height);
    const popup = document.createElement("div");
    const footer = createFooter(footerHeight, width, width, "sheet-footer");
    popup.appendChild(footer);
    document.body.appendChild(popup);
    const onPositionChange = vi.fn();
    const { button } = renderLauncher({ initialPosition: { right: 116, bottom: 16 }, onPositionChange });
    expect(button.style.bottom).toBe("16px");

    rects.set(footer, new DOMRect(0, height - footerHeight, width, footerHeight));
    act(() => popup.dispatchEvent(new Event(event, { bubbles: true })));
    expect(button.style.bottom).toBe(`${footerHeight + 16}px`);
    expect(button.getBoundingClientRect().bottom).toBeLessThan(footer.getBoundingClientRect().top);

    rects.set(footer, new DOMRect(width, height - footerHeight, width, footerHeight));
    act(() => popup.dispatchEvent(new Event(event, { bubbles: true })));
    expect(button.style.right).toBe("116px");
    expect(button.style.bottom).toBe("16px");
    expect(onPositionChange).not.toHaveBeenCalled();
  });

  test("ignores unrelated and footer-descendant transitions and releases transition listeners on unmount", () => {
    const popup = document.createElement("div");
    const footer = createFooter(72, window.innerWidth, window.innerWidth, "sheet-footer");
    const child = document.createElement("button");
    footer.appendChild(child);
    popup.appendChild(footer);
    const unrelated = document.createElement("div");
    document.body.append(popup, unrelated);
    const measured = vi.spyOn(footer, "getBoundingClientRect");
    const { button, unmount } = renderLauncher();
    measured.mockClear();
    rects.set(footer, new DOMRect(0, 928, 1600, 72));
    act(() => {
      unrelated.dispatchEvent(new Event("transitionend", { bubbles: true }));
      child.dispatchEvent(new Event("transitioncancel", { bubbles: true }));
    });
    expect(measured).not.toHaveBeenCalled();
    expect(button.style.bottom).toBe("16px");

    act(() => popup.dispatchEvent(new Event("transitionend", { bubbles: true })));
    expect(button.style.bottom).toBe("88px");
    unmount();
    cleanups = [];
    measured.mockClear();
    act(() => {
      popup.dispatchEvent(new Event("transitionend", { bubbles: true }));
      popup.dispatchEvent(new Event("transitioncancel", { bubbles: true }));
    });
    expect(measured).not.toHaveBeenCalled();
  });

  test("ignores off-axis and offscreen footers and tracks scroll and viewport changes", () => {
    const footer = createFooter(72, 0, 500);
    document.body.appendChild(footer);
    const { button } = renderLauncher();
    expect(button.style.bottom).toBe("16px");

    rects.set(footer, new DOMRect(0, 928, 1600, 72));
    act(() => document.dispatchEvent(new Event("scroll")));
    expect(button.style.bottom).toBe("88px");

    vi.stubGlobal("innerWidth", 390);
    vi.stubGlobal("innerHeight", 844);
    rects.set(footer, new DOMRect(0, 724, 390, 120));
    act(() => window.dispatchEvent(new Event("resize")));
    expect(button.style.bottom).toBe("136px");

    rects.set(footer, new DOMRect(0, 900, 390, 120));
    act(() => document.dispatchEvent(new Event("scroll")));
    expect(button.style.bottom).toBe("16px");
  });

  test("keeps the icon on screen with an oversized footer and releases observers on unmount", () => {
    const footer = createFooter(1000);
    document.body.appendChild(footer);
    const { button, unmount } = renderLauncher();
    expect(button.getBoundingClientRect().top).toBe(16);
    unmount();
    cleanups = [];
    expect(
      disconnects.every((disconnect) => disconnect.mock.calls.length > 0)
    ).toBe(true);
    act(() => window.dispatchEvent(new Event("resize")));
  });
});
