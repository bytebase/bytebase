import { Button } from "@base-ui/react/button";
import { ChevronDown, ChevronRight, Inbox } from "lucide-react";
import {
  type ElementType,
  useContext,
  useLayoutEffect,
  useRef,
  useSyncExternalStore,
} from "react";
import { useTranslation } from "react-i18next";
import { v4 as uuidv4 } from "uuid";
import { SidebarVisibilityContext } from "@/app/dashboard-shell";
import { router, useCurrentRoute } from "@/app/router";
import { WORKSPACE_ROUTE_MY_ISSUES } from "@/app/router/handles";
import { navigationStyles as styles } from "@/components/ui/styles.stylex";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import {
  STORAGE_KEY_MY_ISSUES_TAB,
  storageKeySidebarGroup,
} from "@/utils/storage-keys";
import { RouterLink } from "./RouterLink";
import { SQLEditorButton } from "./SQLEditorButton";

type Destination = {
  title: string;
  name: string;
  icon?: ElementType;
  hide?: boolean;
  activeRoutes?: string[];
  inactiveRoutes?: string[];
};

type Group = {
  id: string;
  title: string;
  icon: ElementType;
  hide?: boolean;
  children: Destination[];
};

export type SidebarItem = Destination | Group | { editor: true };

function matches(item: Destination, name: string) {
  const match = (route: string) =>
    name === route || name.startsWith(route + ".");
  return (
    !item.inactiveRoutes?.some(match) &&
    (match(item.name) || item.activeRoutes?.some(match))
  );
}

export function currentDestination(items: SidebarItem[], name: string) {
  for (const item of items) {
    if ("children" in item) {
      const active = item.children.find((child) => matches(child, name));
      if (active) return active;
    } else if ("name" in item && matches(item, name)) return item;
  }
}

type RecordVisit = (path: string) => void;
export function MyIssuesLink({ record }: { record: RecordVisit }) {
  const { t } = useTranslation();
  return (
    <SidebarLink
      item={{
        title: t("issue.my-issues"),
        icon: Inbox,
        name: WORKSPACE_ROUTE_MY_ISSUES,
      }}
      record={record}
    />
  );
}

function SidebarLink({
  item,
  projectId,
  active,
  record,
  indent,
}: {
  item: Destination;
  projectId?: string;
  active?: boolean;
  record: RecordVisit;
  indent?: boolean;
}) {
  const Icon = item.icon;
  const to = projectId
    ? { name: item.name, params: { projectId } }
    : { name: item.name };
  return (
    <RouterLink
      to={to}
      className={cn(
        styles.row,
        "no-underline whitespace-nowrap",
        indent && "pl-8",
        active && "router-link-active bg-link-hover font-medium text-main"
      )}
      aria-current={active ? "page" : undefined}
      title={item.title}
      onClick={() => {
        record(router.resolve(to).fullPath);
        if (item.name === WORKSPACE_ROUTE_MY_ISSUES) {
          try {
            localStorage.setItem(STORAGE_KEY_MY_ISSUES_TAB, uuidv4());
          } catch {
            // Navigation does not depend on storage access.
          }
        }
      }}
    >
      {Icon && <Icon className="size-4 shrink-0" aria-hidden="true" />}
      <span className="truncate">{item.title}</span>
    </RouterLink>
  );
}

type NavProps = { mobile?: boolean; projectId?: string; record: RecordVisit };

// Both portals can be mounted at once. Storage events only notify other tabs.
const changes = new EventTarget();
const unsaved = new Map<string, boolean>();
function subscribe(listener: () => void) {
  changes.addEventListener("change", listener);
  window.addEventListener("storage", listener);
  return () => {
    changes.removeEventListener("change", listener);
    window.removeEventListener("storage", listener);
  };
}

function isExpanded(key: string) {
  const pending = unsaved.get(key);
  if (pending !== undefined) return pending;
  try {
    return localStorage.getItem(key) !== "false";
  } catch {
    return true;
  }
}

function saveExpansion(key: string, expanded: boolean) {
  try {
    localStorage.setItem(key, String(expanded));
    unsaved.delete(key);
  } catch {
    unsaved.set(key, expanded);
  }
  changes.dispatchEvent(new Event("change"));
}

