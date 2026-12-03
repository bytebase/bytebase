import { type MouseEvent, type ReactNode, useId } from "react";
import { useTranslation } from "react-i18next";
import { ProjectPicker } from "@/components/ProjectPicker";
import type { Project } from "@/types/proto-es/v1/project_service_pb";

export type WelcomeProjectsProps = {
  onSelectProject: (project: Project, event: MouseEvent<HTMLElement>) => void;
  action?: ReactNode;
};

export function WelcomeProjects({
  onSelectProject,
  action,
}: WelcomeProjectsProps) {
  const { t } = useTranslation();
  const headingId = useId();
  return (
    <section
      className="flex min-w-0 w-full flex-col gap-4"
      aria-labelledby={headingId}
    >
      <header role="none">
        <h2 id={headingId} className="text-base font-semibold text-main">
          {t("common.projects")}
        </h2>
      </header>
      <ProjectPicker
        onSelectProject={onSelectProject}
        toolbarActions={action}
      />
    </section>
  );
}
