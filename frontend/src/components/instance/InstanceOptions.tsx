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
  const { t, i18n } = useTranslation();
  const {
    isCreating,
    basicInfo,
    editingDataSource: source,
    specs,
    labelKVList,
    hideAdvancedFeatures,
  } = useInstanceFormContext();
  if (!isCreating) return children;

  const options: string[] = [];
  const configured: string[] = [];
  const add = (label: string, value?: string | number) => {
    options.push(label);
    if (value) configured.push(`${label}: ${value}`);
  };
  if (source && basicInfo.engine !== Engine.DYNAMODB) {
    if (
      !hideAdvancedFeatures &&
      specs.showSSH &&
      source.authenticationType === DataSource_AuthenticationType.PASSWORD
    ) {
      add(
        t("data-source.ssh-connection"),
        (source.sshEnabled ?? !!source.sshHost)
          ? t("common.enabled")
          : undefined
      );
    }
    if (specs.showDatabase) {
      add(t("instance.connection-database"), source.database);
    }
    if (!hideAdvancedFeatures && source.type === DataSourceType.ADMIN) {
      add(
        t("instance.sync-databases.self"),
        basicInfo.syncDatabases?.databases.length
      );
    }
    if (specs.hasExtraParameters) {
      add(
        t("data-source.extra-params.self"),
        Object.keys(source.extraConnectionParameters ?? {}).length
      );
    }
  }
  add(t("common.labels"), labelKVList.length);
  const summary = new Intl.ListFormat(i18n?.language).format(
    configured.length ? configured : options
  );

  return (
    <details
      data-instance-options
      className="group/options min-w-0 border-t border-block-border pt-3"
    >
      <summary className="flex min-h-11 cursor-pointer list-none items-center gap-3 rounded-xs focus-visible:outline-2 focus-visible:outline-focus">
        <span className="grid min-w-0 flex-1 gap-y-1 @min-[560px]:grid-cols-[14rem_minmax(0,1fr)] @min-[560px]:gap-x-4">
          <span className="text-sm font-medium">
            {t("instance.options.title")}
          </span>
          <span className="text-compact text-control-light wrap-anywhere @min-[560px]:text-sm">
            {summary}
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
