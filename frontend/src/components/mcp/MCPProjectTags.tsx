import { X } from "lucide-react";
import { type ReactNode, useRef } from "react";
import { useTranslation } from "react-i18next";
import { Badge } from "@/components/ui/badge";
import { EllipsisText } from "@/components/ui/ellipsis-text";
import { IconButton } from "@/components/ui/icon-button";
import { cn } from "@/lib/utils";
import { useAppStore } from "@/stores/app";
import { State } from "@/types/proto-es/v1/common_pb";
import type { Project } from "@/types/proto-es/v1/project_service_pb";
import { extractProjectResourceName } from "@/utils";

export interface MCPProjectTag {
  /** `projects/{id}`. */
  readonly name: string;
  readonly title: string;
  readonly archived?: boolean;
}

/** The tag of a project, which may be one that could not be looked up. */
export const mcpProjectTag = (
  name: string,
  project: Project | undefined
): MCPProjectTag => ({
  name,
  title: project?.title.trim() || extractProjectResourceName(name),
  archived: project?.state === State.DELETED,
});

interface MCPProjectTagsProps {
  readonly projects: readonly MCPProjectTag[];
  /** Comes first, so that it and its panel stay put while projects are picked. */
  readonly picker?: ReactNode;
  readonly disabled?: boolean;
  readonly tagClassName?: string;
  /** Keeps each tag on one line. */
  readonly truncated?: boolean;
  /** Gives each tag a button that removes it. */
  readonly onRemove?: (name: string) => void;
}

/** A tag for each project, the default project last, after the picker if any. */
export function MCPProjectTags({
  projects,
  picker,
  disabled,
  tagClassName,
  truncated,
  onRemove,
}: MCPProjectTagsProps) {
  const { t } = useTranslation();
  const defaultName = useAppStore((state) => state.serverInfo?.defaultProject);
  const defaultLast = projects.toSorted(
    (a, b) => Number(a.name === defaultName) - Number(b.name === defaultName)
  );
  const rowRef = useRef<HTMLDivElement>(null);
  // The button goes with its tag, so the focus moves on before it does.
  const focusNext = (tag: Element | null) => {
    const neighbor = tag?.nextElementSibling ?? tag?.previousElementSibling;
    (neighbor ?? rowRef.current)?.querySelector("button")?.focus();
  };
  return (
    <div ref={rowRef} className="flex flex-wrap items-center gap-1.5">
      {picker}
      {projects.length > 0 && (
        <ul role="list" aria-label={t("common.projects")} className="contents">
          {defaultLast.map(({ name, title, archived }) => {
            const shared = projects.some(
              (other) => other.name !== name && other.title === title
            );
            const text = shared
              ? `${title} (${extractProjectResourceName(name)})`
              : title;
            return (
              <li
                key={name}
                className={cn(
                  "flex max-w-full items-center gap-x-1.5 rounded-xs bg-control-bg px-2 text-sm text-main",
                  onRemove && "pr-0",
                  truncated && "max-w-64",
                  tagClassName
                )}
              >
                {truncated ? (
                  <EllipsisText text={text} className="min-w-0 py-1" />
                ) : (
                  <span className="min-w-0 py-1 wrap-anywhere">{text}</span>
                )}
                {archived && (
                  <Badge className="shrink-0 whitespace-nowrap">
                    {t("settings.mcp.policy.projects.archived")}
                  </Badge>
                )}
                {onRemove && (
                  <IconButton
                    type="button"
                    icon={X}
                    tooltip
                    // As large to a finger as the gaps to the next tags allow.
                    className="relative enabled:hover:bg-control-bg-hover enabled:hover:text-main pointer-coarse:before:absolute pointer-coarse:before:-inset-y-0.75 pointer-coarse:before:-left-1.5 pointer-coarse:before:right-0"
                    disabled={disabled}
                    aria-label={t("settings.mcp.policy.projects.remove", {
                      project: text,
                    })}
                    onClick={(event) => {
                      focusNext(event.currentTarget.closest("li"));
                      onRemove(name);
                    }}
                  />
                )}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
