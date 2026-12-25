import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { EllipsisText } from "./ellipsis-text";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

test("only clipped standalone values gain keyboard focus and resizing closes the hint", async () => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(60);
  const width = vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(120);
  const {rerender}=render(<EllipsisText text="full description" />);
  const label=screen.getByText("full description");
  expect(label).toHaveAttribute("tabindex","0");
  fireEvent.focus(label);
  expect(await screen.findByRole("tooltip")).toHaveTextContent("full description");
  width.mockReturnValue(60);
  rerender(<EllipsisText text="short" />);
  expect(screen.getByText("short")).not.toHaveAttribute("tabindex");
  await waitFor(()=>expect(screen.queryByRole("tooltip")).toBeNull());
});

test("a clipped label inside a link does not add a second tab stop", () => {
  vi.spyOn(Element.prototype, "clientWidth", "get").mockReturnValue(60);
  vi.spyOn(Element.prototype, "scrollWidth", "get").mockReturnValue(120);
  render(<a href="/projects"><EllipsisText text="project name" /></a>);
  expect(screen.getByText("project name")).not.toHaveAttribute("tabindex");
});
