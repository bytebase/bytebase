import { describe, expect, test } from "vitest";
import { loadedSelection } from "./loadedSelection";

describe("loaded selection", () => {
  const rows = [{ name: "one" }, { name: "two" }];

  test("select all is a snapshot, not a subscription to future pages", () => {
    const selected = loadedSelection(rows, new Set()).toggle();
    expect(loadedSelection(rows, selected).checked).toBe(true);
    const appended = loadedSelection([...rows, { name: "three" }], selected);
    expect(appended).toMatchObject({
      loadedCount: 3,
      selectedCount: 2,
      checked: "indeterminate",
    });
    expect(selected.has("three")).toBe(false);
  });

  test("hidden rows do not check the header or change a list's retention policy", () => {
    const hidden = new Set(["other", "elsewhere"]);
    const selection = loadedSelection(rows, hidden);
    expect(selection.checked).toBe(false);
    expect(selection.toggle()).toEqual(new Set(["one", "two"]));
    const options = { outside: "preserve", loadedCount: 3 } as const;
    const selectionWithHidden = loadedSelection(rows, hidden, options);
    expect(selectionWithHidden).toMatchObject({
      eligibleCount: 2,
      loadedCount: 3,
    });
    const all = selectionWithHidden.toggle();
    expect(loadedSelection(rows, all, options).toggle()).toEqual(hidden);
    expect(loadedSelection([], hidden)).toMatchObject({
      disabled: true,
      checked: false,
    });
    expect(loadedSelection([], hidden).toggle()).toEqual(hidden);
  });
});