function SidebarGroup({
  group,
  routeName,
  storageKey,
  projectId,
  record,
}: NavProps & {
  group: Group;
  routeName: string;
  storageKey: string;
}) {
  const children = group.children.filter((child) => !child.hide);
  const expanded = useSyncExternalStore(subscribe, () =>
    isExpanded(storageKey)
  );
  if (!children.length) return null;
  const hiddenCurrent = expanded
    ? undefined
    : children.find((child) => matches(child, routeName));
  const Icon = group.icon;
  const Chevron = expanded ? ChevronDown : ChevronRight;
  return (
    <div data-sidebar-group="">
      <Button
        type="button"
        className={cn(
          styles.row,
          hiddenCurrent && "bg-link-hover font-medium text-main"
        )}
        aria-description={hiddenCurrent?.title}
        data-current-group={hiddenCurrent ? true : undefined}
        title={group.title}
        aria-expanded={expanded}
        onClick={() => saveExpansion(storageKey, !expanded)}
      >
        {Icon && <Icon className="size-4 shrink-0" aria-hidden="true" />}
        <span className="min-w-0 flex-1 truncate">{group.title}</span>
        <Chevron
          aria-hidden="true"
          className="size-4 shrink-0 text-control-light"
        />
      </Button>
      {expanded && (
        <div>
          {children.map((child) => (
            <SidebarLink
              key={child.name}
              item={child}
              projectId={projectId}
              indent
              record={record}
              active={matches(child, routeName)}
            />
          ))}
        </div>
      )}
    </div>
  );
}

export function SidebarNavigation({
  items,
  mobile,
  projectId,
  record,
}: NavProps & { items: SidebarItem[] }) {
  const { t } = useTranslation();
  const route = useCurrentRoute();
  const name = route.name ?? "";
  const visible = useContext(SidebarVisibilityContext);
  const email = useAppStore((s) => s.currentUser?.email ?? "");
  const workspace = useAppStore(
    (s) => s.currentUser?.workspace || s.serverInfo?.workspace || ""
  );
  const nav = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    if (!visible) return;
    const list = nav.current?.parentElement;
    if (!list) return;
    // The kept-mounted sheet may still be hidden when the portal renders.
    const current = () =>
      nav.current?.querySelector('[aria-current="page"],[data-current-group]');
    const observer = new ResizeObserver(() => {
      const active = current();
      if (!active || !list.clientHeight) return;
      const row = active.getBoundingClientRect();
      const bounds = list.getBoundingClientRect();
      if (row.bottom > bounds.bottom || row.top < bounds.top) {
        list.scrollTop +=
          row.top - bounds.top - (bounds.height - row.height) / 2;
      }
    });
    observer.observe(list);
    // Reopening the current group can put its link below the visible list.
    const group = current()?.closest("[data-sidebar-group]");
    if (group) observer.observe(group);
    return () => observer.disconnect();
  }, [name, visible, workspace, projectId]);
  if (mobile && !visible) return null;
  return (
    <nav ref={nav} aria-label={t("common.navigation")}>
      <div className="py-2">
        {items.map((item) => {
          if ("editor" in item)
            return (
              <SQLEditorButton
                key="editor"
                openInNewTab
                appearance="secondary"
                title={t("sql-editor.self")}
                label={
                  <span className="flex-1 truncate">
                    {t("sql-editor.self")}
                  </span>
                }
                className={cn(styles.row, "h-auto justify-start")}
              />
            );
          if (item.hide) return null;
          if ("children" in item)
            return (
              <SidebarGroup
                key={item.id}
                storageKey={storageKeySidebarGroup(
                  workspace,
                  projectId,
                  item.id,
                  email
                )}
                group={item}
                routeName={name}
                projectId={projectId}
                record={record}
              />
            );
          return (
            <SidebarLink
              key={item.name}
              item={item}
              projectId={projectId}
              record={record}
              active={matches(item, name)}
            />
          );
        })}
      </div>
    </nav>
  );
}
