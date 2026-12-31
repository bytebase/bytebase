import { create } from "@bufbuild/protobuf";
import {
  type DragEvent,
  useCallback,
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
} from "react";
import { Trans, useTranslation } from "react-i18next";
import { FormLabel } from "@/components/ui/form";
import { RadioGroup, RadioGroupItem } from "@/components/ui/radio-group";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import { useServerState } from "@/hooks/useAppState";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  DataSource_AWSCredentialSchema,
  DataSource_AzureCredentialSchema,
  DataSource_CloudSQLIPType,
  DataSource_GCPCredentialSchema,
} from "@/types/proto-es/v1/instance_service_pb";
import type { EditDataSource } from "./common";
import {
  ValidationField as FormField,
  ValidationInput as Input,
  ValidationTextarea as Textarea,
} from "./ValidationField";

type CredentialSource = "default" | "specific-credential";

interface CredentialSourceFormProps {
  dataSource: EditDataSource;
  engine: Engine;
  allowEdit: boolean;
  onDataSourceChange: (updates: Partial<EditDataSource>) => void;
}

function CredentialSourceForm({
  dataSource,
  engine,
  allowEdit,
  onDataSourceChange,
}: Readonly<CredentialSourceFormProps>) {
  const { t } = useTranslation();
  const { isSaaSMode } = useServerState();

  const isIAMAuthentication =
    dataSource.authenticationType ===
      DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM ||
    dataSource.authenticationType ===
      DataSource_AuthenticationType.AWS_RDS_IAM ||
    dataSource.authenticationType === DataSource_AuthenticationType.AZURE_IAM;

  const usesCompactFieldTitles =
    dataSource.authenticationType ===
      DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM ||
    dataSource.authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM;

  const isDefaultCredentialDisabled = isSaaSMode && isIAMAuthentication;

  const expectedCredentialCase = useMemo(() => {
    switch (dataSource.authenticationType) {
      case DataSource_AuthenticationType.AWS_RDS_IAM:
        return "awsCredential";
      case DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM:
        return "gcpCredential";
      case DataSource_AuthenticationType.AZURE_IAM:
        return "azureCredential";
      default:
        return undefined;
    }
  }, [dataSource.authenticationType]);
  const hasCredentialForAuthenticationType =
    dataSource.iamExtension?.case === expectedCredentialCase;
  const credentialSource: CredentialSource =
    hasCredentialForAuthenticationType || isDefaultCredentialDisabled
      ? "specific-credential"
      : "default";

  const clearCredential = useCallback(() => {
    onDataSourceChange({ iamExtension: { case: undefined } });
  }, [onDataSourceChange]);

  const applySpecificCredential = useCallback(() => {
    if (dataSource.iamExtension?.case === expectedCredentialCase) {
      return;
    }
    const authType = dataSource.authenticationType;
    switch (authType) {
      case DataSource_AuthenticationType.AWS_RDS_IAM:
        onDataSourceChange({
          iamExtension: {
            case: "awsCredential",
            value: create(
              DataSource_AWSCredentialSchema,
              dataSource.iamExtension?.case === "awsCredential"
                ? dataSource.iamExtension.value
                : {}
            ),
          },
        });
        break;
      case DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM:
        onDataSourceChange({
          iamExtension: {
            case: "gcpCredential",
            value: create(
              DataSource_GCPCredentialSchema,
              dataSource.iamExtension?.case === "gcpCredential"
                ? dataSource.iamExtension.value
                : {}
            ),
          },
        });
        break;
      case DataSource_AuthenticationType.AZURE_IAM:
        onDataSourceChange({
          iamExtension: {
            case: "azureCredential",
            value: create(
              DataSource_AzureCredentialSchema,
              dataSource.iamExtension?.case === "azureCredential"
                ? dataSource.iamExtension.value
                : {}
            ),
          },
        });
        break;
    }
  }, [
    dataSource.authenticationType,
    dataSource.iamExtension,
    expectedCredentialCase,
    onDataSourceChange,
  ]);

  useEffect(() => {
    if (!allowEdit) return;
    if (
      dataSource.iamExtension?.case &&
      dataSource.iamExtension.case !== expectedCredentialCase
    ) {
      clearCredential();
      return;
    }
    if (isDefaultCredentialDisabled && !hasCredentialForAuthenticationType) {
      applySpecificCredential();
    }
  }, [
    allowEdit,
    applySpecificCredential,
    clearCredential,
    dataSource.iamExtension?.case,
    expectedCredentialCase,
    hasCredentialForAuthenticationType,
    isDefaultCredentialDisabled,
  ]);

  const handleCredentialSourceChange = (value: CredentialSource) => {
    if (!allowEdit) return;
    if (value === "default") {
      clearCredential();
      return;
    }
    applySpecificCredential();
  };

  const updateAzureField = (
    field: "tenantId" | "clientId" | "clientSecret",
    val: string
  ) => {
    if (dataSource.iamExtension?.case === "azureCredential") {
      onDataSourceChange({
        iamExtension: {
          case: "azureCredential",
          value: create(DataSource_AzureCredentialSchema, {
            ...dataSource.iamExtension.value,
            [field]: val,
          }),
        },
      });
    }
  };

  const updateAwsField = (
    field:
      | "accessKeyId"
      | "secretAccessKey"
      | "sessionToken"
      | "roleArn"
      | "externalId",
    val: string
  ) => {
    if (dataSource.iamExtension?.case === "awsCredential") {
      onDataSourceChange({
        iamExtension: {
          case: "awsCredential",
          value: create(DataSource_AWSCredentialSchema, {
            ...dataSource.iamExtension.value,
            [field]: val,
          }),
        },
      });
    }
  };

  const updateGcpContent = (val: string) => {
    onDataSourceChange({
      iamExtension: {
        case: "gcpCredential",
        value: create(DataSource_GCPCredentialSchema, { content: val }),
      },
    });
  };

  return (
    <div className="flex flex-col gap-4 sm:col-span-3 sm:col-start-1">
      <FormField
        validationField="iamExtension"
        title={
          usesCompactFieldTitles ? (
            <span className="textlabel">
              {t("instance.iam-extension.credential-source")}
            </span>
          ) : (
            t("instance.iam-extension.credential-source")
          )
        }
        description={
          credentialSource === "default" ? (
            <DefaultCredentialInfo
              authenticationType={dataSource.authenticationType}
            />
          ) : undefined
        }
      >
        <div className="flex flex-col gap-y-1">
          <div
            data-connection-default-credentials={
              credentialSource === "default" || undefined
            }
            className="flex items-center gap-x-3"
          >
            <Switch
              id="specificCredential"
              checked={credentialSource === "specific-credential"}
              disabled={!allowEdit || isDefaultCredentialDisabled}
              aria-label={t("instance.iam-extension.credential-source")}
              onCheckedChange={(checked) =>
                handleCredentialSourceChange(
                  checked ? "specific-credential" : "default"
                )
              }
            />
            <label htmlFor="specificCredential" className="text-sm">
              {t("instance.iam-extension.specific-credential")}
            </label>
          </div>
          {isDefaultCredentialDisabled && (
            <p className="text-sm text-control-light">
              {t("instance.iam-extension.saas-default-credential-restriction")}
            </p>
          )}
        </div>
      </FormField>

      {credentialSource === "specific-credential" && (
        <>
          {dataSource.authenticationType ===
            DataSource_AuthenticationType.AZURE_IAM && (
            <AzureCredentialFields
              required={isSaaSMode && dataSource.pendingCreate && allowEdit}
              dataSource={dataSource}
              allowEdit={allowEdit}
              onFieldChange={updateAzureField}
            />
          )}
          {dataSource.authenticationType ===
            DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM && (
            <GcpCredentialField
              disabled={!allowEdit}
              required={isSaaSMode && dataSource.pendingCreate && allowEdit}
              value={
                dataSource.iamExtension?.case === "gcpCredential"
                  ? dataSource.iamExtension.value.content
                  : ""
              }
              onChange={updateGcpContent}
            />
          )}
          {dataSource.authenticationType ===
            DataSource_AuthenticationType.AWS_RDS_IAM && (
            <AwsCredentialFields
              dataSource={dataSource}
              allowEdit={allowEdit}
              onFieldChange={updateAwsField}
            />
          )}
        </>
      )}

      {showsCloudSQLIPType(engine, dataSource.authenticationType) && (
        <CloudSQLIPTypeField
          value={dataSource.cloudSqlIpType}
          allowEdit={allowEdit}
          onChange={(cloudSqlIpType) => onDataSourceChange({ cloudSqlIpType })}
        />
      )}
    </div>
  );
}

