import { useLayoutEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import { MCPReveal } from "@/components/mcp/MCPMotion";
import {
  type MCPProjectTag,
  MCPProjectTags,
} from "@/components/mcp/MCPProjectTags";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import { MCPFold } from "./MCPFold";
import { useProjectCount } from "./MCPProjectScopeField";

interface Props {
  readonly allProjects: boolean;
  /** Undefined until read, and null when the reader may not read the list. */
  readonly projects: readonly MCPProjectTag[] | null | undefined;
}

/** The projects a saved policy lets MCP reach. */
export function MCPProjectScopeView({ allProjects, projects }: Props) {
  const { t } = useTranslation();
  const countOf = useProjectCount();
  const [open, setOpen] = useState(true);

  const count = () => {
    if (allProjects) return countOf({ allProjects, projects: [] });
    if (projects === null) return t("settings.mcp.policy.projects.listed");
    return projects && countOf({ allProjects, projects });
  };
  const body = () => {
    if (allProjects) return t("settings.mcp.policy.projects.view-all");
    if (projects === null) {
      return t("settings.mcp.policy.projects.view-selected-unlisted");
    }
    if (projects?.length === 0) {
      return t("settings.mcp.policy.projects.none-left");
    }
    if (!projects) return <span role="status">{t("common.loading")}</span>;
    return <TwoLines projects={projects} />;
  };

  return (
    <MCPFold
      title={t("settings.mcp.policy.projects.title")}
      count={count()}
      open={open}
      onOpenChange={setOpen}
    >
      <div className="textinfolabel">{body()}</div>
    </MCPFold>
  );
}

/** Two lines of tags, and a button for the rest. */
function TwoLines({
  projects,
}: {
  readonly projects: readonly MCPProjectTag[];
}) {
  const { t } = useTranslation();
  const [all, setAll] = useState(false);
  const [overflows, setOverflows] = useState(false);
  const linesRef = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const lines = linesRef.current;
    if (!lines) return;
    const measure = () => {
      const clips = !all && lines.scrollHeight > lines.clientHeight + 1;
      if (!all) setOverflows(clips);
      // A shortened title takes the focus, and no one would see it down there.
      const { bottom } = lines.getBoundingClientRect();
      for (const tag of lines.querySelectorAll("li")) {
        const unseen = clips && tag.getBoundingClientRect().top >= bottom;
        tag.toggleAttribute("inert", unseen);
      }
    };
    measure();
    const observer = new ResizeObserver(measure);
    observer.observe(lines);
    return () => observer.disconnect();
  }, [all, projects]);

  return (
    <div className="flex flex-col items-start gap-y-1.5">
      <MCPReveal shown>
        {/* Two 28px tags and the gap between them. */}
        <div ref={linesRef} className={cn(!all && "max-h-15.5 overflow-clip")}>
          <MCPProjectTags projects={projects} truncated={!all} />
        </div>
      </MCPReveal>
      {(overflows || all) && (
        <Button
          appearance="link"
          size="sm"
          className="relative h-auto px-0 pointer-coarse:before:absolute pointer-coarse:before:-inset-x-2 pointer-coarse:before:-inset-y-3.5"
          onClick={() => setAll(!all)}
        >
          {all
            ? t("settings.mcp.policy.projects.show-fewer")
            : t("settings.mcp.policy.projects.show-all", {
                count: projects.length,
              })}
        </Button>
      )}
    </div>
  );
}
