import { useContext } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useSearchParams } from "react-router";
import {
  DashboardSwitchContext,
  ReturnProjectContext,
} from "@/app/dashboard-shell";
import { PROJECT_V1_ROUTE_DETAIL, useNavigate } from "@/app/router";
import { ProjectSwitchPanel } from "@/components/header/ProjectSwitchPanel";

export function ChooseProjectPage() {
  const dashboard = useContext(DashboardSwitchContext);
  const { t } = useTranslation();
  const { projectId, pending } = useContext(ReturnProjectContext);
  const [query] = useSearchParams();
  const navigate = useNavigate();
  if (query.get("resume") === "1") {
    if (pending)
      return (
        <div role="status" className="p-4">
          {t("common.loading")}
        </div>
      );
    if (projectId)
      return (
        <Navigate
          replace
          to={
            navigate.resolve({
              name: PROJECT_V1_ROUTE_DETAIL,
              params: { projectId },
            }).fullPath
          }
        />
      );
  }
  return (
    <div className="mx-auto w-full max-w-md px-4 py-8 md:py-16">
      <h1 className="text-lg font-semibold">{t("project.picker.choose")}</h1>
      <p className="mt-1 mb-4 text-sm text-control-light">
        {t("project.picker.resume")}
      </p>
      <div className="rounded-sm border border-block-border">
        <ProjectSwitchPanel
          onClose={() => {}}
          onRequestCreate={() => dashboard?.requestCreate()}
        />
      </div>
    </div>
  );
}
