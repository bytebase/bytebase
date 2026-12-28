import { type ReactNode, useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { SecretInput } from "@/components/SecretInput";
import {
  FormControlRow,
  FormLabel,
  ResponsiveFormLayout,
} from "@/components/ui/form";
import { Switch } from "@/components/ui/switch";
import type { Instance } from "@/types/proto-es/v1/instance_service_pb";
import {
  ValidationField as FormField,
  ValidationInput as Input,
} from "./ValidationField";

const SSH_TYPES = ["NONE", "TUNNEL+PK"] as const;
type SshType = (typeof SSH_TYPES)[number];

interface SshValue {
  sshEnabled?: boolean;
  sshHost: string;
  sshPort: string;
  sshUser: string;
  sshPassword: string;
  sshPrivateKey: string;
}

interface SshConnectionFormProps {
  preserveDraft?: boolean;
  title?: ReactNode;
  value: SshValue;
  instance?: Instance;
  disabled?: boolean;
  isCreating?: boolean;
  secretValues?: { sshPassword?: string; sshPrivateKey?: string };
  onChange: (value: Partial<SshValue>) => void;
}

function guessSshType(value: Partial<SshValue>): SshType {
  if (
    value.sshHost ||
    value.sshPort ||
    value.sshUser ||
    value.sshPassword ||
    value.sshPrivateKey
  ) {
    return "TUNNEL+PK";
  }
  return "NONE";
}

export function SshConnectionForm({
  preserveDraft = false,
  value,
  title,
  instance,
  isCreating = instance === undefined,
  secretValues,
  disabled = false,
  onChange,
}: SshConnectionFormProps) {
  const { t } = useTranslation();
  const [sshType, setSshType] = useState<SshType>(() => guessSshType(value));
  const enabled = preserveDraft
    ? (value.sshEnabled ?? guessSshType(value) !== "NONE")
    : sshType !== "NONE";

  // Sync type from props when value changes externally.
  useEffect(() => {
    setSshType(guessSshType(value));
  }, [value]);

  const handleSelectType = useCallback(
    (type: SshType) => {
      if (preserveDraft) {
        onChange({ sshEnabled: type !== "NONE" });
        return;
      }
      setSshType(type);
      if (type === "NONE") {
        onChange({
          sshHost: "",
          sshPort: "",
          sshUser: "",
          sshPassword: "",
          sshPrivateKey: "",
        });
      }
    },
    [onChange, preserveDraft]
  );

  return (
    <div className="flex flex-col gap-4">
      <FormField title={title ?? t("data-source.ssh-connection")}>
        <div className="flex flex-col gap-4">
          <FormControlRow className="w-fit">
            <Switch
              checked={enabled}
              onCheckedChange={(checked) =>
                handleSelectType(checked ? "TUNNEL+PK" : "NONE")
              }
              aria-label={t("data-source.ssh-connection")}
              disabled={disabled}
            />
            <span className="text-sm">{t("data-source.ssh-connection")}</span>
          </FormControlRow>
          {enabled && (
            <ResponsiveFormLayout layout="inherit" density="compact">
              <fieldset className="flex flex-col gap-4 rounded-xs border border-control-border px-3 py-2">
                <legend className="px-1 textlabel">
                  {t("data-source.ssh-connection")}
                </legend>
                <div className="flex items-start gap-2">
                  <FormField
                    validationField="sshHost"
                    className="min-w-0 flex-1"
                  >
                    <FormLabel htmlFor="sshHost">
                      {t("data-source.ssh.host")}
                      {preserveDraft && <span className="text-error"> *</span>}
                    </FormLabel>
                    <Input
                      id="sshHost"
                      required={preserveDraft}
                      value={value.sshHost}
                      disabled={disabled}
                      onChange={(e) => onChange({ sshHost: e.target.value })}
                    />
                  </FormField>
                  <FormField validationField="sshPort" className="w-24">
                    <FormLabel htmlFor="sshPort">
                      {t("data-source.ssh.port")}
                      {preserveDraft && <span className="text-error"> *</span>}
                    </FormLabel>
                    <Input
                      id="sshPort"
                      required={preserveDraft}
                      value={value.sshPort}
                      disabled={disabled}
                      onChange={(e) => {
                        const val = e.target.value;
                        if (val === "" || /^\d+$/.test(val))
                          onChange({ sshPort: val });
                      }}
                    />
                  </FormField>
                </div>
                <FormField validationField="sshUser">
                  <FormLabel htmlFor="sshUser">
                    {t("data-source.ssh.user")}
                    {preserveDraft && <span className="text-error"> *</span>}
                  </FormLabel>
                  <Input
                    id="sshUser"
                    required={preserveDraft}
                    value={value.sshUser}
                    disabled={disabled}
                    onChange={(e) => onChange({ sshUser: e.target.value })}
                  />
                </FormField>
                <FormField>
                  <FormLabel htmlFor="sshPassword">
                    {t("data-source.ssh.password")}
                  </FormLabel>
                  <SecretInput
                    id="sshPassword"
                    resetKey={instance?.name}
                    aria-label={t("data-source.ssh.password")}
                    value={
                      isCreating ? value.sshPassword : secretValues?.sshPassword
                    }
                    isCreating={isCreating}
                    disabled={disabled}
                    onValueChange={(password) =>
                      onChange({ sshPassword: password })
                    }
                  />
                </FormField>
                <FormField>
                  <FormLabel htmlFor="sshPrivateKey">
                    {t("data-source.ssh.ssh-key")} ({t("common.optional")})
                  </FormLabel>
                  <SecretInput
                    id="sshPrivateKey"
                    resetKey={instance?.name}
                    aria-label={t("data-source.ssh.ssh-key")}
                    multiline
                    value={
                      isCreating
                        ? value.sshPrivateKey
                        : secretValues?.sshPrivateKey
                    }
                    isCreating={isCreating}
                    disabled={disabled}
                    onValueChange={(key) => onChange({ sshPrivateKey: key })}
                  />
                </FormField>
              </fieldset>
            </ResponsiveFormLayout>
          )}
        </div>
      </FormField>
    </div>
  );
}
