import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { DatabaseSchema$ as DatabaseSchema } from "@/types/proto-es/v1/database_service_pb";
import { transferDatabasesToProject } from "./transferDatabases";

const mocks = vi.hoisted(() => ({
  getDatabase: vi.fn(),
  batchUpdateDatabases: vi.fn(),
}));
vi.mock("@/api", () => ({
  databaseServiceClientConnect: { getDatabase: mocks.getDatabase },
}));
vi.mock("@/stores/app", () => ({
  useAppStore: {
    getState: () => ({ batchUpdateDatabases: mocks.batchUpdateDatabases }),
  },
}));
vi.mock("@/lib/i18n", () => ({ default: { t: (key: string) => key } }));

const first = create(DatabaseSchema, {
  name: "instances/test/databases/first",
  project: "projects/source",
});
const second = create(DatabaseSchema, {
  name: "instances/test/databases/second",
  project: "projects/source",
});
const destination = "projects/destination";

beforeEach(() => vi.resetAllMocks());

describe("transferDatabasesToProject", () => {
  test("reads snapshotted targets and skips transfers already applied", async () => {
    mocks.getDatabase.mockImplementation(async ({ name }) =>
      name === first.name ? { ...first, project: destination } : second
    );
    mocks.batchUpdateDatabases.mockResolvedValue(undefined);
    await transferDatabasesToProject([first, second], destination);
    expect(mocks.getDatabase).toHaveBeenCalledTimes(2);
    expect(
      mocks.batchUpdateDatabases.mock.calls[0][0].requests.map(
        (r: { database: { name: string } }) => r.database.name
      )
    ).toEqual([second.name]);
  });

  test("does not replay partial success after a failed batch", async () => {
    let applied = false;
    mocks.getDatabase.mockImplementation(async ({ name }) =>
      name === first.name
        ? { ...first, project: applied ? destination : first.project }
        : second
    );
    mocks.batchUpdateDatabases
      .mockImplementationOnce(async () => {
        applied = true;
        throw new Error("lost response");
      })
      .mockResolvedValueOnce(undefined);
    await expect(
      transferDatabasesToProject([first, second], destination)
    ).rejects.toThrow("lost response");
    await transferDatabasesToProject([first, second], destination);
    expect(
      mocks.batchUpdateDatabases.mock.calls[1][0].requests.map(
        (r: { database: { name: string } }) => r.database.name
      )
    ).toEqual([second.name]);
  });

  test("blocks a source-scope change instead of silently transferring a different scope", async () => {
    mocks.getDatabase.mockResolvedValue({
      ...first,
      project: "projects/other",
    });
    await expect(
      transferDatabasesToProject([first], destination)
    ).rejects.toThrow();
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not write when any target cannot be verified", async () => {
    mocks.getDatabase.mockRejectedValue(new Error("unverified"));
    await expect(
      transferDatabasesToProject([first, second], destination)
    ).rejects.toThrow("unverified");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not submit an empty batch when all transfers already succeeded", async () => {
    mocks.getDatabase.mockResolvedValue({ ...first, project: destination });
    await transferDatabasesToProject([first], destination);
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });
});
