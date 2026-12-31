import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { HelpPopover } from "./help-popover";

afterEach(cleanup);

test("toggles help on repeated activation without submitting the form", async () => {
  render(
    <form>
      <HelpPopover label="Account help" content="Select a workspace member." />
    </form>
  );
  const button = screen.getByRole("button", { name: "Account help" });
  expect(button).toHaveAttribute("type", "button");
  fireEvent.click(button);
  const dialog = await screen.findByRole("dialog", { name: "Account help" });
  expect(dialog).toHaveAccessibleDescription("Select a workspace member.");
  expect(button).toHaveAttribute("aria-expanded", "true");
  fireEvent.click(button);
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  expect(button).toHaveAttribute("aria-expanded", "false");
});

test("keeps help open while focus enters it and returns focus on Escape", async () => {
  render(
    <HelpPopover label="Account help" content={<a href="#details">Details</a>} />
  );
  const button = screen.getByRole("button");
  button.focus();
  fireEvent.click(button);
  const link = await screen.findByRole("link");
  link.focus();
  expect(screen.getByRole("dialog")).toBeVisible();
  fireEvent.keyDown(link, { key: "Escape" });
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  await waitFor(() => expect(button).toHaveFocus());
});

test("omits the trigger when there is no explanation", () => {
  render(<HelpPopover label="Account help" content="" />);
  expect(screen.queryByRole("button")).toBeNull();
});