// The Cloud SQL IP type only applies to Cloud SQL connections (which use the
// cloudsqlconn dialer). Google Cloud SQL IAM auth is also offered for Spanner and
// BigQuery, whose drivers do not use cloudsqlconn, so restrict the selector to the
// Cloud SQL MySQL/Postgres engines.
export function showsCloudSQLIPType(
  engine: Engine,
  authType: DataSource_AuthenticationType
): boolean {
  return (
    authType === DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM &&
    (engine === Engine.MYSQL || engine === Engine.POSTGRES)
  );
}

// PSC is accepted via the API and Terraform provider but not offered in the UI
// until it is verified end-to-end. An instance that already has PSC set (via the
// API) still shows it so the stored value renders correctly.
export function offeredCloudSQLIPTypes(
  current: DataSource_CloudSQLIPType
): DataSource_CloudSQLIPType[] {
  const offered = [
    DataSource_CloudSQLIPType.PUBLIC,
    DataSource_CloudSQLIPType.PRIVATE,
  ];
  if (current === DataSource_CloudSQLIPType.PSC) {
    offered.push(DataSource_CloudSQLIPType.PSC);
  }
  return offered;
}

function CloudSQLIPTypeField({
  value,
  allowEdit,
  onChange,
}: Readonly<{
  value: DataSource_CloudSQLIPType;
  allowEdit: boolean;
  onChange: (value: DataSource_CloudSQLIPType) => void;
}>) {
  const { t } = useTranslation();
  // Treat unspecified as public for display, matching the backend default.
  const current =
    value === DataSource_CloudSQLIPType.CLOUD_SQL_IP_TYPE_UNSPECIFIED
      ? DataSource_CloudSQLIPType.PUBLIC
      : value;
  const label = (ipType: DataSource_CloudSQLIPType) => {
    switch (ipType) {
      case DataSource_CloudSQLIPType.PRIVATE:
        return t("instance.cloud-sql-ip-type.private");
      case DataSource_CloudSQLIPType.PSC:
        return t("instance.cloud-sql-ip-type.psc");
      default:
        return t("instance.cloud-sql-ip-type.public");
    }
  };
  const options = offeredCloudSQLIPTypes(current).map((ipType) => ({
    value: ipType,
    label: label(ipType),
  }));

  return (
    <FormField
      title={
        <span className="textlabel">
          {t("instance.cloud-sql-ip-type.label")}
        </span>
      }
      description={t("instance.cloud-sql-ip-type.description")}
    >
      {options.length === 2 ? (
        <RadioGroup
          className="gap-x-4"
          value={String(current)}
          onValueChange={(next) =>
            onChange(Number(next) as DataSource_CloudSQLIPType)
          }
          aria-label={t("instance.cloud-sql-ip-type.label")}
        >
          {options.map((option) => (
            <RadioGroupItem
              key={option.value}
              value={String(option.value)}
              disabled={!allowEdit}
            >
              {option.label}
            </RadioGroupItem>
          ))}
        </RadioGroup>
      ) : (
        <Select
          value={String(current)}
          onValueChange={(next) => {
            if (next) onChange(Number(next) as DataSource_CloudSQLIPType);
          }}
          disabled={!allowEdit}
        >
          <SelectTrigger
            aria-label={t("instance.cloud-sql-ip-type.label")}
            className="w-full sm:w-80"
          >
            <SelectValue>{label(current)}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {options.map((option) => (
              <SelectItem key={option.value} value={String(option.value)}>
                {option.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      )}
    </FormField>
  );
}

function AzureCredentialFields({
  required,
  dataSource,
  allowEdit,
  onFieldChange,
}: {
  required: boolean;
  dataSource: EditDataSource;
  allowEdit: boolean;
  onFieldChange: (
    field: "tenantId" | "clientId" | "clientSecret",
    val: string
  ) => void;
}) {
  const { t } = useTranslation();
  const azure =
    dataSource.iamExtension?.case === "azureCredential"
      ? dataSource.iamExtension.value
      : undefined;

  return (
    <div className="flex flex-col gap-4">
      <FormField
        validationField="iamExtension.tenantId"
        title={
          <>
            {t("instance.iam-extension.tenant-id")}
            {required && <span className="text-error"> *</span>}
          </>
        }
      >
        <Input
          aria-label={t("instance.iam-extension.tenant-id")}
          required={required}
          className="w-full"
          disabled={!allowEdit}
          value={azure?.tenantId ?? ""}
          onChange={(e) => onFieldChange("tenantId", e.target.value)}
        />
      </FormField>
      <FormField
        validationField="iamExtension.clientId"
        title={
          <>
            {t("instance.iam-extension.client-id")}
            {required && <span className="text-error"> *</span>}
          </>
        }
      >
        <Input
          aria-label={t("instance.iam-extension.client-id")}
          required={required}
          className="w-full"
          disabled={!allowEdit}
          value={azure?.clientId ?? ""}
          onChange={(e) => onFieldChange("clientId", e.target.value)}
        />
      </FormField>
      <FormField
        validationField="iamExtension.clientSecret"
        title={
          <>
            {t("instance.iam-extension.client-secret")}
            {required && <span className="text-error"> *</span>}
          </>
        }
      >
        <Input
          aria-label={t("instance.iam-extension.client-secret")}
          required={required}
          type="password"
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("instance.type-or-paste-credentials-write-only")}
          value={azure?.clientSecret ?? ""}
          onChange={(e) => onFieldChange("clientSecret", e.target.value)}
        />
      </FormField>
    </div>
  );
}

function AwsCredentialFields({
  dataSource,
  allowEdit,
  onFieldChange,
}: {
  dataSource: EditDataSource;
  allowEdit: boolean;
  onFieldChange: (
    field:
      | "accessKeyId"
      | "secretAccessKey"
      | "sessionToken"
      | "roleArn"
      | "externalId",
    val: string
  ) => void;
}) {
  const { t } = useTranslation();
  const aws =
    dataSource.iamExtension?.case === "awsCredential"
      ? dataSource.iamExtension.value
      : undefined;

  return (
    <div className="flex flex-col gap-4">
      <FormField
        validationField="iamExtension.accessKeyId"
        title={<span className="textlabel">Access Key ID</span>}
      >
        <Input
          aria-label={"Access Key ID"}
          data-connection-auth={!aws?.roleArn || undefined}
          data-agent-sensitive
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("common.sensitive-placeholder")}
          value={aws?.accessKeyId ?? ""}
          onChange={(e) => onFieldChange("accessKeyId", e.target.value)}
        />
      </FormField>
      <FormField title={<span className="textlabel">Secret Access Key</span>}>
        <Input
          aria-label={"Secret Access Key"}
          data-agent-sensitive
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("common.sensitive-placeholder")}
          value={aws?.secretAccessKey ?? ""}
          onChange={(e) => onFieldChange("secretAccessKey", e.target.value)}
        />
      </FormField>
      <FormField title={<span className="textlabel">Session Token</span>}>
        <Input
          aria-label={"Session Token"}
          data-agent-sensitive
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("common.sensitive-placeholder")}
          value={aws?.sessionToken ?? ""}
          onChange={(e) => onFieldChange("sessionToken", e.target.value)}
        />
      </FormField>
      <FormField
        validationField="iamExtension.roleArn"
        title={<span className="textlabel">{t("instance.role-arn")}</span>}
      >
        <Input
          aria-label={t("instance.role-arn")}
          data-connection-auth={!!aws?.roleArn || undefined}
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("instance.role-arn-placeholder")}
          value={aws?.roleArn ?? ""}
          onChange={(e) => onFieldChange("roleArn", e.target.value)}
        />
        <div className="text-sm text-control-light">
          {t("instance.role-arn-description")}
        </div>
      </FormField>

      <FormField
        title={<span className="textlabel">{t("instance.external-id")}</span>}
      >
        <Input
          aria-label={t("instance.external-id")}
          className="w-full"
          disabled={!allowEdit}
          placeholder={t("instance.external-id-placeholder")}
          value={aws?.externalId ?? ""}
          onChange={(e) => onFieldChange("externalId", e.target.value)}
        />
        <div className="text-sm text-control-light">
          {t("instance.external-id-description")}
        </div>
      </FormField>
    </div>
  );
}

