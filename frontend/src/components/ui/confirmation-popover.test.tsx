import { Code, ConnectError } from "@connectrpc/connect";
import { act, type ComponentProps, useRef, useState } from "react";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { Button } from "./button";
import { ConfirmationPopover } from "./confirmation-popover";
import { LAYER_ROOT_ID } from "./layer";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({
    t: (key: string) => ({ "common.cancel": "Cancel", "common.failed": "Failed" })[key] ?? key,
  }),
}));

afterEach(() => {
  cleanup();
  document.body.innerHTML = "";
});

function Confirmation({
  onConfirm,
  layer,
  failureTitle,
}: {
  onConfirm: ComponentProps<typeof ConfirmationPopover>["onConfirm"];
  layer?: "overlay" | "agent";
  failureTitle?: string;
}) {
  const [open, setOpen] = useState(false);
  return (
    <ConfirmationPopover
      open={open}
      onOpenChange={setOpen}
      title="Delete rule?"
      description="Remove this rule from the policy."
      confirmLabel="Delete rule"
      failureTitle={failureTitle}
      trigger={<Button>Review deletion</Button>}
      onConfirm={onConfirm}
      layer={layer}
    />
  );
}

describe("ConfirmationPopover", () => {
  test("opens contextual review and cancels without mutating", async () => {
    const onConfirm = vi.fn();
    render(<Confirmation onConfirm={onConfirm} />);
    const trigger = screen.getByRole("button", { name: "Review deletion" });
    fireEvent.click(trigger);
    const dialog = await screen.findByRole("dialog", { name: "Delete rule?" });
    expect(dialog).toHaveAccessibleDescription("Remove this rule from the policy.");
    expect(dialog.closest("[data-bb-layer-family]")?.id).toBe(LAYER_ROOT_ID.overlay);
    expect(onConfirm).not.toHaveBeenCalled();
    await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus());
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(onConfirm).not.toHaveBeenCalled();
    await waitFor(() => expect(trigger).toHaveFocus());
  });

  test("an outside click keeps the intended focus without submitting", async () => {
    const onConfirm = vi.fn();
    render(<><Confirmation onConfirm={onConfirm} /><button type="button">Other</button></>);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    await waitFor(() => expect(screen.getByRole("button", { name: "Cancel" })).toHaveFocus());
    const other = screen.getByRole("button", { name: "Other" });
    fireEvent.pointerDown(other, { pointerType: "mouse" });
    fireEvent.mouseDown(other);
    act(() => other.focus());
    fireEvent.pointerUp(other, { pointerType: "mouse" });
    fireEvent.mouseUp(other);
    fireEvent.click(other);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(other).toHaveFocus();
    expect(onConfirm).not.toHaveBeenCalled();
  });

  test("submits once, locks pending dismissal, and closes only after success", async () => {
    let finish!: () => void;
    const onConfirm = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    render(<Confirmation onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    const dialog = await screen.findByRole("dialog");
    const confirm = screen.getByRole("button", { name: "Delete rule" });
    fireEvent.click(confirm);
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(dialog).toHaveAttribute("aria-busy", "true");
    expect(confirm).toBeDisabled();
    expect(screen.getByRole("button", { name: "Cancel" })).toBeDisabled();
    fireEvent.keyDown(dialog, { key: "Escape" });
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    await act(async () => finish());
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  test.each(["reject", "false"])("retains a %s failure without replay and permits explicit retry", async (mode) => {
    const onConfirm = vi.fn<() => Promise<void | boolean>>();
    if (mode === "reject") onConfirm.mockRejectedValueOnce(new Error("private details"));
    else onConfirm.mockResolvedValueOnce(false);
    onConfirm.mockResolvedValueOnce(undefined);
    render(<Confirmation onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    fireEvent.click(await screen.findByRole("button", { name: "Delete rule" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Failed");
    expect(screen.getByRole("alert")).toHaveClass("border-error/40", "bg-error/10", "text-sm");
    expect(screen.queryByText("private details")).toBeNull();
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Delete rule" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(onConfirm).toHaveBeenCalledTimes(2);
  });

  test("opted-in failures show the operation and backend detail only for the failed attempt", async () => {
    const onConfirm = vi.fn()
      .mockRejectedValueOnce(new ConnectError("Rule in use", Code.FailedPrecondition))
      .mockRejectedValueOnce(new Error(""));
    render(<Confirmation onConfirm={onConfirm} failureTitle="Could not delete rule" />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    const button = await screen.findByRole("button", { name: "Delete rule" });
    fireEvent.click(button);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Could not delete rule");
    expect(alert).toHaveTextContent("Rule in use");
    expect(alert).not.toHaveTextContent("failed_precondition");
    await act(async () => button.click());
    expect(screen.getByRole("alert")).toHaveTextContent("Could not delete rule");
    expect(screen.queryByText("Rule in use")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    await screen.findByRole("dialog");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  test("keeps caller-managed recovery open without a generic failure", async () => {
    const onConfirm = vi.fn(async () => "keep-open" as const);
    render(<Confirmation onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    const confirm = await screen.findByRole("button", { name: "Delete rule" });
    await act(async () => confirm.click());
    expect(screen.getByRole("dialog")).toHaveAttribute("aria-busy", "false");
    expect(screen.queryByRole("alert")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  test.each([false, "keep-open"] as const)("notification dismissal preserves recovery for %s, ordinary outside clicks do not", async (result) => {
    const onConfirm = vi.fn(async () => result);
    render(
      <>
        <Confirmation onConfirm={onConfirm} />
        <button type="button" data-slot="toast-close"><span>Dismiss error</span></button>
        <button type="button">Outside</button>
      </>
    );
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    const confirm = await screen.findByRole("button", { name: "Delete rule" });
    await act(async () => confirm.click());
    const clickOutside = (target: HTMLElement) => {
      fireEvent.pointerDown(target, { pointerType: "mouse" });
      fireEvent.mouseDown(target);
      fireEvent.click(target);
    };
    clickOutside(screen.getByText("Dismiss error"));
    expect(screen.getByRole("dialog")).toBeInTheDocument();
    clickOutside(screen.getByText("Outside"));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  test("allows Escape cancellation before submission", async () => {
    const onConfirm = vi.fn();
    render(<Confirmation onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    fireEvent.keyDown(await screen.findByRole("dialog"), { key: "Escape" });
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    expect(onConfirm).not.toHaveBeenCalled();
  });

  test("uses the owning Agent layer", async () => {
    render(<Confirmation onConfirm={vi.fn()} layer="agent" />);
    fireEvent.click(screen.getByRole("button", { name: "Review deletion" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog.closest("[data-bb-layer-family]")?.id).toBe(LAYER_ROOT_ID.agent);
  });

  test("returns focus to a persistent external anchor", async () => {
    function ExternalAnchor() {
      const anchor = useRef<HTMLButtonElement>(null);
      const [open, setOpen] = useState(false);
      return (
        <>
          <Button ref={anchor} onClick={() => setOpen(true)}>More</Button>
          <ConfirmationPopover open={open} onOpenChange={setOpen} anchor={anchor}
            title="Delete rule?" confirmLabel="Delete rule" onConfirm={vi.fn()} />
        </>
      );
    }
    render(<ExternalAnchor />);
    const anchor = screen.getByRole("button", { name: "More" });
    fireEvent.click(anchor);
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(anchor).toHaveFocus());
  });

  test("remembers an external anchor when closing clears the target state", async () => {
    function TransientTarget() {
      const [anchor, setAnchor] = useState<HTMLElement | null>(null);
      return <>
        <Button onClick={(event) => setAnchor(event.currentTarget)}>Delete target</Button>
        <ConfirmationPopover open={anchor !== null} onOpenChange={(open) => { if (!open) setAnchor(null); }}
          anchor={anchor} title="Delete rule?" confirmLabel="Delete rule" onConfirm={vi.fn()} />
      </>;
    }
    render(<TransientTarget />);
    const anchor = screen.getByRole("button", { name: "Delete target" });
    fireEvent.click(anchor);
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    await waitFor(() => expect(anchor).toHaveFocus());
  });
});
