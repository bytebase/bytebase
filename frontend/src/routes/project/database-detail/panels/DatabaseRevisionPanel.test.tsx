import { create } from "@bufbuild/protobuf";
import { TimestampSchema } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeAll, beforeEach, expect, test, vi } from "vitest";
import { router } from "@/app/router";
import i18n from "@/lib/i18n";
import { DatabaseSchema$ } from "@/types/proto-es/v1/database_service_pb";
import { Revision_Type, RevisionSchema } from "@/types/proto-es/v1/revision_service_pb";
import { DatabaseRevisionPanel } from "./DatabaseRevisionPanel";

const mocks = vi.hoisted(() => ({ deleteRevision: vi.fn(), listRevisionsByDatabase: vi.fn(), getRevision: vi.fn() }));
const revisions = ["1", "2"].map((id) => create(RevisionSchema, {
  name: `instances/i/databases/db/revisions/${id}`, version: id, type: Revision_Type.VERSIONED,
}));
const deleteSurfaces = [
  { surface: "dialog", type: Revision_Type.VERSIONED },
  { surface: "popover", type: Revision_Type.DECLARATIVE },
];
vi.mock("@/stores/app", () => ({
  useAppStore: (selector: (s: typeof mocks) => unknown) => selector(mocks),
}));
vi.mock("@/hooks/useSessionPageSize", () => ({
  getPageSizeOptions: () => [1, 50],
  useSessionPageSize: () => [1, vi.fn()],
}));
vi.mock("@/app/router", () => ({ router: { push: vi.fn(), resolve: (href: string) => ({ href }) } }));
vi.mock("@/api", () => ({ revisionServiceClientConnect: { getRevision: mocks.getRevision } }));
vi.mock("../revision/ImportRevisionSheet", () => ({ ImportRevisionSheet: () => null }));
vi.mock("@/components/HumanizeTs", () => ({ HumanizeTs: () => null }));
vi.mock("@/utils/v1/revision", () => ({ getRevisionType: () => "Versioned", revisionLink: (revision: {name: string}) => `/${revision.name}` }));

const database = create(DatabaseSchema$, { name: "instances/i/databases/db", project: "projects/p" });

async function selectRevisions() {
  render(<DatabaseRevisionPanel database={database} />);
  fireEvent.click((await screen.findAllByRole("checkbox"))[0]);
}

beforeAll(async () => { await i18n.changeLanguage("en-US"); });
beforeEach(() => {
  mocks.listRevisionsByDatabase.mockResolvedValue({ revisions, nextPageToken: "" });
  mocks.getRevision.mockImplementation(async ({ name }: { name: string }) => revisions.find((revision) => revision.name === name));
});
afterEach(() => { cleanup(); vi.resetAllMocks(); for (const revision of revisions) revision.type = Revision_Type.VERSIONED; });

test("names loaded and individual checkboxes and keeps selection separate from revision links", async () => {
  render(<DatabaseRevisionPanel database={database} />);
  const first = await screen.findByRole("checkbox", { name: "1" });
  const all = screen.getByRole("checkbox", { name: /loaded rows \(2\)/ });
  fireEvent.click(first);
  expect(all).toHaveAttribute("aria-checked", "mixed");
  expect(router.push).not.toHaveBeenCalled();
  const link = screen.getByRole("link", { name: "2" });
  const destination = `/${revisions[1].name}`;
  expect(link).toHaveAttribute("href", destination);
  fireEvent.click(link);
  expect(router.push).toHaveBeenCalledExactlyOnceWith(destination);
  expect(first).toBeChecked();
  expect(screen.getByRole("checkbox", { name: "2" })).not.toBeChecked();
});

test.each(deleteSurfaces)("$surface shows one failure alert and retries only failed revisions", async ({ type }) => {
  for (const revision of revisions) revision.type = type;
  mocks.deleteRevision.mockImplementation(async (name: string) => { if (name.endsWith("/2")) throw new Error("Delete failed"); });
  await selectRevisions();
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await screen.findByText("Delete failed");
  const alert = screen.getByRole("alert");
  expect(alert).toHaveClass("bg-error/10", "border-error/40");
  if (type === Revision_Type.VERSIONED) {
    expect(alert.previousElementSibling).toHaveClass("mb-4");
    expect(alert.nextElementSibling).toHaveClass("mt-4");
  }
  expect(screen.queryByRole("button", { name: "Verify" })).toBeNull();
  expect(screen.getByRole("button", { name: "Delete (1)", hidden: true })).toBeDefined();
  mocks.deleteRevision.mockResolvedValue(undefined);
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Delete" })).toBeNull());
  expect(mocks.deleteRevision.mock.calls.map(([name]) => name)).toEqual([revisions[0].name, revisions[1].name, revisions[1].name]);
});

