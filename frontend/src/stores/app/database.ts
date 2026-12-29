import { create as createProto } from "@bufbuild/protobuf";
import { Code, ConnectError, createContextValues } from "@connectrpc/connect";
import { chunk, uniq } from "lodash-es";
import { databaseServiceClientConnect } from "@/api";
import {
  silentContextKey,
  skipErrorNotificationContextKey,
} from "@/api/context-key";
import {
  BatchSyncDatabasesRequestSchema,
  BatchUpdateDatabasesRequestSchema,
  type Database,
  type DiffSchemaRequest,
  DiffSchemaRequestSchema,
  GetDatabaseRequestSchema,
  GetDatabaseSchemaRequestSchema,
  ListDatabasesRequestSchema,
  SearchDatabasesRequestSchema,
  SyncDatabaseRequestSchema,
  type UpdateDatabaseRequest,
  UpdateDatabaseRequestSchema,
} from "@/types/proto-es/v1/database_service_pb";
import {
  type Instance,
  InstanceResourceSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import { isValidDatabaseName } from "@/types/v1/database";
import { unknownInstanceResource } from "@/types/v1/instance";
import { celStringList } from "@/utils/v1/celLiteral";
import { createUnknownDatabase, setDatabaseAccess } from "./databaseAccess";
import type { AppSliceCreator, DatabaseSlice } from "./types";
import { buildDatabaseFilter, listCallOptions, toError } from "./utils";

// How many full names one search filter holds. The server refuses a filter over
// 100,000 characters, which 200 names of the longest kind stay under.
const SEARCH_NAMES_MAX = 200;

// Inlined to keep the app store's load graph free of the `@/stores` barrel
// that `@/utils/v1/database` pulls in.
function instanceResourceNameFromDatabase(databaseName: string): string {
  const match = databaseName.match(
    /^(?:(projects\/[^/]+)\/)?instances\/([^/]+)\/databases\//
  );
  if (!match) return "";
  return match[1]
    ? `${match[1]}/instances/${match[2]}`
    : `instances/${match[2]}`;
}

export const emptyDatabaseCache = () => ({
  databasesByName: {},
  databaseRequests: {},
  databaseErrorsByName: {},
});

export const createDatabaseSlice: AppSliceCreator<DatabaseSlice> = (
  set,
  get
) => {
  let unknownDatabase: Database | undefined;
  const getUnknownDatabase = () => {
    unknownDatabase ??= createUnknownDatabase();
    return unknownDatabase;
  };

  // Caches the owning projects and guarantees `instanceResource` is populated
  // (with a fallback) so consumers can read engine / instance off any
  // database. Only a project not yet in the store is waited for; one already
  // there is refreshed without holding up the caller.
  const composeDatabases = async (
    databases: Database[],
    silent = false
  ): Promise<Database[]> => {
    const { projectsByName } = get();
    const names = uniq(databases.map((db) => db.project));
    const cached = names.filter((name) => projectsByName[name]);
    if (cached.length > 0) {
      void get()
        .batchFetchProjects(cached, true)
        .catch(() => undefined);
    }
    await get().batchFetchProjects(
      names.filter((name) => !projectsByName[name]),
      silent
    );
    for (const database of databases) {
      if (!database.instanceResource) {
        database.instanceResource = {
          ...unknownInstanceResource(),
          name: instanceResourceNameFromDatabase(database.name),
        };
      }
    }
    return databases;
  };

  // Returns undefined after a workspace switch, which can happen during the
  // RPC or while resolving projects.
  const upsertDatabases = async (
    revision: number,
    databases: Database[],
    {
      silent,
      replaceInstance,
    }: {
      silent?: boolean;
      replaceInstance?: string;
    } = {}
  ): Promise<Database[] | undefined> => {
    const superseded = () => revision !== get().workspaceRevision;
    if (superseded()) return undefined;
    const composed = await composeDatabases(databases, silent);
    if (superseded()) return undefined;
    if (replaceInstance) get().removeCacheByInstance(replaceInstance);
    set((state) => {
      const next = { ...state.databasesByName };
      for (const db of composed) {
        next[db.name] = db;
      }
      return { databasesByName: next };
    });
    return composed;
  };

  const fetchByName = async (
    name: string,
    silent: boolean
  ): Promise<Database | undefined> => {
    if (!isValidDatabaseName(name)) return undefined;
    const existing = get().databasesByName[name];
    if (existing) return existing;
    const pending = get().databaseRequests[name];
    if (pending) return pending;

    const request = databaseServiceClientConnect
      .getDatabase(createProto(GetDatabaseRequestSchema, { name }), {
        contextValues: createContextValues().set(silentContextKey, silent),
      })
      .then(async (database: Database) => {
        if (get().databaseRequests[name] !== request) return undefined;
        const [composed] = await composeDatabases([database], silent);
        if (get().databaseRequests[name] !== request) return undefined;
        set((state) => {
          const { [name]: _, ...databaseRequests } = state.databaseRequests;
          return {
            databasesByName: {
              ...state.databasesByName,
              [composed.name]: composed,
            },
            databaseErrorsByName: {
              ...state.databaseErrorsByName,
              [name]: undefined,
            },
            databaseRequests,
          };
        });
        return composed;
      })
      .catch((error) => {
        if (get().databaseRequests[name] !== request) return undefined;
        set((state) => {
          const { [name]: _, ...databaseRequests } = state.databaseRequests;
          return {
            databaseErrorsByName: {
              ...state.databaseErrorsByName,
              [name]: toError(error),
            },
            databaseRequests,
          };
        });
        return undefined;
      });
    set((state) => ({
      databaseRequests: {
        ...state.databaseRequests,
        [name]: request,
      },
    }));
    return request;
  };

  const slice: DatabaseSlice = {
    ...emptyDatabaseCache(),
    resetDatabases: () => set(emptyDatabaseCache()),

    getDatabaseList: () => Object.values(get().databasesByName),

    getDatabaseByName: (name) =>
      get().databasesByName[name] ?? getUnknownDatabase(),

    getOrFetchDatabaseByName: async (name, silent = true) =>
      (await fetchByName(name, silent)) ?? getUnknownDatabase(),

    batchFetchDatabases: async (names, silent = false) => {
      const validNames = uniq(names).filter(isValidDatabaseName);
      if (!validNames.length) return [];
      const revision = get().workspaceRevision;
      try {
        // Search, not BatchGetDatabases: callers hold names that go stale, and
        // one database the caller cannot read fails that whole call.
        const responses = await Promise.all(
          chunk(validNames, SEARCH_NAMES_MAX).map((part) =>
            databaseServiceClientConnect.searchDatabases(
              createProto(SearchDatabasesRequestSchema, {
                filter: `name in ${celStringList(part)}`,
                pageSize: part.length,
              }),
              {
                contextValues: createContextValues().set(
                  silentContextKey,
                  silent
                ),
              }
            )
          )
        );
        if (get().workspaceRevision !== revision) return [];
        const found = responses.flatMap((response) => response.databases);
        const foundNames = new Set(found.map((database) => database.name));
        set((state) => ({
          databaseErrorsByName: {
            ...state.databaseErrorsByName,
            ...Object.fromEntries(
              validNames.map((name) => [
                name,
                foundNames.has(name)
                  ? undefined
                  : new ConnectError(
                      `database "${name}" not found`,
                      Code.NotFound
                    ),
              ])
            ),
          },
        }));
        if (!found.length) return [];
        return (await upsertDatabases(revision, found, { silent })) ?? [];
      } catch (error) {
        if (get().workspaceRevision !== revision) return [];
        throw error;
      }
    },

    batchGetOrFetchDatabases: async (names, silent = false) => {
      const { workspaceRevision } = get();
      const validNames = uniq(names).filter(isValidDatabaseName);
      const pending = validNames.filter((name) => {
        const cached = get().databasesByName[name];
        return !cached || !isValidDatabaseName(cached.name);
      });
      await get().batchFetchDatabases(pending, silent);
      if (get().workspaceRevision !== workspaceRevision) return [];
      return validNames.map((name) => get().getDatabaseByName(name));
    },

    fetchDatabases: async (params) => {
      const {
        parent,
        pageSize,
        pageToken,
        filter,
        orderBy,
        silent,
        skipCacheRemoval,
      } = params;
      const filterString =
        typeof filter === "string"
          ? filter
          : filter
            ? buildDatabaseFilter(filter)
            : "";
      const showDeleted =
        typeof filter === "object" ? filter?.showDeleted : undefined;
      const revision = get().workspaceRevision;
      const response = await databaseServiceClientConnect.listDatabases(
        createProto(ListDatabasesRequestSchema, {
          parent,
          pageSize,
          pageToken: pageToken ?? "",
          filter: filterString,
          orderBy: orderBy ?? "",
          showDeleted,
        }),
        listCallOptions(params.report) ?? {
          contextValues: createContextValues().set(
            silentContextKey,
            silent ?? false
          ),
        }
      );
      const composed = await upsertDatabases(revision, response.databases, {
        silent: params.report?.byCaller || silent,
        replaceInstance:
          !skipCacheRemoval &&
          /^(?:projects\/[^/]+\/)?instances\/[^/]+$/.test(parent)
            ? parent
            : undefined,
      });
      if (!composed) return { databases: [], nextPageToken: "" };
      return { databases: composed, nextPageToken: response.nextPageToken };
    },

    syncDatabase: async (name, refresh = false) => {
      const revision = get().workspaceRevision;
      await databaseServiceClientConnect.syncDatabase(
        createProto(SyncDatabaseRequestSchema, { name })
      );
      if (refresh && revision === get().workspaceRevision) {
        const database = await databaseServiceClientConnect.getDatabase(
          createProto(GetDatabaseRequestSchema, { name })
        );
        await upsertDatabases(revision, [database]);
      }
    },

    batchSyncDatabases: async (databases) => {
      await databaseServiceClientConnect.batchSyncDatabases(
        createProto(BatchSyncDatabasesRequestSchema, {
          parent: "-",
          names: databases,
        })
      );
    },

    batchUpdateDatabases: async (params, options) => {
      const revision = get().workspaceRevision;
      const response = await databaseServiceClientConnect.batchUpdateDatabases(
        createProto(BatchUpdateDatabasesRequestSchema, {
          parent: params.parent,
          requests: params.requests.map((req) => ({
            database: req.database,
            updateMask: req.updateMask,
          })),
        }),
        {
          contextValues: createContextValues().set(
            skipErrorNotificationContextKey,
            options?.skipErrorNotification ?? false
          ),
        }
      );
      return (
        (await upsertDatabases(revision, response.databases)) ??
        response.databases
      );
    },

    updateDatabase: async (params: UpdateDatabaseRequest) => {
      if (!params.database) {
        throw new Error("Database is required for update");
      }
      const revision = get().workspaceRevision;
      const updated = await databaseServiceClientConnect.updateDatabase(
        createProto(UpdateDatabaseRequestSchema, {
          database: params.database,
          updateMask: params.updateMask,
        })
      );
      const composed = await upsertDatabases(revision, [updated]);
      return composed?.[0] ?? updated;
    },

    removeCacheByInstance: (instance) => {
      const names = Object.keys(get().databasesByName).filter(
        (name) => instanceResourceNameFromDatabase(name) === instance
      );
      if (!names.length) return;
      set((state) => {
        const next = { ...state.databasesByName };
        for (const name of names) {
          delete next[name];
        }
        return { databasesByName: next };
      });
      for (const name of names) {
        get().removeDatabaseMetadataCache(name);
      }
    },

    updateDatabaseInstance: (instance: Instance) => {
      if (get().instancesByName[instance.name] !== instance) return;
      set((state) => {
        const next = { ...state.databasesByName };
        for (const [name, database] of Object.entries(next)) {
          if (instanceResourceNameFromDatabase(name) !== instance.name) {
            continue;
          }
          next[name] = {
            ...database,
            instanceResource: createProto(InstanceResourceSchema, {
              name: instance.name,
              title: instance.title,
              engine: instance.engine,
              environment: instance.environment,
              dataSources: [],
            }),
          };
        }
        return { databasesByName: next };
      });
    },

    fetchDatabaseSchema: (database) =>
      databaseServiceClientConnect.getDatabaseSchema(
        createProto(GetDatabaseSchemaRequestSchema, {
          name: `${database}/schema`,
        })
      ),

    diffSchema: (params: DiffSchemaRequest) =>
      databaseServiceClientConnect.diffSchema(
        createProto(DiffSchemaRequestSchema, params)
      ),
  };

  setDatabaseAccess({
    resetDatabases: slice.resetDatabases,
    getDatabaseList: slice.getDatabaseList,
    getDatabaseByName: slice.getDatabaseByName,
    getOrFetchDatabaseByName: slice.getOrFetchDatabaseByName,
    batchGetOrFetchDatabases: slice.batchGetOrFetchDatabases,
    fetchDatabases: slice.fetchDatabases,
  });

  return slice;
};
