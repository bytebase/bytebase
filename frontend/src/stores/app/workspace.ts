import { create as createProto } from "@bufbuild/protobuf";
import { FieldMaskSchema } from "@bufbuild/protobuf/wkt";
import { createContextValues } from "@connectrpc/connect";
import dayjs from "dayjs";
import semver from "semver";
import {
  actuatorServiceClientConnect,
  authServiceClientConnect,
  settingServiceClientConnect,
  subscriptionServiceClientConnect,
  workspaceServiceClientConnect,
} from "@/api";
import { silentContextKey } from "@/api/context-key";
import { WORKSPACE_ROUTE_LANDING } from "@/app/router";
import { resolvePath } from "@/app/router/navigation";
import { settingNamePrefix, workspaceNamePrefix } from "@/lib/resourceName";
import { getEnvironmentId } from "@/stores/modules/v1/common";
import {
  broadcastWorkspaceSwitch,
  workspaceSwitchChannel,
} from "@/stores/workspaceSwitchChannel";
import { defaultAppProfile } from "@/types/appProfile";
import { PresetRoleType } from "@/types/iam/role";
import {
  effectiveLimit,
  featureDecision,
  minimumPlan,
  subscriptionEntitlements,
} from "@/types/plan";
import { SwitchWorkspaceRequestSchema } from "@/types/proto-es/v1/auth_service_pb";
import {
  DatabaseChangeMode,
  type DataClassificationSetting_DataClassificationConfig,
  type EnvironmentSetting_Environment,
  EnvironmentSetting_EnvironmentSchema,
  EnvironmentSettingSchema,
  GetSettingRequestSchema,
  Setting_SettingName,
  SettingSchema,
  SettingValueSchema,
  UpdateSettingRequestSchema,
  WorkspaceProfileSettingSchema,
} from "@/types/proto-es/v1/setting_service_pb";
import {
  CancelPurchaseRequestSchema,
  CreatePurchaseRequestSchema,
  GetPaymentInfoRequestSchema,
  GetSubscriptionRequestSchema,
  ListPurchasePlansRequestSchema,
  PlanType,
  StartTrialRequestSchema,
  type Subscription,
  type SubscriptionEntitlements,
  SubscriptionSchema,
  UpdatePurchaseRequestSchema,
  UploadLicenseRequestSchema,
  VerifyCheckoutSessionRequestSchema,
} from "@/types/proto-es/v1/subscription_service_pb";
import { UpdateWorkspaceRequestSchema } from "@/types/proto-es/v1/workspace_service_pb";
import {
  getDateForPbTimestampProtoEs,
  getTimeForPbTimestampProtoEs,
} from "@/types/timestamp";
import type { Environment } from "@/types/v1/environment";
import {
  nullEnvironment as createNullEnvironment,
  unknownEnvironment as createUnknownEnvironment,
  isValidEnvironmentName,
  NULL_ENVIRONMENT_NAME,
} from "@/types/v1/environment";
import { colorToHex, hexToColor } from "@/utils";
import { formatAbsoluteDateTime } from "@/utils/datetime";
import { emptyDatabaseCache } from "./database";
import { emptyInstanceCache } from "./instance";
import type { AppSliceCreator, AppStoreState, WorkspaceSlice } from "./types";
import { callOptions } from "./utils";

let workspaceSwitchListenerRegistered = false;

const workspaceProfileSettingName = `${settingNamePrefix}${
  Setting_SettingName[Setting_SettingName.WORKSPACE_PROFILE]
}`;
const environmentSettingName = `${settingNamePrefix}${
  Setting_SettingName[Setting_SettingName.ENVIRONMENT]
}`;
const externalUrlPlaceholder =
  "https://docs.bytebase.com/get-started/self-host/external-url";
const trialingDays = 14;

function resetActivationCache(revision: number) {
  return {
    activationRevision: revision + 1,
    ...emptyInstanceCache(),
    ...emptyDatabaseCache(),
  };
}

