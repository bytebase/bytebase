import { ChevronDown } from "lucide-react";
import type { ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { FormFieldGroup } from "@/components/ui/form";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  DataSourceType,
} from "@/types/proto-es/v1/instance_service_pb";
import { useInstanceFormContext } from "./InstanceFormContext";

export function InstanceOptions({ children }: { children: ReactNode }) {
  const { t } = useTranslation();
  const {
    isCreating,
    basicInfo,
    editingDataSource: source,
    specs,
    labelKVList,
    hideAdvancedFeatures,
  } = useInstanceFormContext();
  if (!isCreating) return children;

  const rows: [string, string | number][] = [];
  if (source && basicInfo.engine !== Engine.DYNAMODB) {
    if (!hideAdvancedFeatures && source.type === DataSourceType.ADMIN) {
      rows.push([
        t("instance.sync-databases.self"),
        basicInfo.syncDatabases?.databases.length ?? t("common.all"),
      ]);
    }
    if (specs.showDatabase) {
      rows.push([
        t("instance.connection-database"),
        source.database || t("common.default"),
      ]);
    }
    if (
      !hideAdvancedFeatures &&
      specs.showSSH &&
      source.authenticationType === DataSource_AuthenticationType.PASSWORD
    ) {
      rows.push([
        t("data-source.ssh-connection"),
        (source.sshEnabled ?? !!source.sshHost)
          ? t("common.enabled")
          : t("instance.options.off"),
      ]);
    }
    if (specs.hasExtraParameters) {
      rows.push([
        t("data-source.extra-params.self"),
        Object.keys(source.extraConnectionParameters ?? {}).length,
      ]);
    }
  }
  rows.push([t("common.labels"), labelKVList.length]);

  return (
    <details
      data-instance-options
      className="group/options min-w-0 border-t border-block-border pt-4"
    >
      <summary className="flex cursor-pointer list-none items-center gap-3 rounded-xs focus-visible:outline-2 focus-visible:outline-focus">
        <span className="min-w-0 flex-1">
          <span className="text-sm font-medium">
            {t("instance.options.title")}
          </span>
          <span className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs text-control-light">
            {rows.map(([label, value]) => (
              <span key={label} className="min-w-0 wrap-anywhere">
                {label} <span className="font-medium text-main">{value}</span>
              </span>
            ))}
          </span>
        </span>
        <ChevronDown
          aria-hidden="true"
          className="size-4 shrink-0 group-open/options:rotate-180"
        />
      </summary>
      <FormFieldGroup density="compact" className="mt-4">
        {children}
      </FormFieldGroup>
    </details>
  );
}
