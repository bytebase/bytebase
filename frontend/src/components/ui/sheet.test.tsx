import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, expect, test, vi } from "vitest";
import { Sheet, SheetBody, SheetContent, SheetFooter, SheetHeader, SheetTitle } from "./sheet";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

vi.mock("react-i18next", () => ({ useTranslation: () => ({ t: (key: string) => key }) }));

afterEach(() => {
  document.body.innerHTML = "";
});

test("keeps closed left navigation content mounted but hidden", async () => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  const render = async (open: boolean) => act(async () => {
    root.render(
      <Sheet open={open}>
        <SheetContent side="left" width="navigation" keepMounted>
          <SheetTitle>Navigation</SheetTitle>
          <input aria-label="Search" />
        </SheetContent>
      </Sheet>
    );
  });

  await render(false);
  const dialog = document.querySelector<HTMLElement>('[role="dialog"]');
  expect(dialog).not.toBeNull();
  expect(dialog?.hidden).toBe(true);
  expect(dialog?.className).toContain("left-0");
  expect(dialog?.className).not.toContain("right-0");
  expect(dialog?.className).toContain("w-76");
  const input = dialog?.querySelector("input");
  await render(true);
  expect(dialog?.hidden).toBe(false);
  expect(dialog?.querySelector("input")).toBe(input);
  await act(async () => root.unmount());
});

test("retains the default right sheet placement and width", async () => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  await act(async () => root.render(
    <Sheet open>
      <SheetContent>
        <SheetHeader><SheetTitle>Edit</SheetTitle></SheetHeader>
        <SheetBody>Form</SheetBody>
        <SheetFooter>Actions</SheetFooter>
      </SheetContent>
    </Sheet>
  ));
  const dialog = document.querySelector<HTMLElement>('[role="dialog"]');
  expect(dialog?.className).toContain("right-0");
  expect(dialog?.className).toContain("w-[44rem]");
  expect(dialog).toHaveClass("max-w-[100vw]", "h-dvh", "border-l");
  expect(dialog).not.toHaveClass("shadow-lg");
  expect(dialog?.firstElementChild).toHaveClass("shrink-0", "px-6", "py-4");
  expect(dialog?.children[1]).toHaveClass("min-h-0", "overflow-y-auto", "px-6", "py-4");
  expect(dialog?.lastElementChild).toHaveClass("shrink-0", "flex-wrap", "gap-2", "px-6", "py-4");
  await act(async () => root.unmount());
});

test("disables the shared close control while its owner is submitting", async () => {
  const container = document.createElement("div");
  document.body.appendChild(container);
  const root = createRoot(container);
  const onOpenChange = vi.fn();
  await act(async () => root.render(
    <Sheet open onOpenChange={onOpenChange}>
      <SheetContent>
        <SheetHeader closeDisabled><SheetTitle>Run tasks</SheetTitle></SheetHeader>
      </SheetContent>
    </Sheet>
  ));
  const close = document.querySelector<HTMLButtonElement>('[role="dialog"] button');
  expect(close).toBeDisabled();
  await act(async () => close?.click());
  expect(onOpenChange).not.toHaveBeenCalled();
  await act(async () => root.unmount());
});
