import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, test, vi } from "vitest";
import { CancelSubscriptionDialog } from "./CancelSubscriptionDialog";

vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

describe("CancelSubscriptionDialog", () => {
  test("uses an ordinary form dialog and keeps failed cancellation available", async () => {
    const onConfirm = vi.fn().mockRejectedValue(new Error("Unavailable"));
    const onOpenChange = vi.fn();
    render(<CancelSubscriptionDialog open onOpenChange={onOpenChange} onConfirm={onConfirm} />);
    expect(screen.queryByRole("alertdialog")).toBeNull();
    const confirm = screen.getByRole("button", { name: "subscription.purchase.cancel-dialog.confirm" });
    expect(confirm.parentElement).toHaveClass("mt-6");
    fireEvent.click(screen.getByRole("radio", { name: "subscription.purchase.cancel-dialog.reason.unused" }));
    await act(async () => fireEvent.click(confirm));
    expect(onConfirm).toHaveBeenCalledWith("unused", "");
    expect(onOpenChange).not.toHaveBeenCalled();
    const alert = screen.getByRole("alert");
    expect(alert).toBeVisible();
    expect(alert).toHaveTextContent("common.failed");
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    expect(confirm.parentElement).toHaveClass("mt-4");
  });

  test("submits once and waits for cancellation before closing", async () => {
    let resolve!: () => void;
    const onConfirm = vi.fn(() => new Promise<void>((finish) => { resolve = finish; }));
    const onOpenChange = vi.fn();
    render(<CancelSubscriptionDialog open onOpenChange={onOpenChange} onConfirm={onConfirm} />);
    fireEvent.click(screen.getByRole("radio", { name: "subscription.purchase.cancel-dialog.reason.unused" }));
    const confirm = screen.getByRole("button", { name: "subscription.purchase.cancel-dialog.confirm" });
    act(() => { confirm.click(); confirm.click(); });
    expect(onConfirm).toHaveBeenCalledTimes(1);
    expect(onOpenChange).not.toHaveBeenCalled();
    expect(confirm).toBeDisabled();
    await act(async () => resolve());
    expect(onOpenChange).toHaveBeenCalledWith(false);
  });
});
