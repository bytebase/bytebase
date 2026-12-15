import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { create } from "@bufbuild/protobuf";
import type { ReactNode } from "react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/components/database", () => ({
  DatabaseTableView: () => null,
}));
vi.mock("@/components/ProjectSelect", () => ({
  ProjectSelect: ({ value }: { value: string }) => (
    <div data-testid="project-select" data-value={value} />
  ),
}));
vi.mock("@/components/ui/radio-group", () => ({
  RadioGroup: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  RadioGroupItem: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock("@/components/ui/sheet", () => ({
  Sheet: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetContent: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetHeader: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetTitle: ({ children }: { children: ReactNode }) => <div>{children}</div>,
  SheetBody: ({ children }: { children: ReactNode }) => <div data-testid="transfer-body">{children}</div>,
  SheetFooter: ({ children }: { children: ReactNode }) => <div>{children}</div>,
}));
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (state: { serverInfo: { defaultProject: string } }) => unknown) =>
    selector({ serverInfo: { defaultProject: "projects/default" } }),
}));

import { TransferProjectSheet } from "./TransferProjectSheet";

afterEach(cleanup);

describe("TransferProjectSheet", () => {
  test("prefills the destination supplied by Project Home", () => {
    render(
      <TransferProjectSheet
        open
        databases={[]}
        initialProjectName="projects/orders"
        onClose={() => {}}
        onTransfer={vi.fn()}
      />
    );

    expect(screen.getByTestId("project-select").getAttribute("data-value"))
      .toBe("projects/orders");
  });

  test("submits the reviewed snapshot rather than a changed live selection", async () => {
    const first = create(DatabaseSchema$, { name: "instances/test/databases/first", project: "projects/source" });
    const second = create(DatabaseSchema$, { name: "instances/test/databases/second", project: "projects/source" });
    const onTransfer = vi.fn().mockResolvedValue(undefined);
    const props = { open: true, initialProjectName: "projects/destination", onClose: vi.fn(), onTransfer };
    const view = render(<TransferProjectSheet {...props} databases={[first]} />);
    view.rerender(<TransferProjectSheet {...props} databases={[second]} />);
    fireEvent.click(screen.getByRole("button", { name: "common.transfer" }));
    await waitFor(() => expect(onTransfer).toHaveBeenCalledWith("projects/destination", [first]));
  });

  test("submits once and disables cancel while the transfer is pending", async () => {
    let finish!: () => void;
    const onTransfer = vi.fn(() => new Promise<void>((resolve) => { finish = resolve; }));
    const onClose = vi.fn();
    render(<TransferProjectSheet open databases={[]} initialProjectName="projects/destination" onClose={onClose} onTransfer={onTransfer} />);
    const transfer = screen.getByRole("button", { name: "common.transfer" });
    act(() => { transfer.click(); transfer.click(); });
    expect(onTransfer).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: "common.cancel" })).toBeDisabled();
    expect(onClose).not.toHaveBeenCalled();
    await act(async () => finish());
    expect(onClose).toHaveBeenCalledOnce();
  });

  test("keeps failed transfer review available without reporting success", async () => {
    const onClose = vi.fn();
    const onTransfer = vi.fn().mockRejectedValueOnce(new Error("Transfer unavailable"));
    render(<TransferProjectSheet open databases={[]} initialProjectName="projects/destination" onClose={onClose} onTransfer={onTransfer} />);
    fireEvent.click(screen.getByRole("button", { name: "common.transfer" }));
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Transfer unavailable");
    expect(screen.getByTestId("transfer-body")).toContainElement(alert);
    expect(alert).toHaveClass("border-error/40", "bg-error/10");
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole("button", { name: "common.transfer" })).toBeEnabled();
  });
});
