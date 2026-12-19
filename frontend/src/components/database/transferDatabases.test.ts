import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, test, vi } from "vitest";
import { DatabaseSchema$ as DatabaseSchema } from "@/types/proto-es/v1/database_service_pb";
import { transferDatabasesToProject } from "./transferDatabases";

const mocks = vi.hoisted(() => ({
  batchGetDatabases: vi.fn(),
  batchUpdateDatabases: vi.fn(),
}));
vi.mock("@/api", () => ({
  databaseServiceClientConnect: {
    batchGetDatabases: mocks.batchGetDatabases,
  },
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
    mocks.batchGetDatabases.mockResolvedValue({
      databases: [{ ...first, project: destination }, second],
    });
    mocks.batchUpdateDatabases.mockResolvedValue(undefined);
    await transferDatabasesToProject([first, second], destination);
    expect(mocks.batchGetDatabases).toHaveBeenCalledOnce();
    expect(mocks.batchGetDatabases).toHaveBeenCalledWith(
      expect.objectContaining({ parent: "-", names: [first.name, second.name] })
    );
    expect(
      mocks.batchUpdateDatabases.mock.calls[0][0].requests.map(
        (r: { database: { name: string } }) => r.database.name
      )
    ).toEqual([second.name]);
  });

  test("does not replay partial success after a failed batch", async () => {
    let applied = false;
    mocks.batchGetDatabases.mockImplementation(async () => ({
      databases: [
        { ...first, project: applied ? destination : first.project },
        second,
      ],
    }));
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
    mocks.batchGetDatabases.mockResolvedValue({
      databases: [{ ...first, project: "projects/other" }],
    });
    await expect(
      transferDatabasesToProject([first], destination)
    ).rejects.toThrow();
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not write when any target cannot be verified", async () => {
    mocks.batchGetDatabases.mockRejectedValue(new Error("unverified"));
    await expect(
      transferDatabasesToProject([first, second], destination)
    ).rejects.toThrow("unverified");
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });

  test("does not submit an empty batch when all transfers already succeeded", async () => {
    mocks.batchGetDatabases.mockResolvedValue({
      databases: [{ ...first, project: destination }],
    });
    await transferDatabasesToProject([first], destination);
    expect(mocks.batchUpdateDatabases).not.toHaveBeenCalled();
  });
});
