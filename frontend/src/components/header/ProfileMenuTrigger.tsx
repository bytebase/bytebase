import {
  ArrowLeft,
  ArrowLeftRight,
  ArrowUpRight,
  Check,
  ChevronRight,
  Compass,
  CreditCard,
  Ellipsis,
  Globe,
  Inbox,
  LogOut,
  MessagesSquare,
  SquareTerminal,
} from "lucide-react";
import { useContext, useLayoutEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { createBehaviorMetric } from "@/app/analytics/behavior";
import { behaviorAnalytics } from "@/app/analytics/provider";
import { DashboardSwitchContext } from "@/app/dashboard-shell";
import {
  ACCOUNT_ROUTE,
  isSqlEditorRouteName,
  useCurrentRoute,
  useNavigate,
  WORKSPACE_ROUTE_LANDING,
  WORKSPACE_ROUTE_MY_ISSUES,
} from "@/app/router";
import { RouterLink } from "@/components/RouterLink";
import { SQLEditorButton } from "@/components/SQLEditorButton";
import { UserAvatar } from "@/components/UserAvatar";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuSubmenu,
  DropdownMenuSubmenuContent,
  DropdownMenuSubmenuTrigger,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import { Separator } from "@/components/ui/separator";
import { BlockTooltip } from "@/components/ui/tooltip";
import {
  useIntroStateByKey,
  useOptionalCurrentUser,
  useSubscription,
  useWorkspace,
  useWorkspaceList,
  useWorkspaceSetupGuideResume,
} from "@/hooks/useAppState";
import { cn } from "@/lib/utils";
import { guideCompletionAcknowledgedKey } from "@/modules/workspace-setup-guide/progress";
import { getGuideJourney } from "@/modules/workspace-setup-guide/scenarios";
import {
  readGuideWorkspaceUsage,
  readSelectedGuideScenarioId,
} from "@/modules/workspace-setup-guide/selection";
import { useAppStore } from "@/stores/app";
import { BASIC_WORKSPACE_PERMISSIONS } from "@/types/iam";
import { planTitleKey } from "@/types/plan";
import { PlanType } from "@/types/proto-es/v1/subscription_service_pb";
import { STORAGE_KEY_MY_ISSUES_TAB } from "@/utils/storage-keys";
import { isDev } from "@/utils/util";
import { HEADER_LANGUAGE_OPTIONS, setAppLocale } from "./common";
import { VersionMenuItem } from "./VersionMenuItem";

// The shared menu row has an unlayered StyleX minimum height.
const phoneMenuTargets = "max-md:[&_[role=menuitem]]:min-h-11!";

export interface ProfileMenuProps {
  sidebar?: boolean;
  onSwitchWorkspace?: (
    name: string,
    event: React.MouseEvent<HTMLElement>
  ) => void;
  size?: "small" | "medium";
  link?: boolean;
  onOpenChange?: (open: boolean) => void;
}

export function ProfileMenuTrigger({
  sidebar = false,
  onSwitchWorkspace,
  size = "medium",
  link = true,
  onOpenChange,
}: ProfileMenuProps) {
  const { t, i18n } = useTranslation();
  const currentUser = useOptionalCurrentUser();
  const { subscription, uploadLicense, isSaaSMode } = useSubscription();
  const workspace = useWorkspace();
  const dashboard = useContext(DashboardSwitchContext);
  const workspaces = useWorkspaceList();
  const canOpenHome = useAppStore((s) =>
    BASIC_WORKSPACE_PERMISSIONS.every((p) => s.hasWorkspacePermission(p))
  );
  const [choosing, setChoosing] = useState(false);
  const backRef = useRef<HTMLDivElement>(null);
  const switchRef = useRef<HTMLDivElement>(null);
  const returning = useRef(false);
  const back = () => {
    returning.current = true;
    setChoosing(false);
  };
  useLayoutEffect(() => {
    if (choosing) backRef.current?.focus();
    else if (returning.current) switchRef.current?.focus();
    returning.current = false;
  }, [choosing]);
  const route = useCurrentRoute();
  const navigate = useNavigate();
  const resumeWorkspaceSetupGuide = useWorkspaceSetupGuideResume();
  const scenarioId = readSelectedGuideScenarioId();
  const workspaceUsage = readGuideWorkspaceUsage();
  const journey = getGuideJourney(scenarioId, workspaceUsage);
  const completionAcknowledged = useIntroStateByKey(
    guideCompletionAcknowledgedKey(journey.id)
  );
  const allowMultipleMembers =
    workspaceUsage === "team" && !completionAcknowledged;
  const workspaceSetupGuideEnabled = useAppStore((state) =>
    state.workspaceSetupGuideEnabled(allowMultipleMembers)
  );
  const currentPlan = subscription?.plan ?? PlanType.FREE;
  const devLicenseOptions = [
    {
      label: t(planTitleKey(PlanType.FREE, isSaaSMode) ?? "common.unknown"),
      value: "",
      plan: PlanType.FREE,
    },
    {
      label: t(planTitleKey(PlanType.TEAM, isSaaSMode) ?? "common.unknown"),
      value: import.meta.env.BB_DEV_TEAM_LICENSE as string,
      plan: PlanType.TEAM,
    },
    {
      label: t("subscription.plan.enterprise.title"),
      value: import.meta.env.BB_DEV_ENTERPRISE_LICENSE as string,
      plan: PlanType.ENTERPRISE,
    },
  ];
  const customLogo = sidebar ? "" : (workspace?.logo ?? "");
  const profileLinesRef = useRef<HTMLDivElement>(null);
  const [open, setMenuOpen] = useState(false);
  const setOpen = (next: boolean) => {
    if (!next) setChoosing(false);
    setMenuOpen(next);
    onOpenChange?.(next);
  };

  const wrapperClass = useMemo(() => {
    if (!customLogo) {
      return "flex items-center justify-center rounded-full bg-control-bg";
    }
    return size === "small"
      ? "flex items-center justify-center rounded-full bg-control-bg md:px-1 md:py-0.5"
      : "flex items-center justify-center rounded-full bg-control-bg md:px-2 md:py-1.5";
  }, [customLogo, size]);

  const logoClass = size === "small" ? "mr-2" : "mr-4";

  const isInSQLEditor = isSqlEditorRouteName(route.name);
  const workspaceTitle = workspace?.title?.trim() || workspace?.name;
  const linkWorkspace = canOpenHome && route.name !== WORKSPACE_ROUTE_LANDING;
  const currentPlanKey = planTitleKey(currentPlan, isSaaSMode);
  const currentPlanLabel = currentPlanKey ? t(currentPlanKey) : undefined;
  const workspaceIdentity = (
    <div className="min-w-0 flex-1 whitespace-normal wrap-anywhere">
      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-xs text-control-light">
          {t("common.current-workspace")}
        </span>
        {currentPlanLabel && <Badge size="xs">{currentPlanLabel}</Badge>}
      </div>
      <div className="text-sm font-medium text-main">{workspaceTitle}</div>
    </div>
  );
  const showSwitch =
    workspaces.length > 1 && !!(dashboard || onSwitchWorkspace);

  const handleProfileNavigate = () => {
    if (!link) return;
    setOpen(false);
    void navigate.push({ name: ACCOUNT_ROUTE });
  };

  const switchPlan = (license: string) => {
    void uploadLicense(license);
    setOpen(false);
  };

  return (
    <div className={sidebar ? "shrink-0" : wrapperClass}>
      {customLogo ? (
        <img
          src={customLogo}
          alt={t("settings.general.workspace.logo")}
          className={`ml-1 hidden h-6 bg-center bg-no-repeat object-contain md:block ${logoClass}`}
        />
      ) : null}

      <DropdownMenu
        open={open}
        onOpenChange={(next, details) => {
          if (!next && choosing && details.reason === "escape-key") {
            details.cancel();
            back();
            return;
          }
          setOpen(next);
        }}
      >
        <DropdownMenuTrigger
          render={
            <Button
              appearance="secondary"
              size="xs"
              type="button"
              aria-label={
                sidebar
                  ? currentUser?.title ||
                    currentUser?.email ||
                    t("settings.account.self")
                  : undefined
              }
              className={
                sidebar
                  ? "h-auto min-h-11 w-full justify-start gap-2 px-2 text-sm font-normal hover:bg-link-hover"
                  : "h-auto rounded-full p-0 max-md:min-h-11 max-md:min-w-11"
              }
            />
          }
        >
          <UserAvatar
            size="sm"
            className="cursor-pointer"
            title={currentUser?.title || currentUser?.email || ""}
          />
          {sidebar && (
            <>
              <span className="min-w-0 flex-1 text-left">
                <span className="block truncate">
                  {currentUser?.title || currentUser?.email}
                </span>
                <span
                  className="block truncate text-xs text-control-light"
                  title={workspace?.title}
                >
                  {workspace?.title}
                </span>
              </span>
              <Ellipsis className="size-4 shrink-0" />
            </>
          )}
        </DropdownMenuTrigger>

        <DropdownMenuContent
          align={sidebar ? "start" : "end"}
          className={cn(
            "w-60 max-w-[calc(100vw-1rem)] max-h-[var(--available-height)] overflow-y-auto p-1",
            phoneMenuTargets
          )}
        >
          {choosing ? (
            <>
              <DropdownMenuItem
                ref={backRef}
                closeOnClick={false}
                onClick={back}
              >
                <ArrowLeft className="size-4" aria-hidden="true" />
                {t("common.back")}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              {workspaces.map((ws) => {
                const current = ws.name === workspace?.name;
                return (
                  <DropdownMenuItem
                    key={ws.name}
                    aria-current={current || undefined}
                    closeOnClick={!current}
                    onClick={(event) => {
                      if (current) back();
                      else if (onSwitchWorkspace)
                        onSwitchWorkspace(ws.name, event);
                      else dashboard?.requestSwitch(ws.name);
                    }}
                  >
                    <span className="min-w-0 whitespace-normal wrap-anywhere">
                      {ws.title || ws.name}
                      <span className="block font-mono text-xs text-control-light">
                        {ws.name}
                      </span>
                    </span>
                    {current && (
                      <Check
                        aria-hidden="true"
                        className="ml-auto size-4 shrink-0 text-accent"
                      />
                    )}
                  </DropdownMenuItem>
                );
              })}
            </>
          ) : (
            <>
              <BlockTooltip
                side="left"
                onOpenChange={(nextOpen, details) => {
                  if (!nextOpen) return;
                  const lines = Array.from(
                    profileLinesRef.current?.children ?? []
                  );
                  if (
                    lines.every((line) => line.scrollWidth <= line.clientWidth)
                  ) {
                    details.cancel();
                  }
                }}
                content={
                  <>
                    <div>{currentUser?.title}</div>
                    <div>{currentUser?.email}</div>
                  </>
                }
                popupClassName="whitespace-normal wrap-anywhere"
                render={
                  <DropdownMenuItem
                    className="w-full py-1.5"
                    onClick={handleProfileNavigate}
                  />
                }
              >
                <div
                  ref={profileLinesRef}
                  className="min-w-0 flex-1 text-left whitespace-normal wrap-anywhere"
                >
                  <p className="text-sm font-medium text-main sm:truncate">
                    {currentUser?.title}
                  </p>
                  <p className="text-xs text-control-light sm:truncate">
                    {currentUser?.email}
                  </p>
                </div>
              </BlockTooltip>

              <DropdownMenuItem
                aria-current={
                  !isInSQLEditor && route.name === WORKSPACE_ROUTE_MY_ISSUES
                    ? "page"
                    : undefined
                }
                render={
                  <RouterLink
                    to={{ name: WORKSPACE_ROUTE_MY_ISSUES }}
                    sidebarVisit={!isInSQLEditor}
                    target={isInSQLEditor ? "_blank" : undefined}
                    rel={isInSQLEditor ? "noopener noreferrer" : undefined}
                    aria-description={
                      isInSQLEditor
                        ? t("sql-editor.open-in-new-tab")
                        : undefined
                    }
                    onClick={() => {
                      setOpen(false);
                      try {
                        localStorage.setItem(
                          STORAGE_KEY_MY_ISSUES_TAB,
                          uuidv4()
                        );
                      } catch {
                        // Navigation does not depend on storage access.
                      }
                    }}
                  >
                    <Inbox
                      className="size-4 shrink-0 text-control-light"
                      aria-hidden="true"
                    />
                    <span className="min-w-0 flex-1 truncate">
                      {t("issue.my-issues")}
                    </span>
                    {isInSQLEditor && (
                      <ArrowUpRight
                        className="ml-auto size-3.5 shrink-0 text-control-light"
                        aria-hidden="true"
                      />
                    )}
                  </RouterLink>
                }
              />

              <DropdownMenuSeparator />

              {(workspaceTitle || showSwitch) && (
                <>
                  <div className="flex items-center gap-1">
                    {workspaceTitle &&
                      (linkWorkspace ? (
                        <DropdownMenuItem
                          className="w-auto! min-w-0 flex-1 py-1.5"
                          render={
                            <RouterLink
                              to={{ name: WORKSPACE_ROUTE_LANDING }}
                              target={isInSQLEditor ? "_blank" : undefined}
                              rel={
                                isInSQLEditor
                                  ? "noopener noreferrer"
                                  : undefined
                              }
                              aria-label={workspaceTitle}
                              aria-description={
                                isInSQLEditor
                                  ? t("sql-editor.open-in-new-tab")
                                  : t("common.workspace-home")
                              }
                            >
                              {workspaceIdentity}
                              {isInSQLEditor && (
                                <ArrowUpRight
                                  className="size-3.5 shrink-0 text-control-light"
                                  aria-hidden="true"
                                />
                              )}
                            </RouterLink>
                          }
                        />
                      ) : (
                        <div className="min-w-0 flex-1 px-2 py-1.5">
                          {workspaceIdentity}
                        </div>
                      ))}
                    {showSwitch && (
                      <>
                        {workspaceTitle && (
                          <Separator
                            orientation="vertical"
                            className="h-6 shrink-0"
                          />
                        )}
                        <BlockTooltip
                          content={t("common.switch-workspace")}
                          render={
                            <DropdownMenuItem
                              ref={switchRef}
                              closeOnClick={false}
                              aria-label={t("common.switch-workspace")}
                              className="size-8! shrink-0 justify-center p-0! text-control-light hover:text-main max-md:min-h-11! max-md:min-w-11!"
                              onClick={() => setChoosing(true)}
                            />
                          }
                        >
                          <ArrowLeftRight
                            className="size-4"
                            aria-hidden="true"
                          />
                        </BlockTooltip>
                      </>
                    )}
                  </div>
                  <DropdownMenuSeparator />
                </>
              )}
              <DropdownMenuSubmenu>
                <DropdownMenuSubmenuTrigger>
                  <Globe
                    className="size-4 shrink-0 text-control-light"
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1 truncate">
                    {t("common.language")}
                  </span>
                  <ChevronRight
                    className="size-4 shrink-0 text-control-light"
                    aria-hidden="true"
                  />
                </DropdownMenuSubmenuTrigger>
                <DropdownMenuSubmenuContent
                  className={cn("w-48", phoneMenuTargets)}
                >
                  <RadioGroup
                    className="flex-col items-stretch gap-0"
                    value={i18n.language}
                    onValueChange={(value) => {
                      setAppLocale(String(value));
                      setOpen(false);
                    }}
                  >
                    {HEADER_LANGUAGE_OPTIONS.map((item) => (
                      <DropdownMenuItem
                        key={item.value}
                        className={
                          item.value === i18n.language ? "bg-control-bg" : ""
                        }
                        onClick={() => {
                          setAppLocale(item.value);
                          setOpen(false);
                        }}
                      >
                        <RadioGroupItem value={item.value}>
                          {item.label}
                        </RadioGroupItem>
                      </DropdownMenuItem>
                    ))}
                  </RadioGroup>
                </DropdownMenuSubmenuContent>
              </DropdownMenuSubmenu>

              {isDev() ? (
                <DropdownMenuSubmenu>
                  <DropdownMenuSubmenuTrigger>
                    <CreditCard
                      className="size-4 shrink-0 text-control-light"
                      aria-hidden="true"
                    />
                    <span className="min-w-0 flex-1 truncate">
                      {t("common.license")}
                    </span>
                    {currentPlanLabel && (
                      <span className="text-xs text-control-light">
                        {currentPlanLabel}
                      </span>
                    )}
                    <ChevronRight
                      className="size-4 shrink-0 text-control-light"
                      aria-hidden="true"
                    />
                  </DropdownMenuSubmenuTrigger>
                  <DropdownMenuSubmenuContent
                    className={cn("w-48", phoneMenuTargets)}
                  >
                    <RadioGroup
                      className="flex-col items-stretch gap-0"
                      value={String(currentPlan)}
                      onValueChange={(value) => {
                        const item = devLicenseOptions.find(
                          (item) => String(item.plan) === value
                        );
                        if (item) {
                          switchPlan(item.value);
                        }
                      }}
                    >
                      {devLicenseOptions.map((item) => (
                        <DropdownMenuItem
                          key={item.plan}
                          className={
                            item.plan === currentPlan ? "bg-control-bg" : ""
                          }
                          onClick={() => switchPlan(item.value)}
                        >
                          <RadioGroupItem value={String(item.plan)}>
                            {item.label}
                          </RadioGroupItem>
                        </DropdownMenuItem>
                      ))}
                    </RadioGroup>
                  </DropdownMenuSubmenuContent>
                </DropdownMenuSubmenu>
              ) : null}

              {sidebar && currentPlan === PlanType.FREE && (
                <DropdownMenuItem
                  onClick={() =>
                    window.open(
                      "https://docs.bytebase.com/faq#how-to-reach-us",
                      "_blank",
                      "noopener,noreferrer"
                    )
                  }
                >
                  <MessagesSquare
                    className="size-4 shrink-0 text-control-light"
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1 truncate">
                    {t("common.want-help")}
                  </span>
                </DropdownMenuItem>
              )}
              {workspaceSetupGuideEnabled ? (
                <DropdownMenuItem
                  onClick={() => {
                    behaviorAnalytics.captureMetric(
                      createBehaviorMetric("workspace setup guide opened", {
                        properties: {
                          journey: journey.id,
                          scenario: scenarioId ?? "unselected",
                          collaboration_type: workspaceUsage ?? "unselected",
                        },
                      })
                    );
                    resumeWorkspaceSetupGuide();
                    setOpen(false);
                  }}
                >
                  <Compass
                    className="size-4 shrink-0 text-control-light"
                    aria-hidden="true"
                  />
                  <span className="min-w-0 flex-1 truncate">
                    {t("workspace-setup-guide.getting-started")}
                  </span>
                </DropdownMenuItem>
              ) : null}

              {!isInSQLEditor && (
                <DropdownMenuItem
                  render={
                    <SQLEditorButton
                      openInNewTab
                      appearance="secondary"
                      size="md"
                      aria-label={t(
                        "settings.general.workspace.default-landing-page.go-to-sql-editor"
                      )}
                      className="w-full justify-start gap-2 rounded-xs px-2 text-sm font-normal text-main [&_svg:last-child]:ml-auto [&_svg:last-child]:text-control-light"
                      label={
                        <>
                          <SquareTerminal
                            className="size-4 shrink-0 text-control-light"
                            aria-hidden="true"
                          />
                          <span className="min-w-0 flex-1 truncate">
                            {t(
                              "settings.general.workspace.default-landing-page.go-to-sql-editor"
                            )}
                          </span>
                        </>
                      }
                    />
                  }
                />
              )}

              <DropdownMenuSeparator />

              <DropdownMenuItem
                onClick={() => {
                  setOpen(false);
                  // logout() computes the signin redirect itself and
                  // hard-redirects to clear state.
                  void useAppStore.getState().logout();
                }}
              >
                <LogOut
                  className="size-4 shrink-0 text-control-light"
                  aria-hidden="true"
                />
                <span className="min-w-0 flex-1 truncate">
                  {t("common.logout")}
                </span>
              </DropdownMenuItem>

              <VersionMenuItem />
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
    </div>
  );
}
