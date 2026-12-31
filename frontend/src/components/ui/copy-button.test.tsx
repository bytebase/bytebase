import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { CopyButton } from "./copy-button";
import type { LayerFamily } from "./layer";

const mocks = vi.hoisted(() => ({
  writeTextToClipboard: vi.fn(),
  notify: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard: mocks.writeTextToClipboard,
}));

vi.mock("@/stores/app", () => ({
  useAppStore: { getState: () => ({ notify: mocks.notify }) },
}));

beforeEach(() => {
  vi.useFakeTimers();
  mocks.writeTextToClipboard.mockReset();
  mocks.writeTextToClipboard.mockResolvedValue(true);
  mocks.notify.mockReset();
});

afterEach(() => {
  cleanup();
  document.body.innerHTML = "";
  vi.useRealTimers();
});

describe("CopyButton", () => {
  test.each([
    [undefined, "h-6", 14],
    ["xs", "h-6", 14],
    ["sm", "h-7", 16],
    ["md", "h-8", 16],
    ["default", "h-8", 16],
  ] as const)(
    "uses the %s square control and managed glyph contract without an opt-in",
    async (size, height, iconSize) => {
      render(<CopyButton content="SELECT 1;" size={size} />);
      const button = screen.getByRole("button", { name: "common.copy" });
      expect(button).toHaveClass(height, "text-control", "hover:bg-control-bg");
      expect(button).not.toHaveClass("px-1");
      const icon = button.querySelector("svg");
      expect(icon).toHaveAttribute("width", String(iconSize));
      expect(icon).toHaveAttribute("height", String(iconSize));
      expect(icon).toHaveAttribute("aria-hidden", "true");
      await act(async () => fireEvent.click(button));
      const check = button.querySelector(".lucide-check");
      expect(check).toHaveClass("text-success");
      expect(check).toHaveAttribute("width", String(iconSize));
      expect(check).toHaveAttribute("height", String(iconSize));
    }
  );

  test.each([
    [undefined, "h-7", "text-xs", "leading-4", "gap-1.5", 14],
    ["sm", "h-7", "text-xs", "leading-4", "gap-1.5", 14],
    ["md", "h-8", "text-compact", "leading-5", "gap-1.5", 16],
    ["default", "h-8", "text-compact", "leading-5", "gap-1.5", 16],
  ] as const)(
    "uses the %s labeled control and glyph contract",
    async (size, height, text, leading, gap, iconSize) => {
      render(
        <CopyButton content="Original text" size={size}>
          Copy file
        </CopyButton>
      );
      const button = screen.getByRole("button", { name: "Copy file" });
      expect(button).toHaveClass(height, text, leading, gap);
      expect(button).not.toHaveClass("px-1");
      const icon = button.querySelector("svg");
      expect(icon).toHaveAttribute("width", String(iconSize));
      expect(icon).toHaveAttribute("height", String(iconSize));
      await act(async () => fireEvent.click(button));
      const check = button.querySelector(".lucide-check");
      expect(check).toHaveAttribute("width", String(iconSize));
      expect(check).toHaveAttribute("height", String(iconSize));
    }
  );

  test.each<{ tooltipLayer?: LayerFamily; expectedLayer: LayerFamily }>([
    { expectedLayer: "overlay" },
    { tooltipLayer: "agent", expectedLayer: "agent" },
  ])(
    "mounts the contextual tooltip into $expectedLayer",
    async ({ tooltipLayer, expectedLayer }) => {
      render(
        <CopyButton
          content="Original text"
          label="Copy SQL statement"
          tooltipLayer={tooltipLayer}
        />
      );
      const button = screen.getByRole("button", {
        name: "Copy SQL statement",
      });

      await act(async () => {
        button.focus();
        vi.advanceTimersByTime(100);
      });

      expect(
        document.getElementById(`bb-react-layer-${expectedLayer}`)?.textContent
      ).toContain("Copy SQL statement");
      const otherLayer = expectedLayer === "agent" ? "overlay" : "agent";
      expect(
        document.getElementById(`bb-react-layer-${otherLayer}`)?.textContent ?? ""
      ).not.toContain("Copy SQL statement");
    }
  );

  test("shows the tooltip from keyboard focus on the actual button", async () => {
    render(<CopyButton content="Original text" />);
    const button = screen.getByRole("button", { name: "common.copy" });

    await act(async () => {
      button.focus();
      vi.advanceTimersByTime(100);
    });

    expect(button).toHaveFocus();
    expect(button).toHaveAttribute("data-base-ui-tooltip-trigger");
    expect(document.getElementById("bb-react-layer-overlay")?.textContent).toContain("common.copy");
  });

  test("keeps a disabled copy command discoverable by hovering without copying", async () => {
    const content = vi.fn(() => "Original text");
    render(
      <CopyButton content={content} label="Copy SQL statement" disabled />
    );
    const button = screen.getByRole("button", { name: "Copy SQL statement" });
    const trigger = button.closest("[data-base-ui-tooltip-trigger]") ?? button;

    await act(async () => {
      fireEvent.pointerEnter(trigger, { pointerType: "mouse" });
      fireEvent.mouseEnter(trigger);
      fireEvent.mouseMove(trigger);
      vi.advanceTimersByTime(100);
    });

    expect(button).toBeDisabled();
    expect(
      document.getElementById("bb-react-layer-overlay")?.textContent
    ).toContain("Copy SQL statement");
    await act(async () => fireEvent.click(button));
    expect(content).not.toHaveBeenCalled();
    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
    expect(mocks.notify).not.toHaveBeenCalled();
  });

  test("copies deferred current content unchanged and shows feedback for two seconds", async () => {
    let currentContent = "Original text";
    const content = vi.fn(() => currentContent);
    render(<CopyButton content={content} tooltipLayer="agent" />);
    const button = screen.getByRole("button", { name: "common.copy" });
    expect(content).not.toHaveBeenCalled();
    currentContent = "Question with @Database and\na second line";

    await act(async () => fireEvent.click(button));

    expect(content).toHaveBeenCalledOnce();
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
      "Question with @Database and\na second line"
    );
    expect(mocks.notify).toHaveBeenCalledExactlyOnceWith({
      module: "bytebase",
      style: "SUCCESS",
      title: "common.copied",
    });
    expect(button.querySelector(".lucide-check")).toHaveClass("text-success");
    act(() => vi.advanceTimersByTime(1999));
    expect(button.querySelector(".lucide-check")).not.toBeNull();
    act(() => vi.advanceTimersByTime(1));
    expect(button.querySelector(".lucide-copy")).not.toBeNull();
  });

  test.each([undefined, "Copy file"])(
    "prevents duplicate writes and keeps focus during a pending copy with label %s",
    async (children) => {
      let finish!: (ok: boolean) => void;
      mocks.writeTextToClipboard.mockReturnValueOnce(
        new Promise<boolean>((resolve) => {
          finish = resolve;
        })
      );
      render(<CopyButton content="Original text">{children}</CopyButton>);
      const button = screen.getByRole("button", {
        name: children ?? "common.copy",
      });
      const width = button.querySelector("svg")?.getAttribute("width");
      act(() => button.focus());
      fireEvent.click(button);
      fireEvent.click(button);
      expect(mocks.writeTextToClipboard).toHaveBeenCalledOnce();
      expect(button).toHaveFocus();
      expect(button).toHaveAttribute("aria-busy", "true");
      expect(button).toHaveAttribute("aria-disabled", "true");
      expect(button.querySelector(".animate-spin")).toHaveAttribute("width", width);
      await act(async () => finish(false));
      expect(button).not.toHaveAttribute("aria-busy", "true");
      expect(button).not.toHaveAttribute("aria-disabled", "true");
      expect(button.querySelector(".lucide-copy")).not.toBeNull();
      await act(async () => fireEvent.click(button));
      expect(mocks.writeTextToClipboard).toHaveBeenCalledTimes(2);
      expect(button.querySelector(".lucide-check")).not.toBeNull();
    }
  );

  test("reports failed copying without successful feedback", async () => {
    mocks.writeTextToClipboard.mockResolvedValue(false);
    render(<CopyButton content="Original text" />);
    const button = screen.getByRole("button", { name: "common.copy" });

    await act(async () => fireEvent.click(button));

    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
      "Original text"
    );
    expect(mocks.notify).toHaveBeenCalledExactlyOnceWith({
      module: "bytebase",
      style: "CRITICAL",
      title: "common.copy-failed",
    });
    expect(button.querySelector(".lucide-check")).toBeNull();
    expect(button.querySelector(".lucide-copy")).not.toBeNull();
  });

  test("does nothing for empty content", async () => {
    render(<CopyButton content="" />);

    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: "common.copy" }))
    );

    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
    expect(mocks.notify).not.toHaveBeenCalled();
    expect(document.querySelector(".lucide-check")).toBeNull();
  });

  test("does not resolve content or copy when disabled", async () => {
    const content = vi.fn(() => "Original text");
    render(<CopyButton content={content} disabled />);

    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: "common.copy" }))
    );

    expect(content).not.toHaveBeenCalled();
    expect(mocks.writeTextToClipboard).not.toHaveBeenCalled();
    expect(mocks.notify).not.toHaveBeenCalled();
  });

  test("resets the confirmation timer after another successful copy", async () => {
    render(<CopyButton content="Original text">Copy file</CopyButton>);
    const button = screen.getByRole("button", { name: "Copy file" });
    await act(async () => fireEvent.click(button));
    act(() => vi.advanceTimersByTime(1000));
    await act(async () => fireEvent.click(button));

    expect(mocks.writeTextToClipboard).toHaveBeenCalledTimes(2);
    act(() => vi.advanceTimersByTime(1999));
    expect(button.querySelector(".lucide-check")).not.toBeNull();
    act(() => vi.advanceTimersByTime(1));
    expect(button.querySelector(".lucide-copy")).not.toBeNull();
  });

  test("clears its pending confirmation timer on unmount", async () => {
    const view = render(
      <CopyButton content="Original text">Copy file</CopyButton>
    );
    await act(async () =>
      fireEvent.click(screen.getByRole("button", { name: "Copy file" }))
    );
    expect(vi.getTimerCount()).toBe(1);

    view.unmount();

    expect(vi.getTimerCount()).toBe(0);
  });

  test.each([undefined, "Copy file"])(
    "does not submit its surrounding form with label %s",
    async (children) => {
      const submit = vi.fn();
      render(
        <form
          onSubmit={(event) => {
            event.preventDefault();
            submit();
          }}
        >
          <CopyButton content="Original text">{children}</CopyButton>
        </form>
      );
      const button = screen.getByRole("button", {
        name: children ?? "common.copy",
      });

      await act(async () => fireEvent.click(button));

      expect(button).toHaveAttribute("type", "button");
      expect(submit).not.toHaveBeenCalled();
      expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
        "Original text"
      );
    }
  );

  test("with text, it is named by the text and has no tooltip", async () => {
    render(
      <CopyButton content="Original text" appearance="solid">
        Copy file
      </CopyButton>
    );
    const button = screen.getByRole("button", { name: "Copy file" });

    await act(async () => {
      button.focus();
      vi.advanceTimersByTime(100);
    });
    expect(screen.queryByRole("tooltip")).not.toBeInTheDocument();

    await act(async () => fireEvent.click(button));
    expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith(
      "Original text"
    );
    expect(button.querySelector(".lucide-check")).not.toHaveClass("text-success");
  });
});