function GcpCredentialField({
  disabled,
  required,
  value,
  onChange,
}: {
  disabled: boolean;
  required: boolean;
  value: string;
  onChange: (val: string) => void;
}) {
  const { t } = useTranslation();
  const id = useId();
  const readerRef = useRef<FileReader | null>(null);
  useEffect(() => {
    if (disabled) return;
    return () => readerRef.current?.abort();
  }, [disabled]);
  const [isDragOver, setIsDragOver] = useState(false);

  const handleDragOver = (e: DragEvent<HTMLTextAreaElement>) => {
    e.preventDefault();
    if (!disabled) setIsDragOver(true);
  };

  const handleDragLeave = () => {
    setIsDragOver(false);
  };

  const handleDrop = (e: DragEvent<HTMLTextAreaElement>) => {
    e.preventDefault();
    setIsDragOver(false);
    if (disabled) return;
    const files = e.dataTransfer.files;
    if (files.length > 0) {
      const file = files[0];
      readerRef.current?.abort();
      const reader = new FileReader();
      readerRef.current = reader;
      reader.onload = (event) => {
        const content = event.target?.result;
        if (typeof content === "string") {
          onChange(content);
        }
      };
      reader.readAsText(file);
    }
  };

  return (
    <FormField
      validationField="iamExtension.content"
      title={
        <FormLabel htmlFor={id}>
          {t("instance.iam-extension.specific-credential")}
          {required && (
            <span aria-hidden="true" className="ml-0.5 text-error">
              *
            </span>
          )}
        </FormLabel>
      }
      description={
        <span id={`${id}-hint`}>
          {t("instance.create-gcp-credentials")}{" "}
          <a
            href="https://docs.bytebase.com/get-started/connect/gcp?source=console"
            target="_blank"
            rel="noreferrer"
            className="normal-link inline-flex items-center ml-1"
          >
            <span>{t("common.detailed-guide")}</span>
            <svg
              xmlns="http://www.w3.org/2000/svg"
              className="w-4 h-4 ml-1"
              fill="none"
              viewBox="0 0 24 24"
              stroke="currentColor"
              strokeWidth={2}
            >
              <path
                strokeLinecap="round"
                strokeLinejoin="round"
                d="M10 6H6a2 2 0 00-2 2v10a2 2 0 002 2h10a2 2 0 002-2v-4M14 4h6m0 0v6m0-6L10 14"
              />
            </svg>
          </a>
        </span>
      }
    >
      <div className="flex flex-col gap-y-1 w-full">
        <Textarea
          id={id}
          disabled={disabled}
          required={required}
          aria-describedby={`${id}-hint`}
          data-agent-sensitive
          value={value}
          placeholder={t("instance.type-or-paste-credentials-write-only")}
          usage="code"
          className={!disabled && isDragOver ? "border-accent" : undefined}
          onChange={disabled ? undefined : (e) => onChange(e.target.value)}
          onDragOver={handleDragOver}
          onDragLeave={handleDragLeave}
          onDrop={handleDrop}
        />
      </div>
    </FormField>
  );
}

