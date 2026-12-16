import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useShallow } from "zustand/react/shallow";
import { isConnectAlreadyExists, useAppStore } from "@/stores/app";
import type { Permission } from "@/types/iam/permission";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import type { PlanFeature } from "@/types/proto-es/v1/subscription_service_pb";
import { resolveEnvironment } from "@/types/v1/environment";
import { unknownUser } from "@/types/v1/user";

export { isConnectAlreadyExists };

export function useOptionalCurrentUser() {
  const user = useAppStore((state) => state.currentUser);
  const loadCurrentUser = useAppStore((state) => state.loadCurrentUser);
  useEffect(() => {
    void loadCurrentUser();
  }, [loadCurrentUser]);
  return user;
}

export function useCurrentUser() {
  const user = useOptionalCurrentUser();
  // Stabilize the fallback identity: a fresh unknownUser() each render would
  // change identity while the user is unresolved, retriggering identity-keyed
  // effects in callers (e.g. AccountSettingsPage, TwoFactorSetupPage) and
  // risking a render loop.
  return useMemo(() => user ?? unknownUser(), [user]);
}

export function useWorkspace() {
  const workspace = useAppStore((state) => state.workspace);
  const loadWorkspace = useAppStore((state) => state.loadWorkspace);
  useEffect(() => {
    void loadWorkspace();
  }, [loadWorkspace]);
  return workspace;
}

export function useWorkspaceList() {
  const workspaceList = useAppStore((state) => state.workspaceList);
  const loadWorkspaceList = useAppStore((state) => state.loadWorkspaceList);
  useEffect(() => {
    void loadWorkspaceList();
  }, [loadWorkspaceList]);
  return workspaceList;
}

export function useSwitchWorkspace() {
  return useAppStore((state) => state.switchWorkspace);
}

export function useSubscription() {
  const subscription = useAppStore((state) => state.subscription);
  const isSaaSMode = useAppStore((state) => state.isSaaSMode());
  const loadSubscription = useAppStore((state) => state.loadSubscription);
  const uploadLicense = useAppStore((state) => state.uploadLicense);
  useEffect(() => {
    void loadSubscription();
  }, [loadSubscription]);
  return { subscription, uploadLicense, isSaaSMode };
}

export function useSubscriptionState() {
  const subscription = useAppStore((state) => state.subscription);
  const loadSubscription = useAppStore((state) => state.loadSubscription);
  const uploadLicense = useAppStore((state) => state.uploadLicense);
  const currentPlan = useAppStore((state) => state.currentPlan());
  const isFreePlan = useAppStore((state) => state.isFreePlan());
  const isTrialing = useAppStore((state) => state.isTrialing());
  const canStartTrial = useAppStore((state) => state.canStartTrial());
  const startTrial = useAppStore((state) => state.startTrial);
  const isExpired = useAppStore((state) => state.isExpired());
  const daysBeforeExpire = useAppStore((state) => state.daysBeforeExpire());
  const trialingDays = useAppStore((state) => state.trialingDays());
  const showTrial = useAppStore((state) => state.showTrial());
  const expireAt = useAppStore((state) => state.expireAt());
  const instanceCountLimit = useAppStore((state) => state.instanceCountLimit());
  const userCountLimit = useAppStore((state) => state.userCountLimit());
  const instanceLicenseCount = useAppStore((state) =>
    state.instanceLicenseCount()
  );
  const hasUnifiedInstanceLicense = useAppStore((state) =>
    state.hasUnifiedInstanceLicense()
  );
  useEffect(() => {
    void loadSubscription();
  }, [loadSubscription]);
  return {
    subscription,
    uploadLicense,
    currentPlan,
    isFreePlan,
    isTrialing,
    canStartTrial,
    startTrial,
    isExpired,
    daysBeforeExpire,
    trialingDays,
    showTrial,
    expireAt,
    instanceCountLimit,
    userCountLimit,
    instanceLicenseCount,
    hasUnifiedInstanceLicense,
  };
}

export function useServerInfo() {
  const serverInfo = useAppStore((state) => state.serverInfo);
  const loadServerInfo = useAppStore((state) => state.loadServerInfo);
  useEffect(() => {
    void loadServerInfo();
  }, [loadServerInfo]);
  return serverInfo;
}

export function useServerState() {
  const serverInfo = useAppStore((state) => state.serverInfo);
  const loadServerInfo = useAppStore((state) => state.loadServerInfo);
  const isSaaSMode = useAppStore((state) => state.isSaaSMode());
  const workspaceResourceName = useAppStore((state) =>
    state.workspaceResourceName()
  );
  const externalUrl = useAppStore((state) => state.externalUrl());
  const needConfigureExternalUrl = useAppStore((state) =>
    state.needConfigureExternalUrl()
  );
  const version = useAppStore((state) => state.version());
  const changelogURL = useAppStore((state) => state.changelogURL());
  const activatedInstanceCount = useAppStore((state) =>
    state.activatedInstanceCount()
  );
  const totalInstanceCount = useAppStore((state) => state.totalInstanceCount());
  const userCountInIam = useAppStore((state) => state.userCountInIam());
  const activeVcsUserCount = useAppStore((state) => state.activeVcsUserCount());
  useEffect(() => {
    void loadServerInfo();
  }, [loadServerInfo]);
  return {
    serverInfo,
    isSaaSMode,
    workspaceResourceName,
    externalUrl,
    needConfigureExternalUrl,
    version,
    changelogURL,
    activatedInstanceCount,
    totalInstanceCount,
    userCountInIam,
    activeVcsUserCount,
  };
}

export function useWorkspaceResourceName() {
  return useServerState().workspaceResourceName;
}

export function useIsSaaSMode() {
  return useServerInfo()?.saas ?? false;
}

