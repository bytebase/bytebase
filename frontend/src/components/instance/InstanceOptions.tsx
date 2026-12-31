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

  const items: { label: string; value: string }[] = [];
  if (source && basicInfo.engine !== Engine.DYNAMODB) {
    if (!hideAdvancedFeatures && source.type === DataSourceType.ADMIN) {
      const syncDatabases = basicInfo.syncDatabases;
      items.push({
        label: t("instance.sync-databases.self"),
        value:
          syncDatabases === undefined
            ? t("common.all")
            : syncDatabases.databases.length > 0
              ? String(syncDatabases.databases.length)
              : t("instance.options.none"),
      });
    }
    if (specs.showDatabase) {
      items.push({
        label: t("instance.connection-database"),
        value: source.database?.trim() || t("common.default"),
      });
    }
    if (
      !hideAdvancedFeatures &&
      specs.showSSH &&
      source.authenticationType === DataSource_AuthenticationType.PASSWORD
    ) {
      items.push({
        label: t("data-source.ssh-connection"),
        value:
          (source.sshEnabled ?? !!source.sshHost)
            ? t("instance.options.on")
            : t("instance.options.off"),
      });
    }
  }
  items.push({
    label: t("common.labels"),
    value:
      labelKVList.length > 0
        ? String(labelKVList.length)
        : t("instance.options.none"),
  });
  if (
    source &&
    basicInfo.engine !== Engine.DYNAMODB &&
    specs.hasExtraParameters
  ) {
    const paramCount = Object.keys(
      source.extraConnectionParameters ?? {}
    ).length;
    items.push({
      label: t("data-source.extra-params.self"),
      value: paramCount > 0 ? String(paramCount) : t("instance.options.none"),
    });
  }

  return (
    <details data-instance-options className="group/options min-w-0">
      <summary className="flex min-h-11 cursor-pointer list-none items-start justify-between gap-4 rounded-xs focus-visible:outline-2 focus-visible:outline-focus">
        <span className="min-w-0 flex-1">
          <span className="block text-sm font-semibold text-main">
            {t("instance.options.title")}
          </span>
          <span className="mt-1 flex flex-wrap gap-x-4 gap-y-1 text-xs leading-4 text-control-light">
            {items.map((item) => (
              <span
                key={item.label}
                className="inline-flex items-baseline gap-1"
              >
                <span>{item.label}</span>
                <span className="font-medium text-main wrap-anywhere">
                  {item.value}
                </span>
              </span>
            ))}
          </span>
        </span>
        <span className="inline-flex h-7 shrink-0 items-center gap-1.5 rounded-xs border border-control-border bg-background px-2.5 text-xs font-medium text-control transition-colors hover:bg-control-bg-hover hover:text-control-hover">
          <span className="group-open/options:hidden">{t("common.show")}</span>
          <span className="hidden group-open/options:inline">
            {t("common.hide")}
          </span>
          <ChevronDown
            aria-hidden="true"
            className="size-3.5 shrink-0 transition-transform group-open/options:rotate-180"
          />
        </span>
      </summary>
      <FormFieldGroup density="compact" className="mt-4">
        {children}
      </FormFieldGroup>
    </details>
  );
}