function isExpiredSubscription(subscription?: Subscription) {
  // The effective Free plan retains the previous license's expiration.
  if (!subscription?.expiresTime || subscription.plan === PlanType.FREE) {
    return false;
  }
  return dayjs(getDateForPbTimestampProtoEs(subscription.expiresTime)).isBefore(
    new Date()
  );
}

function hasUnifiedLicense(policy?: SubscriptionEntitlements) {
  return (
    !!policy &&
    effectiveLimit(policy.maximumInstanceCount) <=
      effectiveLimit(policy.maximumActiveInstanceCount)
  );
}

function refreshActivation(state: AppStoreState, subscription: Subscription) {
  if (!state.subscription) return;
  const previous = subscriptionEntitlements(
    state.subscription,
    state.isSaaSMode()
  );
  const unified = hasUnifiedLicense(
    subscriptionEntitlements(subscription, state.isSaaSMode())
  );
  if (unified === hasUnifiedLicense(previous)) return;

  // Keep mounted resources and drafts. A unified license masks the stored
  // assignments, so on leaving it deny activation until each resource reloads.
  const instancesByName = { ...state.instancesByName };
  const databasesByName = { ...state.databasesByName };
  for (const [name, instance] of Object.entries(instancesByName)) {
    instancesByName[name] = { ...instance, activation: unified };
  }
  for (const [name, database] of Object.entries(databasesByName)) {
    if (!database.instanceResource) continue;
    databasesByName[name] = {
      ...database,
      instanceResource: { ...database.instanceResource, activation: unified },
    };
  }
  return {
    ...resetActivationCache(state.activationRevision),
    instancesByName,
    databasesByName,
    // A fresh response replaces the object and is no longer stale.
    staleActivation: unified
      ? undefined
      : new WeakSet([
          ...Object.values(instancesByName),
          ...Object.values(databasesByName),
        ]),
  };
}

function subscriptionState(state: AppStoreState, subscription: Subscription) {
  return {
    ...refreshActivation(state, subscription),
    subscription,
    subscriptionRequest: undefined,
    subscriptionReadFailed: false,
  };
}

// Stable empty profile so `getWorkspaceProfile()` can return a non-null value
// without allocating a fresh object each call (which would break Zustand's
// selector identity check).
const EMPTY_WORKSPACE_PROFILE = createProto(WorkspaceProfileSettingSchema, {});

function appFeaturesFromDatabaseChangeMode(mode: DatabaseChangeMode) {
  const appFeatures = defaultAppProfile().features;
  appFeatures["bb.feature.database-change-mode"] =
    mode === DatabaseChangeMode.EDITOR
      ? DatabaseChangeMode.EDITOR
      : DatabaseChangeMode.PIPELINE;
  if (
    appFeatures["bb.feature.database-change-mode"] === DatabaseChangeMode.EDITOR
  ) {
    appFeatures["bb.feature.hide-quick-start"] = true;
    appFeatures["bb.feature.hide-trial"] = true;
  }
  return appFeatures;
}

function environmentNameFromId(id: string) {
  return `environments/${id}`;
}

function convertEnvironmentList(
  environments: EnvironmentSetting_Environment[]
): Environment[] {
  return environments.map<Environment>((env, i) => ({
    ...createProto(EnvironmentSetting_EnvironmentSchema, {
      name: environmentNameFromId(env.id),
      id: env.id,
      title: env.title,
      tags: env.tags,
    }),
    color: env.color ? colorToHex(env.color) : "",
    order: i,
  }));
}

function isSelfHostLicense() {
  return import.meta.env.MODE.toLowerCase() !== "release-aws";
}

function convertEnvironmentsToSetting(
  environments: Environment[]
): EnvironmentSetting_Environment[] {
  return environments.map((env) =>
    createProto(EnvironmentSetting_EnvironmentSchema, {
      name: env.name,
      id: env.id,
      title: env.title,
      color: env.color ? hexToColor(env.color) : undefined,
      tags: env.tags,
    })
  );
}

