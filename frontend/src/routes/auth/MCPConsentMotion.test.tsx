import { act, type ReactElement, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { MCPConsentReveal, MCPConsentWords, moveDuration } from "./MCPConsentMotion";

(
  globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }
).IS_REACT_ACT_ENVIRONMENT = true;

let container: HTMLElement;
let root: ReturnType<typeof createRoot>;
// Async, since what one click changes moves once all of it has rendered.
const render = (element: ReactElement) =>
  act(async () => root.render(element));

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
  test("fades in new words, and the first ones only once they come back", async () => {
    const fades = () =>
      container.querySelector("span")?.className.includes("starting:opacity-0");
    await render(<MCPConsentWords>Read only</MCPConsentWords>);
    expect(fades()).toBe(false);
    await render(<MCPConsentWords>Read and write</MCPConsentWords>);
    expect(container.textContent).toBe("Read and write");
    expect(fades()).toBe(true);
    await render(<MCPConsentWords>Read only</MCPConsentWords>);
    expect(fades()).toBe(true);
  });
});

describe("MCPConsentReveal", () => {
  test("without motion, comes and goes at once and leaves nothing behind", async () => {
    const show = (shown: boolean) =>
      render(<MCPConsentReveal shown={shown}>caution</MCPConsentReveal>);
    await show(false);
    expect(container.textContent).toBe("");
    await show(true);
    expect(container.textContent).toBe("caution");
    await show(false);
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
  const durations: number[] = [];
  let resized = () => {};
  let inside: Partial<Animation>[] = [];
  let midMove: number | undefined;
  const show = (shown: boolean) =>
    render(<MCPConsentReveal shown={shown}>caution</MCPConsentReveal>);
  const resizeTo = (next: Partial<typeof size>) => {
    Object.assign(size, next);
    return act(async () => resized());
  };

  beforeEach(() => {
    Object.assign(size, { height: 100, width: 300 });
    moves.length = 0;
    durations.length = 0;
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
    // The Collapsible takes a closing panel away at once if it has no size.
    vi.spyOn(proto, "scrollHeight", "get").mockImplementation(
      () => size.height
    );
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
      getAnimations: () =>
        inside.map((move) => ({ finished: new Promise(() => {}), ...move })),
      animate: (
        { height }: { height: string[] },
        { duration }: { duration: number }
      ) => {
        moves.push(height);
        durations.push(duration);
        return { playState: "running", cancel: () => {} };
      },
    });
  });

  afterEach(() => {
    // The Collapsible uses the fakes on later frames for as long as it is there.
    act(() => root.unmount());
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    Reflect.deleteProperty(HTMLElement.prototype, "getAnimations");
    Reflect.deleteProperty(HTMLElement.prototype, "animate");
  });

  test("does not move on load", async () => {
    await show(true);
    expect(moves).toEqual([]);
  });

  test("a second click starts from where the move is", async () => {
    await show(false);
    await show(true);
    midMove = 40;
    await show(false);
    expect(moves).toEqual([
      ["0px", "100px"],
      ["40px", "0px"],
    ]);
  });

  test("moves only over the part that is on screen", async () => {
    size.height = window.innerHeight + 500;
    await show(false);
    await show(true);
    expect(moves).toEqual([["0px", `${window.innerHeight}px`]]);
  });

  test("moves when its content changes, but not when the window rewraps it", async () => {
    await show(true);
    Object.assign(size, { height: 200, width: 200 });
    await act(async () => window.dispatchEvent(new Event("resize")));
    await resizeTo({});
    expect(moves).toEqual([]);
    // Narrower by a scrollbar that came with the content.
    await resizeTo({ height: 220, width: 185 });
    expect(moves).toEqual([["200px", "220px"]]);
  });

  test("does not move for what a resize leads to once it has rendered", async () => {
    await show(true);
    await act(async () => {
      window.dispatchEvent(new Event("resize"));
      size.height = 80;
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
    await resizeTo({});
    expect(moves).toEqual([]);
  });

  test("leaves out of a click's moves a panel that is gone again", async () => {
    size.height = 700;
    await render(<MCPConsentReveal shown>gone</MCPConsentReveal>);
    const resizeGone = resized;
    const other = document.createElement("div");
    document.body.appendChild(other);
    const otherRoot = createRoot(other);
    await act(async () =>
      otherRoot.render(<MCPConsentReveal shown>stays</MCPConsentReveal>)
    );
    size.height = 40;
    await act(async () => {
      resizeGone();
      resized();
      container.remove();
    });
    expect(moves).toEqual([["700px", "40px"]]);
    act(() => otherRoot.unmount());
    other.remove();
  });

  test("moves all that one click changes for the same time", async () => {
    const showBoth = (list: boolean) =>
      render(
        <>
          <MCPConsentReveal shown={list}>list</MCPConsentReveal>
          <MCPConsentReveal shown={!list}>caution</MCPConsentReveal>
        </>
      );
    await showBoth(true);
    await showBoth(false);
    expect(moves).toEqual([
      ["100px", "0px"],
      ["0px", "100px"],
    ]);
    expect(durations).toEqual([190, 190]);
  });

  test("holds all that one click changes before it measures any of it", async () => {
    const both = (words: string) =>
      render(
        <>
          <MCPConsentReveal shown>{words} list</MCPConsentReveal>
          <MCPConsentReveal shown>{words} caution</MCPConsentReveal>
        </>
      );
    await both("long");
    const held: string[][] = [];
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(
      () => {
        held.push(
          [...container.querySelectorAll<HTMLElement>(".transition-opacity")].map(
            (panel) => panel.style.height
          )
        );
        return 40;
      }
    );
    await both("short");
    expect(held[0]).toEqual(["100px", "100px"]);
    expect(moves).toEqual([
      ["100px", "40px"],
      ["100px", "40px"],
    ]);
    await both("short");
    const panels = container.querySelectorAll<HTMLElement>(".transition-opacity");
    expect([...panels].map(({ style }) => style.height)).toEqual(["", ""]);
  });

  test("holds its height when content inside changes on its own", async () => {
    let remove = () => {};
    const Names = () => {
      const [short, setShort] = useState(false);
      remove = () => setShort(true);
      return short ? "short" : "long";
    };
    await render(
      <MCPConsentReveal shown>
        <Names />
      </MCPConsentReveal>
    );
    const panel = container.querySelector<HTMLElement>(".transition-opacity")!;
    const held: string[] = [];
    vi.spyOn(HTMLElement.prototype, "offsetHeight", "get").mockImplementation(
      () => {
        held.push(panel.style.height);
        return 40;
      }
    );
    await act(async () => remove());
    expect(held[0]).toBe("100px");
    expect(moves).toEqual([["100px", "40px"]]);
  });

  test("keeps the height it has got to when it shrinks again during a move", async () => {
    size.height = 400;
    await show(true);
    const panel = container.querySelector<HTMLElement>(".transition-opacity")!;
    const canceled: string[] = [];
    Object.assign(HTMLElement.prototype, {
      animate: ({ height }: { height: string[] }) => {
        moves.push(height);
        return { cancel: () => canceled.push(panel.style.height) };
      },
    });
    await resizeTo({ height: 60 });
    midMove = 300;
    await resizeTo({ height: 200 });
    // Without the move, only its style keeps it from being laid out shorter.
    expect(canceled).toEqual(["300px"]);
    expect(moves).toEqual([
      ["400px", "60px"],
      ["300px", "200px"],
    ]);
    expect(panel.style.height).toBe("");
  });

  test("does not move an end that is past the window before and after", async () => {
    size.height = window.innerHeight + 500;
    await show(true);
    await resizeTo({ height: window.innerHeight + 100 });
    expect(moves).toEqual([]);
  });

  test("puts what is closing out of reach at once", async () => {
    Object.assign(HTMLElement.prototype, {
      getAnimations: () => [{ finished: new Promise(() => {}) }],
    });
    await show(true);
    await show(false);
    // Past the frames in which the Collapsible decides whether to keep it.
    await act(() => new Promise((resolve) => setTimeout(resolve, 100)));
    const panel = container.querySelector("[inert]");
    expect(panel?.textContent).toBe("caution");
  });

  test("follows a panel that moves inside it", async () => {
    await show(true);
    const { promise, resolve } = Promise.withResolvers<Animation>();
    inside = [
      { id: "mcp-consent-move", playState: "running", finished: promise },
    ];
    await resizeTo({ height: 200 });
    // Its last step comes with its end, when it no longer runs.
    inside = [];
    size.height = 204;
    await act(async () => resolve({} as Animation));
    await resizeTo({});
    expect(moves).toEqual([]);
    await resizeTo({ height: 300 });
    expect(moves).toEqual([["204px", "300px"]]);
  });
});
