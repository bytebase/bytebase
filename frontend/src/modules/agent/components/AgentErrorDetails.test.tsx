import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import { AgentErrorDetails } from "./AgentErrorDetails";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

afterEach(cleanup);

test("preserves standalone diagnostic disclosure", () => {
  render(<AgentErrorDetails error="Connection failed" />);
  const details = screen.getByRole("button", { name: "error-page.error-details" });
  expect(details).toHaveClass("h-auto", "min-h-7", "px-2", "py-1", "gap-1.5", "text-xs", "leading-4", "text-control", "whitespace-normal", "wrap-anywhere");
  expect(details).not.toHaveClass("underline", "h-6", "gap-x-1");
  expect(details.firstElementChild).toHaveClass("lucide-chevron-right", "group-aria-expanded:rotate-90");
  expect(details.firstElementChild).toHaveAttribute("width", "14");
  expect(details.firstElementChild).toHaveAttribute("height", "14");
  expect(details.firstElementChild).toHaveAttribute("aria-hidden", "true");
  expect(details.lastElementChild).toHaveTextContent("error-page.error-details");
  fireEvent.click(details);
  expect(screen.getByText("Connection failed")).toBeVisible();
  fireEvent.click(details);
  expect(screen.queryByText("Connection failed")).toBeNull();
});

test("renders nothing without diagnostics", () => {
  const { container } = render(<AgentErrorDetails />);
  expect(container).toBeEmptyDOMElement();
});

test("wraps long diagnostics without a separate scroll area", () => {
  const error = `Request ${"abcdef0123456789".repeat(20)}\n${"Connection failed\n".repeat(20)}`;
  const { container } = render(<AgentErrorDetails error={error} />);
  fireEvent.click(screen.getByRole("button", { name: "error-page.error-details" }));
  const details = container.querySelector("pre")!;
  expect(details.textContent).toBe(error);
  expect(details).toHaveClass("whitespace-pre-wrap", "wrap-anywhere");
  expect(details.className).not.toMatch(/max-h-|overflow-/);
});