export function useWorkspaceProfile() {
  const workspaceProfile = useAppStore((state) => state.workspaceProfile);
  const loadWorkspaceProfile = useAppStore(
    (state) => state.loadWorkspaceProfile
  );
  useEffect(() => {
    void loadWorkspaceProfile();
  }, [loadWorkspaceProfile]);
  return workspaceProfile;
}

export function useEnvironmentList() {
  const environmentList = useAppStore((state) => state.environmentList);
  const loadEnvironmentList = useAppStore((state) => state.loadEnvironmentList);
  useEffect(() => {
    void loadEnvironmentList();
  }, [loadEnvironmentList]);
  return environmentList;
}

export function useEnvironment(name: string | undefined) {
  const environmentList = useEnvironmentList();
  return useMemo(
    () => resolveEnvironment(name ?? "", environmentList),
    [environmentList, name]
  );
}

export function usePlanFeature(feature: PlanFeature) {
  const loadSubscription = useAppStore((state) => state.loadSubscription);
  const hasFeature = useAppStore((state) => state.hasFeature(feature));
  useEffect(() => {
    void loadSubscription();
  }, [loadSubscription]);
  return hasFeature;
}

export function useWorkspacePermission(permission: Permission) {
  const allowed = useAppStore((state) =>
    state.hasWorkspacePermission(permission)
  );
  const loadWorkspacePermissionState = useAppStore(
    (state) => state.loadWorkspacePermissionState
  );
  useEffect(() => {
    void loadWorkspacePermissionState();
  }, [loadWorkspacePermissionState]);
  return allowed;
}

export function useProject(name: string | undefined) {
  const project = useAppStore((state) =>
    name ? state.projectsByName[name] : undefined
  );
  const fetchProject = useAppStore((state) => state.fetchProject);
  useEffect(() => {
    if (name) {
      void fetchProject(name);
    }
  }, [fetchProject, name]);
  return project;
}

export function useUserByIdentifier(identifier: string | undefined) {
  return useAppStore((state) =>
    identifier ? state.getUserByIdentifier(identifier) : undefined
  );
}

export function useReleaseByName(name: string | undefined) {
  return useAppStore((state) =>
    name ? state.getReleaseByName(name) : undefined
  );
}

export function useRevisionByName(name: string | undefined) {
  return useAppStore((state) =>
    name ? state.getRevisionByName(name) : undefined
  );
}

export function useIdentityProviderList() {
  return useAppStore(useShallow((state) => state.identityProviderList()));
}

export function useProjectList(
  query: string,
  { excludeDefault = true }: { excludeDefault?: boolean } = {}
) {
  const searchProjects = useAppStore((state) => state.searchProjects);
  const [projects, setProjects] = useState<Project[]>([]);
  const [pageToken, setPageToken] = useState("");
  const pageTokenRef = useRef("");
  const [isLoading, setIsLoading] = useState(true);
  const [isFetchingMore, setIsFetchingMore] = useState(false);
  const requestIdRef = useRef(0);
  const [pageSize, setPageSize] = useState(() => {
    const value = Number(localStorage.getItem("bb.project-switch.page-size"));
    return [50, 100, 200, 500].includes(value) ? value : 50;
  });

  const fetchPage = useCallback(
    async (mode: "refresh" | "append") => {
      if (mode === "refresh") {
        setIsLoading(true);
      } else {
        setIsFetchingMore(true);
      }
      const requestId = ++requestIdRef.current;
      try {
        const response = await searchProjects({
          pageSize,
          pageToken: mode === "refresh" ? "" : pageTokenRef.current,
          query,
          excludeDefault,
        });
        if (requestId !== requestIdRef.current) {
          return;
        }
        pageTokenRef.current = response.nextPageToken ?? "";
        setPageToken(response.nextPageToken ?? "");
        setProjects((previous) =>
          mode === "refresh"
            ? response.projects
            : [...previous, ...response.projects]
        );
      } finally {
        if (requestId === requestIdRef.current) {
          if (mode === "refresh") {
            setIsLoading(false);
          } else {
            setIsFetchingMore(false);
          }
        }
      }
    },
    [excludeDefault, pageSize, query, searchProjects]
  );

  useEffect(() => {
    void fetchPage("refresh");
  }, [fetchPage]);

  const onPageSizeChange = useCallback((next: number) => {
    localStorage.setItem("bb.project-switch.page-size", String(next));
    setPageSize(next);
  }, []);

  return {
    projects,
    isLoading,
    isFetchingMore,
    hasMore: Boolean(pageToken),
    loadMore: () => void fetchPage("append"),
    pageSize,
    pageSizeOptions: [50, 100, 200, 500],
    onPageSizeChange,
  };
}

export function useRecentVisit() {
  useOptionalCurrentUser();
  const recordRecentVisit = useAppStore((state) => state.recordRecentVisit);
  const removeRecentVisit = useAppStore((state) => state.removeRecentVisit);
  return {
    record: recordRecentVisit,
    remove: removeRecentVisit,
  };
}

export function useNotify() {
  return useAppStore((state) => state.notify);
}

export function useWorkspaceSetupGuideResume() {
  return useAppStore((state) => state.resumeWorkspaceSetupGuide);
}

export function useIntroStateByKey(key: string) {
  const introStateVersion = useAppStore((state) => state.introStateVersion);
  const getIntroStateByKey = useAppStore((state) => state.getIntroStateByKey);

  return useMemo(
    () => getIntroStateByKey(key),
    [getIntroStateByKey, introStateVersion, key]
  );
}

export function useCreateProject() {
  const createProject = useAppStore((state) => state.createProject);
  const setRecentProject = useAppStore((state) => state.setRecentProject);
  return {
    createProject,
    setRecentProject,
  };
}