export const createWorkspaceSlice: AppSliceCreator<WorkspaceSlice> = (
  set,
  get
) => {
  // Listen on the shared cross-tab channel (`@/stores/workspaceSwitchChannel`).
  // Source-object exclusion suppresses this handler when a post originates
  // from this tab (e.g. the OAuth2 consent page's in-place switch).
  if (!workspaceSwitchListenerRegistered) {
    workspaceSwitchListenerRegistered = true;
    workspaceSwitchChannel.addEventListener("message", (event) => {
      get().recordRecentVisit(
        resolvePath(WORKSPACE_ROUTE_LANDING),
        typeof event.data === "string" ? event.data : undefined
      );
      window.location.href = "/";
    });
  }

  let publishingLicense: Promise<Subscription | undefined> | undefined;
  const bootstrap = createProto(SubscriptionSchema, { plan: PlanType.FREE });
  const policy = () => {
    if (get().subscriptionUnavailable()) return undefined;
    return subscriptionEntitlements(
      get().subscription ?? bootstrap,
      get().isSaaSMode()
    );
  };

  const unknownEnvironment = createUnknownEnvironment();
  const nullEnvironment = createNullEnvironment();
  const environmentFallbacksByName = new Map<string, Environment>();

  const getEnvironmentFallback = (name: string, id: string) => {
    const existing = environmentFallbacksByName.get(name);
    if (existing) return existing;
    const environment = { ...unknownEnvironment, id, name, title: id };
    environmentFallbacksByName.set(name, environment);
    return environment;
  };

  // Both reads must wait for the accepted license and its counts to publish
  // together. A queued read must never follow the user into another workspace.
  const afterLicenseUpload =
    <T>(read: () => Promise<T>) =>
    async () => {
      const { workspaceRevision } = get();
      while (publishingLicense) {
        await publishingLicense;
        if (workspaceRevision !== get().workspaceRevision) return undefined;
      }
      return read();
    };

  const readSubscription = () =>
    subscriptionServiceClientConnect
      .getSubscription(createProto(GetSubscriptionRequestSchema, {}))
      .then((subscription) =>
        !isExpiredSubscription(subscription) &&
        subscriptionEntitlements(subscription, get().isSaaSMode())
          ? subscription
          : undefined
      )
      .catch(() => undefined);

  const refreshServerInfo = afterLicenseUpload(async () => {
    const request = actuatorServiceClientConnect.getActuatorInfo({});
    set({ serverInfoRequest: request });
    try {
      const info = await request;
      if (get().serverInfoRequest === request) {
        set({ serverInfo: info, serverInfoRequest: undefined });
      }
      return info;
    } catch (error) {
      if (get().serverInfoRequest === request) {
        set({ serverInfoRequest: undefined });
      }
      throw error;
    }
  });

  // Persist the ENVIRONMENT setting and re-derive the cached environment list
  // from the server's response.
  const writeEnvironmentSetting = async (
    environments: EnvironmentSetting_Environment[]
  ): Promise<Environment[]> => {
    const response = await get().upsertSetting({
      name: Setting_SettingName.ENVIRONMENT,
      value: createProto(SettingValueSchema, {
        value: {
          case: "environment",
          value: createProto(EnvironmentSettingSchema, { environments }),
        },
      }),
    });
    const next =
      response.value?.value?.case === "environment"
        ? convertEnvironmentList(response.value.value.value.environments)
        : [];
    set({ environmentList: next });
    return next;
  };

  return {
    workspaceList: [],
    workspaceRevision: 0,
    activationRevision: 0,
    environmentList: [],
    settingsByName: {},
    settingRequests: {},
    appFeatures: defaultAppProfile().features,
    purchasePlans: [],

    loadServerInfo: async () => {
      const { serverInfo, serverInfoRequest } = get();
      if (serverInfo) return serverInfo;
      return (serverInfoRequest ?? refreshServerInfo()).catch(() => undefined);
    },

    refreshServerInfo,
    fetchServerInfo: refreshServerInfo,

    loadWorkspace: async () => {
      // Resolve the authenticated user via the cached loader. It returns the
      // existing currentUser when present (login / fetchCurrentUser refresh it
      // on the auth transition), so we must NOT mint a fresh currentUser object
      // here: a raw getCurrentUser() response is a new reference every call,
      // which thrashes effects keyed on `currentUser` (e.g. AuthGate's mount
      // gate) into an unmount/remount fetch loop.
      const user = await get().loadCurrentUser();
      const name =
        user?.workspace ||
        get().currentUser?.workspace ||
        get().serverInfo?.workspace ||
        `${workspaceNamePrefix}-`;
      // Return cached workspace if it matches the current auth context.
      const existing = get().workspace;
      if (existing?.name === name) return existing;
      const pending = get().workspaceRequest;
      if (pending) return pending;
      const request = workspaceServiceClientConnect
        .getWorkspace({ name })
        .then((workspace) => {
          set({ workspace, workspaceRequest: undefined });
          return workspace;
        })
        .catch(() => {
          set({ workspaceRequest: undefined });
          return undefined;
        });
      set({ workspaceRequest: request });
      return request;
    },

    loadWorkspaceList: async () => {
      const resp = await workspaceServiceClientConnect.listWorkspaces({});
      set({ workspaceList: resp.workspaces });
      return resp.workspaces;
    },

    updateWorkspace: async (workspace, updateMask, report) => {
      const updated = await workspaceServiceClientConnect.updateWorkspace(
        createProto(UpdateWorkspaceRequestSchema, {
          workspace,
          updateMask: createProto(FieldMaskSchema, { paths: updateMask }),
        }),
        callOptions(report)
      );
      set((state) => ({
        workspace:
          state.workspace?.name === updated.name ? updated : state.workspace,
        workspaceList: state.workspaceList.map((ws) =>
          ws.name === updated.name ? updated : ws
        ),
      }));
      return updated;
    },

    switchWorkspace: async (
      workspaceName: string,
      redirect: boolean | string = true,
      recordVisit = true
    ) => {
      await authServiceClientConnect.switchWorkspace(
        createProto(SwitchWorkspaceRequestSchema, {
          workspace: workspaceName,
          web: true,
        })
      );
      if (recordVisit) {
        get().recordRecentVisit(
          resolvePath(WORKSPACE_ROUTE_LANDING),
          workspaceName
        );
      }
      publishingLicense = undefined;
      const state = get();
      const cache = resetActivationCache(state.activationRevision);
      set({
        ...cache,
        workspaceRevision: cache.activationRevision,
        serverInfoRequest: undefined,
        subscriptionRequest: undefined,
        // A canceled beforeunload must leave the mounted form intact. Only an
        // in-place switch needs to drop the visible data before the next load.
        ...(redirect
          ? {
              instancesByName: state.instancesByName,
              databasesByName: state.databasesByName,
            }
          : { subscription: undefined, subscriptionReadFailed: false }),
      });
      // Notify other tabs to reload with the new workspace.
      broadcastWorkspaceSwitch(workspaceName);
      if (redirect) {
        window.location.href = redirect === true ? "/" : redirect;
      }
    },

    loadWorkspaceProfile: async (force = false) => {
      const existing = get().workspaceProfile;
      if (!force && existing) return existing;
      const pending = get().workspaceProfileRequest;
      if (!force && pending) return pending;
      // request is captured so .then handlers can identity-check against
      // the latest in-flight request before writing — protects against an
      // older in-flight request resolving after a newer forced reload.
      const request = settingServiceClientConnect
        .getSetting(
          createProto(GetSettingRequestSchema, {
            name: workspaceProfileSettingName,
          })
        )
        .then((setting) => {
          if (get().workspaceProfileRequest !== request) {
            return get().workspaceProfile;
          }
          const settingValue = setting.value?.value;
          const profile =
            settingValue?.case === "workspaceProfile"
              ? settingValue.value
              : createProto(WorkspaceProfileSettingSchema, {});
          set({
            workspaceProfile: profile,
            workspaceProfileRequest: undefined,
            appFeatures: appFeaturesFromDatabaseChangeMode(
              profile.databaseChangeMode
            ),
          });
          return profile;
        })
        .catch(() => {
          if (get().workspaceProfileRequest === request) {
            set({ workspaceProfileRequest: undefined });
          }
          return undefined;
        });
      set({ workspaceProfileRequest: request });
      return request;
    },

    loadEnvironmentList: async (force = false) => {
      const existing = get().environmentList;
      if (!force && existing.length > 0) return existing;
      const pending = get().environmentRequest;
      if (pending) return pending;
      const request = settingServiceClientConnect
        .getSetting(
          createProto(GetSettingRequestSchema, {
            name: environmentSettingName,
          })
        )
        .then((setting) => {
          const settingValue = setting.value?.value;
          const environments =
            settingValue?.case === "environment"
              ? convertEnvironmentList(settingValue.value.environments)
              : [];
          set({ environmentList: environments, environmentRequest: undefined });
          return environments;
        })
        .catch(() => {
          set({ environmentRequest: undefined });
          return [];
        });
      set({ environmentRequest: request });
      return request;
    },

    refreshEnvironmentList: async () => get().loadEnvironmentList(true),

    // Maps a resource name to its environment, falling back to a synthesized
    // entry (id-as-title) for unknown names when `fallback` is set.
    getEnvironmentByName: (name, fallback = true) => {
      if (name === NULL_ENVIRONMENT_NAME) {
        return nullEnvironment;
      }
      const id = getEnvironmentId(name);
      if (!id) {
        return unknownEnvironment;
      }
      const environment =
        get().environmentList.find((e) => e.id === id) ?? unknownEnvironment;
      if (!isValidEnvironmentName(environment.name) && fallback) {
        return getEnvironmentFallback(name, id);
      }
      return environment;
    },

    // General-purpose setting cache keyed by resource name
    // (`settings/{Setting_SettingName}`). Used for AI, workspace profile, etc.
    getSettingByName: (name) => {
      const resourceName = `${settingNamePrefix}${Setting_SettingName[name]}`;
      return get().settingsByName[resourceName];
    },

    setSettingByName: (setting) => {
      set((state) => ({
        settingsByName: {
          ...state.settingsByName,
          [setting.name]: setting,
        },
      }));
    },

    upsertSetting: async ({
      name,
      value,
      validateOnly = false,
      updateMask,
    }) => {
      const response = await settingServiceClientConnect.updateSetting(
        createProto(UpdateSettingRequestSchema, {
          setting: createProto(SettingSchema, {
            name: `${settingNamePrefix}${Setting_SettingName[name]}`,
            value,
          }),
          validateOnly,
          allowMissing: true,
          updateMask,
        })
      );
      get().setSettingByName(response);
      const settingValue = response.value?.value;
      if (
        !validateOnly &&
        name === Setting_SettingName.AI &&
        settingValue?.case === "ai"
      ) {
        set((state) => ({
          serverInfo: state.serverInfo && {
            ...state.serverInfo,
            aiEnabled: settingValue.value.enabled,
            aiSqlReviewEnabled: settingValue.value.sqlReviewEnabled,
          },
        }));
      }
      return response;
    },

    getOrFetchSettingByName: async (name, silent = false) => {
      const resourceName = `${settingNamePrefix}${Setting_SettingName[name]}`;
      const cached = get().settingsByName[resourceName];
      if (cached) return cached;
      const pending = get().settingRequests[resourceName];
      if (pending) return pending;

      const request = settingServiceClientConnect
        .getSetting(
          createProto(GetSettingRequestSchema, { name: resourceName }),
          {
            contextValues: createContextValues().set(silentContextKey, silent),
          }
        )
        .then((response) => {
          set((state) => {
            const { [resourceName]: _, ...settingRequests } =
              state.settingRequests;
            return {
              settingsByName: {
                ...state.settingsByName,
                [response.name]: response,
              },
              settingRequests,
            };
          });
          return response;
        })
        .catch(() => {
          set((state) => {
            const { [resourceName]: _, ...settingRequests } =
              state.settingRequests;
            return { settingRequests };
          });
          return undefined;
        });
      set((state) => ({
        settingRequests: {
          ...state.settingRequests,
          [resourceName]: request,
        },
      }));
      return request;
    },

    subscriptionUnavailable: () =>
      !!get().subscriptionReadFailed &&
      (!get().subscription || get().isExpired()),

    loadSubscription: async () => {
      if (publishingLicense) return publishingLicense;
      const { subscription, subscriptionRequest, subscriptionReadFailed } =
        get();
      // Paid policies omit upgrade targets for granted features. After expiry
      // only a fresh read can tell us the effective policy and its targets.
      if (subscription && !subscriptionReadFailed && !get().isExpired()) {
        return subscription;
      }
      return subscriptionRequest ?? get().refreshSubscription();
    },

    refreshSubscription: afterLicenseUpload(() => {
      const request = readSubscription().then((subscription) => {
        // A workspace switch, upload, or newer refresh supersedes this response.
        if (get().subscriptionRequest !== request) return undefined;
        if (subscription) {
          get().setSubscription(subscription);
        } else {
          set({
            subscriptionRequest: undefined,
            subscriptionReadFailed: true,
          });
        }
        return subscription;
      });
      set({ subscriptionRequest: request });
      return request;
    }),

    startTrial: async () => {
      const { workspaceRevision } = get();
      const subscription = await subscriptionServiceClientConnect.startTrial(
        createProto(StartTrialRequestSchema, {})
      );
      if (workspaceRevision === get().workspaceRevision)
        get().setSubscription(subscription);
      return subscription;
    },

    uploadLicense: async (license) => {
      const { workspaceRevision } = get();
      const subscription = await subscriptionServiceClientConnect.uploadLicense(
        createProto(UploadLicenseRequestSchema, { license })
      );
      if (workspaceRevision !== get().workspaceRevision) return subscription;

      // A license can change which instances count as activated. Publish its
      // limits and counts together without treating a failed read as a failed upload.
      const serverInfoRequest = actuatorServiceClientConnect
        .getActuatorInfo({}, callOptions({ byCaller: true }))
        .catch(() => undefined);
      const publish = serverInfoRequest.then((serverInfo) => {
        if (publishingLicense !== publish) return undefined;
        publishingLicense = undefined;
        set((state) => ({
          ...subscriptionState(state, subscription),
          serverInfo: serverInfo ?? state.serverInfo,
          serverInfoRequest: undefined,
        }));
        return subscription;
      });
      publishingLicense = publish;
      set({ serverInfoRequest, subscriptionRequest: undefined });
      await publish;
      return subscription;
    },

    currentPlan: () => {
      return get().subscription?.plan ?? PlanType.FREE;
    },

    isFreePlan: () => get().currentPlan() === PlanType.FREE,

    isTrialing: () => Boolean(get().subscription?.trialing),

    canStartTrial: () =>
      get().isSaaSMode() &&
      !!get().subscription &&
      get().isFreePlan() &&
      !get().isTrialing(),

    isExpired: () => isExpiredSubscription(get().subscription),

    daysBeforeExpire: () => {
      const subscription = get().subscription;
      if (!subscription?.expiresTime || get().isFreePlan()) {
        return -1;
      }
      return Math.max(
        dayjs(getDateForPbTimestampProtoEs(subscription.expiresTime)).diff(
          new Date(),
          "day"
        ),
        0
      );
    },

    trialingDays: () => trialingDays,

    showTrial: () => {
      if (!isSelfHostLicense()) {
        return false;
      }
      return !get().subscription || get().isFreePlan();
    },

    expireAt: () => {
      const subscription = get().subscription;
      if (!subscription?.expiresTime || get().isFreePlan()) {
        return "";
      }
      return formatAbsoluteDateTime(
        getTimeForPbTimestampProtoEs(subscription.expiresTime)
      );
    },

    instanceCountLimit: () => effectiveLimit(policy()?.maximumInstanceCount),

    userCountLimit: () => effectiveLimit(policy()?.maximumSeatCount),

    instanceLicenseCount: () =>
      effectiveLimit(policy()?.maximumActiveInstanceCount),

    hasUnifiedInstanceLicense: () => hasUnifiedLicense(policy()),

    hasSplitInstanceLicense: () =>
      policy()?.requiresInstanceActivation ?? false,

    hasFeature: (feature) => get().hasInstanceFeature(feature),

    hasInstanceFeature: (feature, instance) =>
      !get().isExpired() &&
      featureDecision(policy(), feature, instance?.activation) === "AVAILABLE",

    instanceMissingLicense: (feature, instance) =>
      !get().isExpired() &&
      featureDecision(policy(), feature, instance?.activation) ===
        "ACTIVATION_REQUIRED",

    getMinimumRequiredPlan: (...features) => minimumPlan(policy(), ...features),

    isSaaSMode: () => get().serverInfo?.saas ?? false,

    workspaceResourceName: () =>
      get().serverInfo?.workspace ?? get().authenticationInfo?.workspace ?? "",

    externalUrl: () => get().serverInfo?.externalUrl ?? "",

    needConfigureExternalUrl: () => {
      const serverInfo = get().serverInfo;
      if (!serverInfo) return false;
      const url = serverInfo.externalUrl ?? "";
      return url === "" || url === externalUrlPlaceholder;
    },

    version: () => get().serverInfo?.version ?? "",

    changelogURL: () => {
      const version = semver.valid(get().serverInfo?.version);
      if (!version) return "";
      return `https://docs.bytebase.com/changelog/bytebase-${version
        .split(".")
        .join("-")}/`;
    },

    activatedInstanceCount: () => get().serverInfo?.activatedInstanceCount ?? 0,

    totalInstanceCount: () => get().serverInfo?.totalInstanceCount ?? 0,

    userCountInIam: () => get().serverInfo?.userCountInIam ?? 0,

    activeVcsUserCount: () => get().serverInfo?.activeVcsUserCount ?? 0,

    enableOnboarding: () => {
      const currentUserName = get().currentUser?.name;
      return (
        get().userCountInIam() === 1 &&
        get().workspacePolicy !== undefined &&
        !!currentUserName &&
        get()
          .getWorkspaceRolesByName(currentUserName)
          .has(PresetRoleType.WORKSPACE_ADMIN)
      );
    },

    workspaceSetupGuideEnabled: (allowMultipleMembers = false) => {
      const currentUserName = get().currentUser?.name;
      return (
        !get().appFeatures["bb.feature.hide-quick-start"] &&
        get().workspacePolicy !== undefined &&
        (get().userCountInIam() === 1 || allowMultipleMembers) &&
        !!currentUserName &&
        get()
          .getWorkspaceRolesByName(currentUserName)
          .has(PresetRoleType.WORKSPACE_ADMIN)
      );
    },

    // Always returns a profile (never undefined) so consumers can read fields
    // without null checks. Reactive via Zustand's selector re-run.
    getWorkspaceProfile: () =>
      get().workspaceProfile ?? EMPTY_WORKSPACE_PROFILE,

    classification: () => {
      const setting =
        get().settingsByName[
          `${settingNamePrefix}${
            Setting_SettingName[Setting_SettingName.DATA_CLASSIFICATION]
          }`
        ];
      const value = setting?.value?.value;
      if (value?.case === "dataClassification") {
        return value.value.configs;
      }
      return [] as DataClassificationSetting_DataClassificationConfig[];
    },

    getProjectClassification: (classificationId) =>
      get()
        .classification()
        .find((config) => config.id === classificationId),

    updateWorkspaceProfile: async ({ payload, updateMask }) => {
      const base =
        get().workspaceProfile ??
        createProto(WorkspaceProfileSettingSchema, {});
      const profile = { ...base, ...payload };
      await get().upsertSetting({
        name: Setting_SettingName.WORKSPACE_PROFILE,
        value: createProto(SettingValueSchema, {
          value: { case: "workspaceProfile", value: profile },
        }),
        updateMask,
      });
      set({
        workspaceProfile: profile,
        appFeatures: appFeaturesFromDatabaseChangeMode(
          profile.databaseChangeMode
        ),
      });
      // Refresh the latest server info.
      await get().fetchServerInfo();
    },

    fetchEnvironments: async (force = false) => {
      await get().loadEnvironmentList(force);
    },

    createEnvironment: async (environment) => {
      const next = await writeEnvironmentSetting([
        ...convertEnvironmentsToSetting(get().environmentList),
        createProto(EnvironmentSetting_EnvironmentSchema, {
          name: "",
          id: environment.id ?? "",
          title: environment.title ?? "",
          color: environment.color ? hexToColor(environment.color) : undefined,
          tags: environment.tags ?? {},
        }),
      ]);
      const created = next.find((e) => e.id === (environment.id ?? ""));
      if (!created) {
        throw new Error(`environment with id ${environment.id} not found`);
      }
      return created;
    },

    updateEnvironment: async (update) => {
      const next = await writeEnvironmentSetting(
        convertEnvironmentsToSetting(
          get().environmentList.map((environment) =>
            environment.id === update.id
              ? {
                  ...environment,
                  title: update.title ?? environment.title,
                  color: update.color ?? environment.color,
                  tags: update.tags ?? environment.tags,
                  order: update.order ?? environment.order,
                }
              : environment
          )
        )
      );
      const updated = next.find((e) => e.id === update.id);
      if (!updated) {
        throw new Error(`environment with id ${update.id} not found`);
      }
      return updated;
    },

    deleteEnvironment: async (name) => {
      const id = getEnvironmentId(name);
      await writeEnvironmentSetting(
        convertEnvironmentsToSetting(
          get().environmentList.filter((environment) => environment.id !== id)
        )
      );
    },

    reorderEnvironmentList: async (orderedEnvironmentList) =>
      writeEnvironmentSetting(
        convertEnvironmentsToSetting(orderedEnvironmentList)
      ),

    setSubscription: (subscription) =>
      set((state) => subscriptionState(state, subscription)),

    pollSubscriptionUntil: async (predicate, options = {}) => {
      const { workspaceRevision } = get();
      const { timeoutMs = 60_000, intervalMs = 2_000, signal } = options;
      const deadline = Date.now() + timeoutMs;
      while (Date.now() < deadline) {
        if (signal?.aborted || workspaceRevision !== get().workspaceRevision)
          return undefined;
        const sub = await readSubscription();
        if (signal?.aborted || workspaceRevision !== get().workspaceRevision)
          return undefined;
        if (sub && predicate(sub)) {
          get().setSubscription(sub);
          return sub;
        }
        await new Promise((r) => setTimeout(r, intervalMs));
      }
      return undefined;
    },

    createPurchase: async (plan, interval, seats) => {
      const response = await subscriptionServiceClientConnect.createPurchase(
        createProto(CreatePurchaseRequestSchema, { plan, interval, seats })
      );
      return response.paymentUrl;
    },

    updatePurchase: async (plan, interval, seats, etag) => {
      const response = await subscriptionServiceClientConnect.updatePurchase(
        createProto(UpdatePurchaseRequestSchema, {
          plan,
          interval,
          seats,
          etag,
        })
      );
      return response.paymentUrl;
    },

    cancelPurchase: async (feedback, comment) => {
      await subscriptionServiceClientConnect.cancelPurchase(
        createProto(CancelPurchaseRequestSchema, { feedback, comment })
      );
      await get().refreshSubscription();
    },

    fetchPaymentInfo: async () => {
      try {
        const info = await subscriptionServiceClientConnect.getPaymentInfo(
          createProto(GetPaymentInfoRequestSchema, {})
        );
        set({ paymentInfo: info });
        return info;
      } catch (e) {
        console.error(e);
        return undefined;
      }
    },

    verifyCheckoutSession: async (sessionId) => {
      const response =
        await subscriptionServiceClientConnect.verifyCheckoutSession(
          createProto(VerifyCheckoutSessionRequestSchema, { sessionId })
        );
      return response.status;
    },

    fetchPurchasePlans: async () => {
      try {
        const response =
          await subscriptionServiceClientConnect.listPurchasePlans(
            createProto(ListPurchasePlansRequestSchema, {})
          );
        set({ purchasePlans: response.plans });
        return response.plans;
      } catch (e) {
        console.error(e);
        return undefined;
      }
    },
  };
};
