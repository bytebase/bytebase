import { create } from "@bufbuild/protobuf";
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { i18nReady } from "@/lib/i18n";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { LabelEditorSheet } from "./LabelEditorSheet";

afterEach(cleanup);

test("locks edits while updating and keeps the draft available for retry", async () => {
  await i18nReady;
  let fail!: (error: Error) => void;
  const apply = vi
    .fn()
    .mockReturnValueOnce(
      new Promise<void>((_, reject) => {
        fail = reject;
      })
    )
    .mockResolvedValueOnce(undefined);
  const close = vi.fn();
  const sheet = () => (
    <LabelEditorSheet
      open
      databases={[create(DatabaseSchema$, { labels: { team: "analytics" } })]}
      onApply={apply}
      onClose={close}
    />
  );
  const view = render(sheet());
  const button = (name: string) => screen.getByRole("button", { name });
  const key = await screen.findByPlaceholderText("Key");
  const value = screen.getByPlaceholderText("Value");
  expect(button("Add label")).toBeDisabled();
  fireEvent.change(key, { target: { value: "region" } });
  fireEvent.change(value, { target: { value: "west" } });
  fireEvent.click(button("Add label"));
  fireEvent.click(button("Remove label team"));
  const update = button("Update");
  fireEvent.click(update);
  fireEvent.click(update);
  expect(apply).toHaveBeenCalledExactlyOnceWith([{ region: "west" }]);
  expect(button("Updating")).toHaveAttribute("aria-busy", "true");
  for (const control of [
    key,
    value,
    update,
    button("Remove label region"),
    button("Cancel"),
    button("Close"),
  ]) {
    expect(control).toBeDisabled();
  }
  fireEvent.keyDown(document, { key: "Escape" });
  view.rerender(sheet());
  expect(button("Updating")).toBeDisabled();
  await act(async () => fail(new Error("Update failed")));
  expect(screen.getByRole("alert")).toBeVisible();
  expect(close).not.toHaveBeenCalled();
  expect(button("Remove label region")).toBeEnabled();
  fireEvent.click(button("Update"));
  await waitFor(() => expect(close).toHaveBeenCalledOnce());
  expect(apply).toHaveBeenLastCalledWith([{ region: "west" }]);
});
