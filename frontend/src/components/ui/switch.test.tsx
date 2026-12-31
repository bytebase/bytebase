import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { Switch } from "./switch";

test("a visible setting label names and toggles the switch exactly once", () => {
  const change = vi.fn();
  render(<Switch label="Allow downloads" checked={false} onCheckedChange={change} />);
  const control = screen.getByRole("switch", { name: "Allow downloads" });
  const label = screen.getByText("Allow downloads");
  expect(control.compareDocumentPosition(label) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  fireEvent.click(label);
  expect(change).toHaveBeenCalledTimes(1);
  expect(change.mock.calls[0][0]).toBe(true);
});

test("a locked setting cannot be toggled from its label", () => {
  const change = vi.fn();
  render(<Switch label="Allow downloads" disabled checked onCheckedChange={change} />);
  fireEvent.click(screen.getByText("Allow downloads"));
  expect(screen.getByRole("switch", { name: "Allow downloads" })).toBeChecked();
  expect(change).not.toHaveBeenCalled();
});

test("keeps the off track and keyboard focus distinct in themed toolbars", () => {
  const change = vi.fn();
  const { rerender } = render(
    <Switch aria-label="Vertical display" checked={false} onCheckedChange={change} />
  );
  const control = screen.getByRole("switch", { name: "Vertical display" });
  expect(control).toHaveClass(
    "shrink-0",
    "bg-control-border",
    "not-data-[checked]:inset-ring-control-outline",
    "data-[checked]:bg-choice",
    "focus-visible:ring-indicator"
  );
  control.focus();
  expect(change).not.toHaveBeenCalled();
  fireEvent.click(control);
  expect(change.mock.calls[0][0]).toBe(true);
  rerender(
    <Switch aria-label="Vertical display" checked disabled onCheckedChange={change} />
  );
  expect(control).toBeChecked();
  fireEvent.click(control);
  expect(change).toHaveBeenCalledTimes(1);
});

test("uses disabled state selectors for a locked checked switch", () => {
  render(
    <Switch
      checked
      disabled
      aria-label="Sync all databases"
      onCheckedChange={() => undefined}
    />
  );

  const control = screen.getByRole("switch", { name: "Sync all databases" });
  expect(control).toHaveAttribute("data-disabled");
  expect(control).toHaveClass("data-disabled:cursor-not-allowed");
  expect(control).toHaveClass("data-disabled:data-[checked]:bg-choice/50");
});
