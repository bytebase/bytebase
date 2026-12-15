import { create as createProto } from "@bufbuild/protobuf";
import { Code, createContextValues } from "@connectrpc/connect";
import { uniq } from "lodash-es";
import { databaseServiceClientConnect } from "@/api";
import { ignoredCodesContextKey, silentContextKey } from "@/api/context-key";
import {
  BatchGetDatabasesRequestSchema,
  BatchSyncDatabasesRequestSchema,
  type BatchUpdateDatabasesRequest,
  BatchUpdateDatabasesRequestSchema,
  type Database,
  type DiffSchemaRequest,
  DiffSchemaRequestSchema,
  GetDatabaseRequestSchema,
  GetDatabaseSchemaRequestSchema,
  ListDatabasesRequestSchema,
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
import { createUnknownDatabase, setDatabaseAccess } from "./databaseAccess";
import type { AppSliceCreator, DatabaseSlice } from "./types";
import {
  activationChangedInWorkspace,
  buildDatabaseFilter,
  isMissingOrForbidden,
  toError,
} from "./utils";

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

  // A database write survives a license change, but not a workspace switch.
  // Both can happen during the RPC or while resolving projects.
  const upsertDatabases = async (
    revision: number,
    databases: Database[],
    {
      silent,
      mutation,
      replaceInstance,
    }: {
      silent?: boolean;
      mutation?: boolean;
      replaceInstance?: string;
    } = {}
  ): Promise<Database[] | undefined> => {
    const superseded = () =>
      mutation
        ? revision < get().workspaceRevision
        : revision !== get().activationRevision;
    if (superseded()) return undefined;
    const composed = await composeDatabases(databases, silent);
    if (superseded()) return undefined;
    if (replaceInstance) get().removeCacheByInstance(replaceInstance);
    set((state) => {
      const next = { ...state.databasesByName };
      for (const db of composed) {
        if (revision === state.activationRevision) {
          next[db.name] = db;
          continue;
        }
        const current = next[db.name];
        if (!current) continue;
        const updated = { ...db, instanceResource: current.instanceResource };
        if (state.staleActivation?.has(current)) {
          state.staleActivation.add(updated);
        }
        next[db.name] = updated;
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
    if (existing && !get().staleActivation?.has(existing)) return existing;
    const pending = get().databaseRequests[name];
    if (pending) return pending;

    const revision = get().activationRevision;
    const retry = () =>
      activationChangedInWorkspace(get(), revision)
        ? fetchByName(name, silent)
        : undefined;
    const request = databaseServiceClientConnect
      .getDatabase(createProto(GetDatabaseRequestSchema, { name }), {
        contextValues: createContextValues().set(silentContextKey, silent),
      })
      .then(async (database: Database) => {
        if (get().databaseRequests[name] !== request) return retry();
        const [composed] = await composeDatabases([database], silent);
        if (get().databaseRequests[name] !== request) return retry();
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
      const revision = get().activationRevision;
      const retry = () =>
        revision < get().workspaceRevision
          ? []
          : get().batchFetchDatabases(validNames, silent);
      try {
        const response = await databaseServiceClientConnect.batchGetDatabases(
          createProto(BatchGetDatabasesRequestSchema, {
            parent: "-",
            names: validNames,
          }),
          {
            // A revoked name fails the whole batch; ignoring it here keeps the
            // interceptor from navigating to /403. The fallback renders the rest.
            contextValues: createContextValues()
              .set(ignoredCodesContextKey, [
                // Listing any code replaces the middleware defaults, so
                // NotFound is repeated here. Unauthenticated is left out: an
                // ignored code short-circuits before the token refresh.
                Code.NotFound,
                Code.PermissionDenied,
              ])
              .set(silentContextKey, silent),
          }
        );
        return (
          (await upsertDatabases(revision, response.databases, { silent })) ??
          retry()
        );
      } catch (error) {
        if (get().activationRevision !== revision) return retry();
        if (!isMissingOrForbidden(error)) throw error;
        // Batch is all-or-nothing; refetch per name so one stale name isn't
        // fatal. Raw gets, composed once: composeDatabases fans out to
        // batchFetchProjects, so composing per database multiplies that call.
        const settled = await Promise.allSettled(
          validNames.map((name) =>
            databaseServiceClientConnect.getDatabase(
              createProto(GetDatabaseRequestSchema, { name }),
              {
                contextValues: createContextValues().set(
                  silentContextKey,
                  true
                ),
              }
            )
          )
        );
        if (get().activationRevision !== revision) return retry();
        // Record what did not come back, the way fetchByName does. A rejection
        // here is one database missing from an already degraded view, not a
        // reason to discard the ones that did resolve.
        set((state) => ({
          databaseErrorsByName: settled.reduce(
            (errors, result, index) =>
              result.status === "rejected"
                ? { ...errors, [validNames[index]]: toError(result.reason) }
                : errors,
            state.databaseErrorsByName
          ),
        }));
        const found = settled.flatMap((result) =>
          result.status === "fulfilled" ? [result.value] : []
        );
        if (!found.length) return [];
        return (
          (await upsertDatabases(revision, found, { silent: true })) ?? retry()
        );
      }
    },

    batchGetOrFetchDatabases: async (names, silent = false) => {
      const { workspaceRevision } = get();
      const validNames = uniq(names).filter(isValidDatabaseName);
      const pending = validNames.filter((name) => {
        const cached = get().databasesByName[name];
        return (
          !cached ||
          !isValidDatabaseName(cached.name) ||
          get().staleActivation?.has(cached)
        );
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
      const revision = get().activationRevision;
      const response = await databaseServiceClientConnect.listDatabases(
        createProto(ListDatabasesRequestSchema, {
          parent,
          pageSize,
          pageToken: pageToken ?? "",
          filter: filterString,
          orderBy: orderBy ?? "",
          showDeleted,
        }),
        {
          contextValues: createContextValues().set(
            silentContextKey,
            silent ?? false
          ),
        }
      );
      const composed = await upsertDatabases(revision, response.databases, {
        silent,
        replaceInstance:
          !skipCacheRemoval &&
          /^(?:projects\/[^/]+\/)?instances\/[^/]+$/.test(parent)
            ? parent
            : undefined,
      });
      if (!composed) {
        // Consumers treat an empty page as the end of the list. Retry the
        // original page after a license change, never in another workspace.
        if (revision < get().workspaceRevision) {
          return { databases: [], nextPageToken: "" };
        }
        return get().fetchDatabases(params);
      }
      return { databases: composed, nextPageToken: response.nextPageToken };
    },

    syncDatabase: async (name, refresh = false) => {
      const { workspaceRevision } = get();
      await databaseServiceClientConnect.syncDatabase(
        createProto(SyncDatabaseRequestSchema, { name })
      );
      if (refresh && workspaceRevision === get().workspaceRevision) {
        const revision = get().activationRevision;
        const database = await databaseServiceClientConnect.getDatabase(
          createProto(GetDatabaseRequestSchema, { name })
        );
        await upsertDatabases(revision, [database], { mutation: true });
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

    batchUpdateDatabases: async (params: BatchUpdateDatabasesRequest) => {
      const revision = get().activationRevision;
      const response = await databaseServiceClientConnect.batchUpdateDatabases(
        createProto(BatchUpdateDatabasesRequestSchema, {
          parent: params.parent,
          requests: params.requests.map((req) => ({
            database: req.database,
            updateMask: req.updateMask,
          })),
        })
      );
      return (
        (await upsertDatabases(revision, response.databases, {
          mutation: true,
        })) ?? response.databases
      );
    },

    updateDatabase: async (params: UpdateDatabaseRequest) => {
      if (!params.database) {
        throw new Error("Database is required for update");
      }
      const revision = get().activationRevision;
      const updated = await databaseServiceClientConnect.updateDatabase(
        createProto(UpdateDatabaseRequestSchema, {
          database: params.database,
          updateMask: params.updateMask,
        })
      );
      const composed = await upsertDatabases(revision, [updated], {
        mutation: true,
      });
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
              activation: instance.activation,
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
