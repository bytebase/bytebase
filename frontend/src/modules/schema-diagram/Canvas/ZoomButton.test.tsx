import * as stylex from "@stylexjs/stylex";
import { fireEvent, render, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { iconButtonSizeStyle } from "@/components/ui/styles.stylex";
import { ZoomButton } from "./ZoomButton";

vi.mock("../common/context", () => ({
  useSchemaDiagramContext: () => ({ zoom: 1 }),
}));
vi.mock("react-i18next", () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}));

test("uses square xs controls around the zoom level and respects both limits", () => {
  const actions = { onZoomIn: vi.fn(), onZoomOut: vi.fn() };
  const view = render(<ZoomButton min={0.5} max={2} {...actions} />);
  const minus = screen.getByRole("button", { name: /zoom-out$/ });
  const plus = screen.getByRole("button", { name: /zoom-in$/ });
  for (const button of [minus, plus]) {
    for (const token of stylex.props(iconButtonSizeStyle("xs")).className!.split(" ")) {
      expect(button.classList.contains(token)).toBe(true);
    }
    expect(button.classList.contains("px-2")).toBe(false);
    fireEvent.click(button);
  }
  expect(actions.onZoomIn).toHaveBeenCalledOnce();
  expect(actions.onZoomOut).toHaveBeenCalledOnce();
  view.rerender(<ZoomButton min={1} max={1} {...actions} />);
  expect(minus.hasAttribute("disabled")).toBe(true);
  expect(plus.hasAttribute("disabled")).toBe(true);
});