test("non-versioned revision removal is contextual and sends no request before confirmation", async () => {
  for (const revision of revisions) revision.type = Revision_Type.DECLARATIVE;
  mocks.deleteRevision.mockResolvedValue(undefined);
  await selectRevisions();
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  expect(screen.queryByRole("alertdialog")).toBeNull();
  expect(mocks.deleteRevision).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(mocks.deleteRevision).toHaveBeenCalledTimes(2));
});

test("reconciles a deleted revision after response loss through an uncached database-scoped read", async () => {
  mocks.deleteRevision.mockRejectedValue(new Error("Response lost"));
  mocks.getRevision.mockImplementation(async ({ name }: { name: string }) => {
    if (name === revisions[0].name) return create(RevisionSchema, { ...revisions[0], deleteTime: create(TimestampSchema, { seconds: 1n }) });
    throw new ConnectError("Revision no longer exists", Code.NotFound);
  });
  await selectRevisions();
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(mocks.getRevision.mock.calls.map(([request]) => request.name)).toEqual(revisions.map((revision) => revision.name));
  expect(screen.queryByRole("button", { name: "Delete (2)" })).toBeNull();
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
});

test.each(deleteSurfaces)("$surface keeps Verify inside one warning and locks Delete even after reopening", async ({ type }) => {
  for (const revision of revisions) revision.type = type;
  mocks.deleteRevision.mockRejectedValue(new Error("Response lost"));
  mocks.getRevision.mockRejectedValue(new ConnectError("Read unavailable", Code.Unavailable));
  await selectRevisions();
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  const verify = await screen.findByRole("button", { name: "Verify" });
  const warning = screen.getByRole("alert");
  expect(warning).toHaveClass("bg-warning/10", "text-main");
  expect(warning).toHaveTextContent("The delete outcome could not be verified.");
  expect(
    warning.querySelector('[data-slot="alert-footer"] [data-slot="alert-actions"]')
  ).toContainElement(verify);
  await waitFor(() => expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled());
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete (2)" }));
  expect(screen.getByRole("button", { name: "Delete" })).toBeDisabled();
  mocks.getRevision.mockResolvedValueOnce(create(RevisionSchema, { ...revisions[0], deleteTime: create(TimestampSchema, { seconds: 1n }) })).mockResolvedValueOnce(revisions[1]);
  fireEvent.click(screen.getByRole("button", { name: "Verify" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Delete" })).toBeEnabled());
  expect(screen.queryByRole("alert")).toBeNull();
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(2);
  mocks.deleteRevision.mockResolvedValue(undefined);
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(screen.queryByRole("button", { name: "Delete" })).toBeNull());
  expect(mocks.deleteRevision.mock.calls.map(([name]) => name)).toEqual([revisions[0].name, revisions[1].name, revisions[1].name]);
});

test("deleting the last loaded revision waits for replacement rows and retries only the read", async () => {
  const revision = (version: string) => create(RevisionSchema, {
    name: `${database.name}/revisions/${version}`,
    version,
    type: Revision_Type.VERSIONED,
  });
  let rejectRefresh!: (error: Error) => void;
  mocks.listRevisionsByDatabase
    .mockResolvedValueOnce({ revisions: [revision("v1")], nextPageToken: "more" })
    .mockImplementationOnce(() => new Promise((_, reject) => { rejectRefresh = reject; }))
    .mockResolvedValueOnce({ revisions: [revision("v2")], nextPageToken: "" });
  mocks.deleteRevision.mockResolvedValue(undefined);
  render(<DatabaseRevisionPanel database={database} />);
  await screen.findByText("v1");
  fireEvent.click(screen.getAllByRole("checkbox")[0]);
  fireEvent.click(screen.getByRole("button", { name: "Delete (1)" }));
  fireEvent.click(screen.getByRole("button", { name: "Delete" }));
  await waitFor(() => expect(mocks.listRevisionsByDatabase).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
  expect(screen.queryByText("No revisions found.")).toBeNull();
  expect(screen.queryByText("v1")).toBeNull();
  await act(async () => rejectRefresh(new Error("offline")));
  expect(screen.queryByText("No revisions found.")).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Retry" }));
  await screen.findByText("v2");
  expect(mocks.deleteRevision).toHaveBeenCalledTimes(1);
});
