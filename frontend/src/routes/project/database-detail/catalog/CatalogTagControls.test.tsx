import { create } from "@bufbuild/protobuf";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import {
  type CatalogTags,
  getLevelTag,
  getStringTag,
  withLevelTag,
  withSemanticTypeTag,
  withStringTag,
} from "@/lib/sensitive-data/catalogTags";
import {
  CatalogTagSetting_CustomTagSchema,
  CatalogTagSetting_LevelSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  type CatalogTagsUpdate,
  CustomTagSelect,
  LevelTagSelect,
} from "./CatalogTagControls";

vi.mock("react-i18next", () => ({
  initReactI18next: { type: "3rdParty", init: () => {} },
  useTranslation: () => ({ t: (key: string) => key }),
}));

vi.mock("@/hooks/useCatalogTags", () => ({
  useCatalogTags: () => ({
    levels: [
      create(CatalogTagSetting_LevelSchema, { level: 1, title: "Public" }),
      create(CatalogTagSetting_LevelSchema, { level: 3, title: "Secret" }),
    ],
  }),
}));

const classification = create(CatalogTagSetting_CustomTagSchema, {
  key: "classification",
  title: "Classification",
  allowedValues: ["Contact", "Health"],
});

afterEach(cleanup);

async function selectOption(label: string, name: string) {
  fireEvent.click(screen.getByLabelText(label));
  const option = await screen.findByRole("option", { name });
  fireEvent.pointerDown(option, { pointerType: "mouse" });
  fireEvent.click(option);
}

test("back-to-back level and custom tag edits from one render both land", async () => {
  // Both controls render the same tags; neither save has refreshed them.
  const rendered = withSemanticTypeTag({}, "bb.email");
  const updates: CatalogTagsUpdate[] = [];
  const onChange = (update: CatalogTagsUpdate) => {
    updates.push(update);
  };
  render(
    <>
      <LevelTagSelect tags={rendered} onChange={onChange} />
      <CustomTagSelect
        tag={classification}
        tags={rendered}
        onChange={onChange}
      />
    </>
  );

  await selectOption("database.catalog-tags.level", "3 (Secret)");
  await selectOption("Classification", "Health");

  // The store applies each update to what the previous one saved.
  const stored = updates.reduce<CatalogTags>(
    (tags, update) => update(tags),
    rendered
  );
  expect(getLevelTag(stored)).toBe(3);
  expect(getStringTag(stored, "classification")).toBe("Health");
});

test("clearing a tag keeps the others", async () => {
  const onChange = vi.fn<(update: CatalogTagsUpdate) => void>();
  const tags = withStringTag(withLevelTag({}, 1), "classification", "Contact");
  render(<LevelTagSelect tags={tags} onChange={onChange} />);

  await selectOption("database.catalog-tags.level", "database.catalog-tags.none");

  const next = onChange.mock.calls[0][0](tags);
  expect(getLevelTag(next)).toBe(0);
  expect(getStringTag(next, "classification")).toBe("Contact");
});

test("forwards the id and size to the select trigger", () => {
  render(
    <>
      <label htmlFor="level-field">Level field</label>
      <LevelTagSelect id="level-field" size="md" tags={{}} onChange={vi.fn()} />
    </>
  );

  const trigger = screen.getByLabelText("Level field");
  expect(trigger.id).toBe("level-field");
  expect(trigger.textContent).toBe("database.catalog-tags.none");
});

test("truncates a long read-only custom tag value", () => {
  const value = "A very long classification value ".repeat(4).trim();
  render(
    <CustomTagSelect
      tag={classification}
      tags={withStringTag({}, "classification", value)}
      readonly
      onChange={vi.fn()}
    />
  );

  const text = screen.getByText(value);
  expect(text).toHaveClass("block", "truncate", "max-w-56");
});

test("shows a dash for a read-only empty tag", () => {
  render(<LevelTagSelect tags={{}} readonly onChange={vi.fn()} />);

  expect(screen.getByText("-")).toHaveClass("text-control-placeholder");
});