function DefaultCredentialInfo({
  authenticationType,
}: {
  authenticationType: DataSource_AuthenticationType;
}) {
  const { t } = useTranslation();

  return (
    <div className="text-sm leading-5 text-control-placeholder">
      {authenticationType === DataSource_AuthenticationType.AZURE_IAM && (
        <Trans
          t={t}
          i18nKey="instance.iam-extension.default-credential.azure"
          components={{
            azureClientId: <Code />,
            azureTenantId: <Code />,
            azureClientSecret: <Code />,
            azureClientCertificatePath: <Code />,
          }}
        />
      )}
      {authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM && (
        <Trans
          t={t}
          i18nKey="instance.iam-extension.default-credential.aws"
          components={{
            awsAccessKeyId: <Code />,
            awsSecretAccessKey: <Code />,
            awsSessionToken: <Code />,
            awsCredentialsPath: <Code />,
          }}
        />
      )}
      {authenticationType ===
        DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM && (
        <Trans
          t={t}
          i18nKey="instance.iam-extension.default-credential.gcp"
          components={{
            googleApplicationCredentials: <Code />,
          }}
        />
      )}
    </div>
  );
}

function Code({ children }: { children?: React.ReactNode }) {
  return <code className="bg-control-bg p-1 rounded-sm mr-1">{children}</code>;
}

export { CredentialSourceForm };
