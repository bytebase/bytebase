// @vitest-environment node
import { create } from "@bufbuild/protobuf";
import { describe, expect, test } from "vitest";
import { TagValueSchema } from "@/types/proto-es/v1/database_catalog_service_pb";
import { SettingSchema } from "@/types/proto-es/v1/setting_service_pb";
import {
  catalogTagSettingOf,
  getEffectiveLevel,
  getLevelLabel,
  getLevelTag,
  getSemanticTypeTag,
  getStringTag,
  isBuiltinSemanticTypeId,
  isValidCustomTagKey,
  LEVEL_TAG_KEY,
  SEMANTIC_TYPE_TAG_KEY,
  withLevelTag,
  withSemanticTypeTag,
  withStringTag,
} from "./catalogTags";

const level = (value: number) => ({
  [LEVEL_TAG_KEY]: create(TagValueSchema, {
    value: { case: "intValue", value },
  }),
});

describe("catalog tags", () => {
  test("reads tags by kind and ignores a value of the other kind", () => {
    const tags = {
      ...level(2),
      [SEMANTIC_TYPE_TAG_KEY]: create(TagValueSchema, {
        value: { case: "stringValue", value: "bb.email" },
      }),
    };
    expect(getLevelTag(tags)).toBe(2);
    expect(getSemanticTypeTag(tags)).toBe("bb.email");
    expect(getStringTag(tags, LEVEL_TAG_KEY)).toBe("");
    expect(getLevelTag(undefined)).toBe(0);
  });

  test("sets and clears tags without mutating the input", () => {
    const original = level(1);
    const raised = withLevelTag(original, 3);
    expect(getLevelTag(raised)).toBe(3);
    expect(getLevelTag(original)).toBe(1);
    expect(withLevelTag(raised, 0)).toEqual({});

    const typed = withSemanticTypeTag(undefined, "bb.phone");
    expect(getSemanticTypeTag(typed)).toBe("bb.phone");
    expect(withSemanticTypeTag(typed, "")).toEqual({});
    expect(
      getStringTag(
        withStringTag({}, "classification", "Contact"),
        "classification"
      )
    ).toBe("Contact");
  });

  test("takes the highest level across the hierarchy", () => {
    expect(getEffectiveLevel(level(1), undefined, level(3), {})).toBe(3);
    expect(getEffectiveLevel(undefined, {})).toBe(0);
  });

  test("validates reserved keys and IDs", () => {
    expect(isBuiltinSemanticTypeId("bb.email")).toBe(true);
    expect(isBuiltinSemanticTypeId("email")).toBe(false);
    expect(isValidCustomTagKey("classification")).toBe(true);
    expect(isValidCustomTagKey("cost-center")).toBe(true);
    for (const key of ["", "bb", "bb.level", "a.b"]) {
      expect(isValidCustomTagKey(key)).toBe(false);
    }
  });

  test("labels a level with its title when one exists", () => {
    const levels = [{ level: 2, title: "Internal" }] as Parameters<
      typeof getLevelLabel
    >[0];
    expect(getLevelLabel(levels, 2)).toBe("2 (Internal)");
    expect(getLevelLabel(levels, 5)).toBe("5");
  });

  test("reads the catalog tag setting and defaults to empty", () => {
    const setting = create(SettingSchema, {
      name: "settings/CATALOG_TAGS",
      value: {
        value: { case: "catalogTags", value: { levels: [{ level: 1 }] } },
      },
    });
    expect(catalogTagSettingOf(setting).levels).toHaveLength(1);
    expect(catalogTagSettingOf(undefined).semanticTypes).toEqual([]);
  });
});
