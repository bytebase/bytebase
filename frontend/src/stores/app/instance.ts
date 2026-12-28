import { create as createProto } from "@bufbuild/protobuf";
import { createContextValues } from "@connectrpc/connect";
import { instanceServiceClientConnect } from "@/api";
import { silentContextKey } from "@/api/context-key";
import { invalidatePagedDataCacheScope } from "@/hooks/pagedDataCache";
import { projectNamePrefix } from "@/stores/modules/v1/common";
import { Engine, State } from "@/types/proto-es/v1/common_pb";
import {
  AddDataSourceRequestSchema,
  BatchSyncInstancesRequestSchema,
  BatchUpdateInstancesRequestSchema,
  CreateInstanceRequestSchema,
  DeleteInstanceRequestSchema,
  GetInstanceRequestSchema,
  type Instance,
  ListInstanceDatabaseRequestSchema,
  ListInstancesRequestSchema,
  PrepareSampleProjectInstanceRequestSchema,
  RemoveDataSourceRequestSchema,
  SyncInstanceRequestSchema,
  UndeleteInstanceRequestSchema,
  UpdateDataSourceRequestSchema,
  UpdateInstanceRequestSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import {
  isValidEnvironmentName,
  unknownEnvironment,
} from "@/types/v1/environment";
import {
  unknownInstance as createUnknownInstance,
  isValidInstanceName,
  UNKNOWN_INSTANCE_NAME,
} from "@/types/v1/instance";
import { isValidProjectName } from "@/types/v1/project";
import {
  extractInstanceResourceName,
  extractProjectResourceName,
  hasProjectPermissionV2,
  hasWorkspacePermissionV2,
} from "@/utils";
import { celString, celStringList } from "@/utils/v1/celLiteral";
import type { AppSliceCreator, InstanceFilter, InstanceSlice } from "./types";
import {
  activationChangedInWorkspace,
  callOptions,
  getLabelFilter,
  listCallOptions,
  toError,
} from "./utils";

export const getListInstanceFilter = (params: InstanceFilter): string => {
  const list: string[] = [];
  const search = params.query?.trim().toLowerCase();
  if (search) {
    const value = celString(search);
    list.push(`(name.contains(${value}) || resource_id.contains(${value}))`);
  }
  if (isValidProjectName(params.project)) {
    list.push(`project == ${celString(params.project)}`);
  }
  if (params.environment === unknownEnvironment().name) {
    list.push(`environment == ""`);
  } else if (isValidEnvironmentName(params.environment)) {
    list.push(`environment == ${celString(params.environment)}`);
  }
  if (params.host) {
    list.push(`host.contains(${celString(params.host)})`);
  }
  if (params.port) {
    list.push(`port.contains(${celString(params.port)})`);
  }
  if (params.engines && params.engines.length > 0) {
    list.push(
      `engine in ${celStringList(params.engines.map((e) => Engine[e]))}`
    );
  }
  if (params.state === State.DELETED) {
    list.push(`state == ${celString(State[params.state])}`);
  }
  if (params.labels) {
    list.push(...getLabelFilter(params.labels));
  }
  return list.join(" && ");
};

export const emptyInstanceCache = () => ({
  instancesByName: {},
  instanceRequests: {},
  instanceErrorsByName: {},
});

export const createInstanceSlice: AppSliceCreator<InstanceSlice> = (
  set,
  get
) => {
  const unknownInstance = createUnknownInstance();

  // Reads reject old revisions before upserting. A late write can still
  // update its resource, but only the current license can supply activation.
  const upsertInstances = (
    revision: number,
    instances: Instance[]
  ): Instance[] => {
    if (revision < get().workspaceRevision) return instances;
    set((state) => {
      const instancesByName = { ...state.instancesByName };
      for (const instance of instances) {
        if (revision === state.activationRevision) {
          instancesByName[instance.name] = instance;
          continue;
        }
        const current = instancesByName[instance.name];
        if (!current) continue;
        const updated = { ...instance, activation: current.activation };
        if (state.staleActivation?.has(current)) {
          state.staleActivation.add(updated);
        }
        instancesByName[instance.name] = updated;
      }
      return { instancesByName };
    });
    return instances;
  };

  const cacheInstanceMutation = async (
    request: Promise<Instance>,
    validateOnly = false
  ) => {
    const revision = get().activationRevision;
    const instance = await request;
    if (!validateOnly) {
      invalidatePagedDataCacheScope("instances");
      upsertInstances(revision, [instance]);
    }
    return instance;
  };

  const applyRegistrationChange = async (request: Promise<Instance>) => {
    const { workspaceRevision } = get();
    const instance = await cacheInstanceMutation(request);
    if (workspaceRevision === get().workspaceRevision) {
      await get()
        .refreshServerInfo()
        .catch(() => undefined);
    }
    return instance;
  };

  return {
    ...emptyInstanceCache(),
    resetInstances: () => set(emptyInstanceCache()),

    fetchInstance: async (name) => {
      if (!isValidInstanceName(name) || name === UNKNOWN_INSTANCE_NAME) {
        return undefined;
      }
      const existing = get().instancesByName[name];
      if (existing && !get().staleActivation?.has(existing)) return existing;
      const pending = get().instanceRequests[name];
      if (pending) return pending;

      const revision = get().activationRevision;
      const request = instanceServiceClientConnect
        .getInstance(createProto(GetInstanceRequestSchema, { name }))
        .then((instance: Instance) => {
          if (get().instanceRequests[name] !== request) {
            return activationChangedInWorkspace(get(), revision)
              ? get().fetchInstance(name)
              : undefined;
          }
          set((state) => {
            const { [name]: _, ...instanceRequests } = state.instanceRequests;
            return {
              instancesByName: {
                ...state.instancesByName,
                [instance.name]: instance,
              },
              instanceErrorsByName: {
                ...state.instanceErrorsByName,
                [name]: undefined,
              },
              instanceRequests,
            };
          });
          return instance;
        })
        .catch((error) => {
          if (get().instanceRequests[name] !== request) return undefined;
          set((state) => {
            const { [name]: _, ...instanceRequests } = state.instanceRequests;
            return {
              instanceErrorsByName: {
                ...state.instanceErrorsByName,
                [name]: toError(error),
              },
              instanceRequests,
            };
          });
          return undefined;
        });
      set((state) => ({
        instanceRequests: { ...state.instanceRequests, [name]: request },
      }));
      return request;
    },

    getInstanceByName: (name) => get().instancesByName[name] ?? unknownInstance,

    getOrFetchInstanceByName: async (name, silent = false) => {
      const cached = get().instancesByName[name];
      if (cached && !get().staleActivation?.has(cached)) return cached;
      if (!isValidInstanceName(name)) {
        return unknownInstance;
      }
      const projectID = extractProjectResourceName(name);
      const project = projectID
        ? get().projectsByName[`${projectNamePrefix}${projectID}`]
        : undefined;
      const canGetInstance = projectID
        ? !!project && hasProjectPermissionV2(project, "bb.instances.get")
        : hasWorkspacePermissionV2("bb.instances.get");
      if (!canGetInstance) {
        return unknownInstance;
      }
      // Propagate fetch failures (e.g. NotFound) to the caller — callers such
      // as `validateInstanceId` rely on a rejection to mean "id is available".
      // Do NOT swallow into `unknownInstance()` here; that variant is
      // `fetchInstance`.
      const revision = get().activationRevision;
      const response = await instanceServiceClientConnect.getInstance(
        createProto(GetInstanceRequestSchema, { name }),
        { contextValues: createContextValues().set(silentContextKey, silent) }
      );
      if (revision < get().workspaceRevision) return unknownInstance;
      if (revision !== get().activationRevision) {
        return get().getOrFetchInstanceByName(name, silent);
      }
      return upsertInstances(revision, [response])[0];
    },

    createInstance: async (instance, validateOnly = false, options) => {
      const request = instanceServiceClientConnect.createInstance(
        createProto(CreateInstanceRequestSchema, {
          parent: options?.parent,
          instance,
          instanceId: extractInstanceResourceName(instance.name),
          validateOnly,
        }),
        callOptions(options?.report) ?? {
          contextValues: createContextValues().set(
            silentContextKey,
            validateOnly
          ),
        }
      );
      return validateOnly ? request : applyRegistrationChange(request);
    },

    prepareSampleProjectInstance: async (parent) => {
      // Every caller reports the failure itself, so the global error toast
      // would show it a second time.
      const request = instanceServiceClientConnect.prepareSampleProjectInstance(
        createProto(PrepareSampleProjectInstanceRequestSchema, { parent }),
        callOptions({ byCaller: true })
      );
      return applyRegistrationChange(request);
    },

    updateInstance: async (instance, updateMask) => {
      const request = instanceServiceClientConnect.updateInstance(
        createProto(UpdateInstanceRequestSchema, {
          instance,
          updateMask: { paths: updateMask },
        })
      );
      return cacheInstanceMutation(request);
    },

    archiveInstance: async (instance, force = false) => {
      const request = instanceServiceClientConnect
        .deleteInstance(
          createProto(DeleteInstanceRequestSchema, {
            name: instance.name,
            force,
          })
        )
        .then(() => ({ ...instance, state: State.DELETED }));
      return applyRegistrationChange(request);
    },

    restoreInstance: async (instance) => {
      const request = instanceServiceClientConnect.undeleteInstance(
        createProto(UndeleteInstanceRequestSchema, { name: instance.name })
      );
      return applyRegistrationChange(request);
    },

    deleteInstance: async (instance) => {
      const { workspaceRevision } = get();
      await instanceServiceClientConnect.deleteInstance(
        createProto(DeleteInstanceRequestSchema, {
          name: instance,
          purge: true,
        })
      );
      if (workspaceRevision !== get().workspaceRevision) return;
      invalidatePagedDataCacheScope("instances");
      set((state) => {
        const { [instance]: _removed, ...instancesByName } =
          state.instancesByName;
        return { instancesByName };
      });
    },

    syncInstance: (instance, enableFullSync) =>
      instanceServiceClientConnect.syncInstance(
        createProto(SyncInstanceRequestSchema, {
          name: instance,
          enableFullSync,
        })
      ),

    batchSyncInstances: async (instanceNameList, enableFullSync, parent) => {
      await instanceServiceClientConnect.batchSyncInstances(
        createProto(BatchSyncInstancesRequestSchema, {
          parent,
          requests: instanceNameList.map((name) => ({ name, enableFullSync })),
        })
      );
    },

    batchUpdateInstances: async (requests, parent) => {
      const revision = get().activationRevision;
      const response = await instanceServiceClientConnect.batchUpdateInstances(
        createProto(BatchUpdateInstancesRequestSchema, { parent, requests })
      );
      invalidatePagedDataCacheScope("instances");
      return upsertInstances(revision, response.instances);
    },

    createDataSource: async ({ instance, dataSource, validateOnly }) => {
      const request = instanceServiceClientConnect.addDataSource(
        createProto(AddDataSourceRequestSchema, {
          name: instance,
          dataSource,
          validateOnly,
        }),
        {
          contextValues: createContextValues().set(
            silentContextKey,
            validateOnly
          ),
        }
      );
      return cacheInstanceMutation(request, validateOnly);
    },

    updateDataSource: async ({
      instance,
      dataSource,
      updateMask,
      validateOnly,
    }) => {
      const request = instanceServiceClientConnect.updateDataSource(
        createProto(UpdateDataSourceRequestSchema, {
          name: instance,
          dataSource,
          updateMask: { paths: updateMask },
          validateOnly,
        }),
        {
          contextValues: createContextValues().set(
            silentContextKey,
            validateOnly
          ),
        }
      );
      return cacheInstanceMutation(request, validateOnly);
    },

    deleteDataSource: async (instance, dataSource) => {
      const request = instanceServiceClientConnect.removeDataSource(
        createProto(RemoveDataSourceRequestSchema, {
          name: instance.name,
          dataSource,
        })
      );
      return cacheInstanceMutation(request);
    },

    listInstanceDatabases: (name, instance) =>
      instanceServiceClientConnect.listInstanceDatabase(
        createProto(ListInstanceDatabaseRequestSchema, { name, instance })
      ),

    fetchInstanceList: async (params) => {
      const revision = get().activationRevision;
      const response = await instanceServiceClientConnect.listInstances(
        createProto(ListInstancesRequestSchema, {
          parent: params.parent,
          pageSize: params.pageSize,
          pageToken: params.pageToken,
          orderBy: params.orderBy,
          filter: getListInstanceFilter(params.filter ?? {}),
          showDeleted: params.filter?.state !== State.ACTIVE,
        }),
        listCallOptions(params.report) ?? {
          contextValues: createContextValues().set(
            silentContextKey,
            params.silent
          ),
        }
      );
      if (get().activationRevision !== revision) {
        if (revision < get().workspaceRevision) {
          return { instances: [], nextPageToken: "" };
        }
        return get().fetchInstanceList(params);
      }
      return {
        instances: upsertInstances(revision, response.instances),
        nextPageToken: response.nextPageToken,
      };
    },
  };
};
