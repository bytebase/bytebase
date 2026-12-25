import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test } from "vitest";
import { HelpTooltip } from "./help-tooltip";

afterEach(cleanup);

test("associates a focused help control with the explanation, then dismisses only the hint", async () => {
  render(<HelpTooltip label="Account help" content="Select a workspace member." />);
  const button = screen.getByRole("button", {name: "Account help"});
  fireEvent.focus(button);
  const hint = await screen.findByRole("tooltip");
  expect(hint).toHaveTextContent("Select a workspace member.");
  expect(button).toHaveAccessibleDescription("Select a workspace member.");
  fireEvent.keyDown(button, {key: "Escape"});
  await waitFor(() => expect(screen.queryByRole("tooltip")).toBeNull());
  expect(button).not.toHaveAttribute("aria-describedby");
});

test("activation reveals help without submitting the form", async () => {
  const {rerender}=render(<HelpTooltip label="Account help" content="Select a workspace member."/>);
  const button=screen.getByRole("button");
  expect(button).toHaveAttribute("type","button");
  fireEvent.click(button);
  expect(await screen.findByRole("tooltip")).toHaveTextContent("Select a workspace member.");
  rerender(<HelpTooltip label="Account help" content=""/>);
  expect(screen.queryByRole("button")).toBeNull();
  expect(screen.queryByRole("tooltip")).toBeNull();
});
