import { useTranslation } from "react-i18next";
import { RouterLink } from "@/components/RouterLink";
import type { autoDatabaseRoute } from "@/utils";

export function DatabaseHistoryLinks({
  databaseRoute,
  databaseName,
  tab,
}: {
  databaseRoute: ReturnType<typeof autoDatabaseRoute>;
  databaseName: string;
  tab: "revision" | "changelog";
}) {
  const { t } = useTranslation();
  const linkClass =
    "min-w-0 wrap-anywhere hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indicator";
  return (
    <div className="flex flex-wrap items-center gap-x-2 text-sm text-control-light">
      <RouterLink to={databaseRoute} className={linkClass}>
        {databaseName}
      </RouterLink>
      <span aria-hidden="true">/</span>
      <RouterLink
        to={{ ...databaseRoute, hash: `#${tab}` }}
        className={linkClass}
      >
        {tab === "revision" ? t("database.revision.self") : t("changelog.self")}
      </RouterLink>
    </div>
  );
}
