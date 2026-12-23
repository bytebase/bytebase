import { act, type ReactElement } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { MCPConsentReveal, MCPConsentWords, moveDuration } from "./MCPConsentMotion";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLElement;
let root: ReturnType<typeof createRoot>;
const render = (element: ReactElement) => act(() => root.render(element));

beforeEach(() => {
  container = document.createElement("div");
  document.body.appendChild(container);
  root = createRoot(container);
});

afterEach(() => {
  act(() => root.unmount());
  container.remove();
});

describe("MCPConsentWords", () => {
  test("fades in new words, and the first ones only once they come back", () => {
    const fades = () =>
      container.querySelector("span")?.className.includes("starting:opacity-0");
    render(<MCPConsentWords>Read only</MCPConsentWords>);
    expect(fades()).toBe(false);
    render(<MCPConsentWords>Read and write</MCPConsentWords>);
    expect(container.textContent).toBe("Read and write");
    expect(fades()).toBe(true);
    render(<MCPConsentWords>Read only</MCPConsentWords>);
    expect(fades()).toBe(true);
  });
});

describe("MCPConsentReveal", () => {
  test("without motion, comes and goes at once and leaves nothing behind", () => {
    const show = (shown: boolean) =>
      render(<MCPConsentReveal shown={shown}>caution</MCPConsentReveal>);
    show(false);
    expect(container.textContent).toBe("");
    show(true);
    expect(container.textContent).toBe("caution");
    show(false);
    expect(container.textContent).toBe("");
  });
});

describe("moveDuration", () => {
  test.each([
    { from: 0, to: 40, ms: 172 },
    { from: 0, to: 200, ms: 220 },
    { from: 0, to: 2000, ms: 300 },
    { from: 2000, to: 0, ms: 225 },
  ])("takes $ms ms from $from to $to", ({ from, to, ms }) => {
    expect(moveDuration(from, to)).toBe(ms);
  });
});

describe("MCPConsentPanel", () => {
  const size = { height: 100, width: 300 };
  const moves: string[][] = [];
  let resized = () => {};
  let inside: Partial<Animation>[] = [];
  let midMove: number | undefined;
  const show = (shown: boolean) =>
    render(<MCPConsentReveal shown={shown}>caution</MCPConsentReveal>);
  const resizeTo = (next: Partial<typeof size>) => {
    Object.assign(size, next);
    resized();
  };

  beforeEach(() => {
    Object.assign(size, { height: 100, width: 300 });
    moves.length = 0;
    inside = [];
    midMove = undefined;
    vi.stubGlobal(
      "ResizeObserver",
      class {
        constructor(callback: () => void) {
          resized = callback;
        }
        observe() {}
        disconnect() {}
      }
    );
    vi.spyOn(window, "getComputedStyle").mockReturnValue({
      transitionDuration: "0.2s",
      animationDuration: "0s",
      animationName: "none",
    } as CSSStyleDeclaration);
    const proto = HTMLElement.prototype;
    vi.spyOn(proto, "offsetHeight", "get").mockImplementation(
      () => size.height
    );
    vi.spyOn(proto, "offsetWidth", "get").mockImplementation(() => size.width);
    // A panel is as high as its style says, or as its move has got to.
    vi.spyOn(proto, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement
    ) {
      return {
        top: 0,
        height: midMove ?? Number.parseFloat(this.style.height || "0"),
      } as DOMRect;
    });
    Object.assign(proto, {
      getAnimations: () => inside,
      animate: ({ height }: { height: string[] }) => {
        moves.push(height);
        return { playState: "running", cancel: () => {} };
      },
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    Reflect.deleteProperty(HTMLElement.prototype, "getAnimations");
    Reflect.deleteProperty(HTMLElement.prototype, "animate");
  });

  test("does not move on load", () => {
    show(true);
    expect(moves).toEqual([]);
  });

  test("a second click starts from where the move is", () => {
    show(false);
    show(true);
    midMove = 40;
    show(false);
    expect(moves).toEqual([
      ["0px", "100px"],
      ["40px", "0px"],
    ]);
  });

  test("moves only over the part that is on screen", () => {
    size.height = window.innerHeight + 500;
    show(false);
    show(true);
    expect(moves).toEqual([["0px", `${window.innerHeight}px`]]);
  });

  test("moves when its content changes, but not when the window rewraps it", () => {
    show(true);
    resizeTo({ height: 200, width: 200 });
    expect(moves).toEqual([]);
    resizeTo({ height: 220 });
    expect(moves).toEqual([["200px", "220px"]]);
  });

  test("follows a panel that moves inside it", () => {
    show(true);
    inside = [{ id: "mcp-consent-move", playState: "running" }];
    resizeTo({ height: 200 });
    expect(moves).toEqual([]);
  });
});
