import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { CatalogTagSettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import {
  appendLevel,
  draftFromSetting,
  isLevelsValid,
  removeLastLevel,
  settingFromDraft,
  validateCustomTag,
  validateSemanticType,
  withPendingValue,
} from "./catalogTagsDraft";

const setting = create(CatalogTagSettingSchema, {
  semanticTypes: [
    { id: "bb.email", title: "Email" },
    { id: "employee_id", title: "Employee ID", icon: "🪪" },
  ],
  levels: [
    { level: 2, title: "Internal" },
    { level: 1, title: "Public" },
  ],
  customTags: [
    { key: "classification", title: "Class", allowedValues: ["Contact"] },
  ],
});

describe("draftFromSetting", () => {
  test("keeps only custom semantic types and orders levels", () => {
    const draft = draftFromSetting(setting);
    expect(draft.semanticTypes.map(({ id }) => id)).toEqual(["employee_id"]);
    expect(draft.levels).toEqual([
      { level: 1, title: "Public" },
      { level: 2, title: "Internal" },
    ]);
    expect(draft.customTags[0].allowedValues).toEqual(["Contact"]);
  });
});

describe("settingFromDraft", () => {
  test("renumbers levels from 1 and trims text", () => {
    const value = settingFromDraft({
      semanticTypes: [
        { id: " ssn_ext ", title: " SSN ", description: "", icon: "" },
      ],
      levels: [
        { level: 3, title: " Low " },
        { level: 7, title: "High" },
      ],
      customTags: [{ key: "domain", title: "", allowedValues: ["HR"] }],
    });
    expect(value.semanticTypes[0]).toMatchObject({
      id: "ssn_ext",
      title: "SSN",
    });
    expect(value.levels.map(({ level, title }) => [level, title])).toEqual([
      [1, "Low"],
      [2, "High"],
    ]);
    expect(value.customTags[0]).toMatchObject({
      key: "domain",
      allowedValues: ["HR"],
    });
  });
});

describe("levels", () => {
  test("appends the next level and removes only the last", () => {
    const levels = appendLevel([{ level: 1, title: "Public" }], "Level 2");
    expect(levels).toEqual([
      { level: 1, title: "Public" },
      { level: 2, title: "Level 2" },
    ]);
    expect(removeLastLevel(levels)).toEqual([{ level: 1, title: "Public" }]);
  });

  test("requires every level to have a title", () => {
    expect(isLevelsValid([{ level: 1, title: " " }])).toBe(false);
    expect(isLevelsValid([{ level: 1, title: "Public" }])).toBe(true);
  });
});

describe("validateSemanticType", () => {
  const semanticType = (id: string, title = "Title") => ({
    id,
    title,
    description: "",
    icon: "",
  });

  test.each([
    ["", "settings.catalog-tags.error.id-required"],
    ["bb.custom", "settings.catalog-tags.error.id-reserved"],
    ["bb.email", "settings.catalog-tags.error.id-reserved"],
    ["employee_id", "settings.catalog-tags.error.id-duplicate"],
  ])("rejects ID %j", (id, error) => {
    expect(
      validateSemanticType(semanticType(id), ["bb.email", "employee_id"]).id
    ).toBe(error);
  });

  test("requires a title", () => {
    expect(validateSemanticType(semanticType("ssn_ext", " "), [])).toEqual({
      title: "settings.sensitive-data.semantic-types.error.title-required",
    });
  });

  test("accepts a new custom type", () => {
    expect(validateSemanticType(semanticType("ssn_ext"), ["bb.email"])).toEqual(
      {}
    );
  });
});

describe("validateCustomTag", () => {
  test.each([
    ["", "settings.catalog-tags.error.key-required"],
    ["bb", "settings.catalog-tags.error.key-invalid"],
    ["cost.center", "settings.catalog-tags.error.key-invalid"],
    ["classification", "settings.catalog-tags.error.key-duplicate"],
  ])("rejects key %j", (key, error) => {
    expect(
      validateCustomTag({ key, title: "", allowedValues: ["a"] }, [
        "classification",
      ]).key
    ).toBe(error);
  });

  test("requires at least one allowed value", () => {
    expect(
      validateCustomTag({ key: "domain", title: "", allowedValues: [] }, [])
    ).toEqual({ allowedValues: "settings.catalog-tags.error.values-required" });
  });
});

describe("withPendingValue", () => {
  test("adds trimmed pending text once", () => {
    expect(withPendingValue(["HR"], " Finance ")).toEqual(["HR", "Finance"]);
    expect(withPendingValue(["HR"], "HR")).toEqual(["HR"]);
    expect(withPendingValue(["HR"], "  ")).toEqual(["HR"]);
  });
});
