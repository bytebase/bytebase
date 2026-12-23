import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { TwoFactorSecretModal } from "./TwoFactorSecretModal";

const mocks = vi.hoisted(() => ({
  writeTextToClipboard: vi.fn(),
  pushNotification: vi.fn(),
}));

vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));
vi.mock("@/lib/clipboard", () => ({
  writeTextToClipboard: mocks.writeTextToClipboard,
}));
vi.mock("@/stores", () => ({ pushNotification: mocks.pushNotification }));

beforeEach(() => {
  vi.clearAllMocks();
});
afterEach(cleanup);

test.each([true, false])("preserves secret copy and close behavior for outcome %s", async (copied) => {
  mocks.writeTextToClipboard.mockResolvedValue(copied);
  const onClose = vi.fn();
  render(<TwoFactorSecretModal secret="example-secret" open onClose={onClose} />);
  const copy = screen.getByRole("button", { name: "common.copy-secret" });
  expect(copy).toHaveClass("h-9", "bg-primary", "text-primary-text");
  expect(copy).not.toHaveClass("border-control-border");
  expect(copy.querySelector("svg")).toHaveAttribute("width", "16");
  expect(screen.getByRole("button", { name: "common.close" })).toHaveClass("h-9", "border-control-border");

  await act(async () => fireEvent.click(copy));

  expect(mocks.writeTextToClipboard).toHaveBeenCalledExactlyOnceWith("example-secret");
  expect(onClose).toHaveBeenCalledOnce();
  if (copied) {
    expect(mocks.pushNotification).toHaveBeenCalledExactlyOnceWith({
      module: "bytebase",
      style: "INFO",
      title: "two-factor.your-two-factor-secret.copy-succeed",
    });
  } else {
    expect(mocks.pushNotification).not.toHaveBeenCalled();
  }
});
