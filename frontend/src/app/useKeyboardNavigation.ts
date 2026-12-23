import { useEffect } from "react";

export function useKeyboardNavigation() {
  useEffect(() => {
    // Text inputs match :focus-visible even on click. Typing after a click
    // should not switch the field to the keyboard navigation indicator.
    const root = document.documentElement;
    const onKeyDown = (event: KeyboardEvent) => {
      const editing =
        event.target instanceof Element &&
        event.target.matches("input, textarea");
      if (!editing || event.key === "Tab" || event.ctrlKey || event.metaKey) {
        root.toggleAttribute("data-keyboard-navigation", true);
      }
    };
    const onPointerDown = () =>
      root.removeAttribute("data-keyboard-navigation");
    document.addEventListener("keydown", onKeyDown, true);
    document.addEventListener("pointerdown", onPointerDown, true);
    return () => {
      document.removeEventListener("keydown", onKeyDown, true);
      document.removeEventListener("pointerdown", onPointerDown, true);
      root.removeAttribute("data-keyboard-navigation");
    };
  }, []);
}
