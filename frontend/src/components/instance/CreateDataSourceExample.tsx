import { useCallback, useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { LearnMoreLink } from "@/components/LearnMoreLink";
import { Alert } from "@/components/ui/alert";
import { CopyButton } from "@/components/ui/copy-button";
import { cn } from "@/lib/utils";
import {
  DATASOURCE_ADMIN_USER_NAME,
  DATASOURCE_READONLY_USER_NAME,
  languageOfEngineV1,
} from "@/types";
import { Engine } from "@/types/proto-es/v1/common_pb";
import {
  DataSource_AuthenticationType,
  DataSourceType,
} from "@/types/proto-es/v1/instance_service_pb";

export interface CreateDataSourceExampleProps {
  engine: Engine;
  dataSourceType: DataSourceType;
  authenticationType: DataSource_AuthenticationType;
  createInstanceFlag: boolean;
  panel?: boolean;
  className?: string;
}

// Grants on one object type, for existing and future objects alike.
const snowflakeObjectGrants = (objects: string[], role: string) =>
  objects.flatMap((object) => [
    `GRANT ALL PRIVILEGES ON ALL ${object} IN DATABASE {{YOUR_DB_NAME}} TO ROLE ${role};`,
    `GRANT ALL PRIVILEGES ON FUTURE ${object} IN DATABASE {{YOUR_DB_NAME}} TO ROLE ${role};`,
    "",
  ]);

const getSnowflakeGrantStatement = (
  userName: string,
  role: string,
  accountPrivileges: string
) =>
  [
    "-- Option 1: grant ACCOUNTADMIN role",
    "",
    `CREATE OR REPLACE USER ${userName} PASSWORD = 'YOUR_DB_PWD'`,
    'DEFAULT_ROLE = "ACCOUNTADMIN"',
    "DEFAULT_WAREHOUSE = 'YOUR_COMPUTE_WAREHOUSE';",
    "",
    `GRANT ROLE "ACCOUNTADMIN" TO USER ${userName};`,
    "",
    "-- Option 2: grant more granular privileges",
    "",
    `CREATE OR REPLACE ROLE ${role};`,
    "",
    "-- If using non-enterprise edition, the following commands may encounter error likes 'Unsupported feature GRANT/REVOKE APPLY TAG', you can skip those unsupported GRANTs.",
    "-- Grant the least privileges required by Bytebase ",
    "",
    `GRANT ${accountPrivileges} TO ROLE ${role};`,
    "",
    `GRANT IMPORTED PRIVILEGES ON DATABASE SNOWFLAKE TO ROLE ${role};`,
    "",
    `GRANT USAGE ON WAREHOUSE "YOUR_COMPUTE_WAREHOUSE" TO ROLE ${role};`,
    "",
    `CREATE OR REPLACE USER ${role}`,
    "  PASSWORD = 'YOUR_PWD'",
    `  DEFAULT_ROLE = "${role}"`,
    '  DEFAULT_WAREHOUSE = "YOUR_COMPUTE_WAREHOUSE";',
    "",
    `GRANT ROLE "${role}" TO USER ${role};`,
    "",
    `GRANT ROLE "${role}" TO ROLE SYSADMIN;`,
    "",
    "-- For each database to be managed by Bytebase, you need to grant the following privileges",
    "",
    `GRANT ALL PRIVILEGES ON DATABASE {{YOUR_DB_NAME}} TO ROLE ${role};`,
    "",
    ...snowflakeObjectGrants(["SCHEMAS"], role),
    "-- Then, grant the required schema object privileges on the database to the Bytebase role",
    ...snowflakeObjectGrants(
      [
        "EVENT TABLES",
        "EXTERNAL TABLES",
        "FILE FORMATS",
        "FUNCTIONS",
        "MATERIALIZED VIEWS",
        "PROCEDURES",
        "SEQUENCES",
        "STAGES",
        "STREAMS",
        "TABLES",
        "TASKS",
        "VIEWS",
      ],
      role
    ),
    "-- ALERT and POLICY are the features in Snowflake Enterprise Edition, you can skip those GRANTs if you are using standard edition.",
    ...snowflakeObjectGrants(
      [
        "ALERTS",
        "PASSWORD POLICIES",
        "ROW ACCESS POLICIES",
        "MASKING POLICIES",
        "SESSION POLICIES",
      ],
      role
    ),
    "-- PIPE are not allowed to be bulk granted, you need to grant them one by one.",
    `GRANT ALL PRIVILEGES ON PIPE {{PIPE_NAME}} IN DATABASE {{YOUR_DB_NAME}} TO ROLE ${role};`,
  ].join("\n");

export function getGrantStatement(
  engine: Engine,
  dataSourceType: DataSourceType,
  authenticationType: DataSource_AuthenticationType
): string {
  if (dataSourceType === DataSourceType.ADMIN) {
    const createUserStatement = `CREATE USER ${DATASOURCE_ADMIN_USER_NAME}@'%' IDENTIFIED BY 'YOUR_DB_PWD';`;
    // No definer privilege is valid on every MySQL version and cloud provider, so the
    // example leaves it out and EngineSpecificWarning links to the per-version list.
    const mysqlGrantStatement = `GRANT ALTER, ALTER ROUTINE, CREATE, CREATE ROUTINE, CREATE VIEW, \nDELETE, DROP, EVENT, EXECUTE, INDEX, INSERT, PROCESS, REFERENCES, \nSELECT, SHOW DATABASES, SHOW VIEW, TRIGGER, UPDATE, USAGE, \nRELOAD, LOCK TABLES, REPLICATION CLIENT, REPLICATION SLAVE \nON *.* to ${DATASOURCE_ADMIN_USER_NAME}@'%';`;
    switch (engine) {
      case Engine.MYSQL:
        if (
          authenticationType ===
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        ) {
          return mysqlGrantStatement;
        } else if (
          authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM
        ) {
          return `CREATE USER ${DATASOURCE_ADMIN_USER_NAME}@'%' IDENTIFIED WITH AWSAuthenticationPlugin AS 'RDS';\n\nALTER USER '${DATASOURCE_ADMIN_USER_NAME}'@'%' REQUIRE SSL;\n\n${mysqlGrantStatement}`;
        }
        return `${createUserStatement}\n\n${mysqlGrantStatement}`;
      case Engine.MARIADB:
        return `${createUserStatement}\n\n${mysqlGrantStatement}`;
      case Engine.TIDB:
        return `${createUserStatement}\n\nGRANT ALTER, ALTER ROUTINE, CREATE, CREATE ROUTINE, CREATE VIEW, \nDELETE, DROP, EVENT, EXECUTE, INDEX, INSERT, PROCESS, REFERENCES, \nSELECT, SHOW DATABASES, SHOW VIEW, TRIGGER, UPDATE, USAGE, \nLOCK TABLES, REPLICATION CLIENT, REPLICATION SLAVE \nON *.* to ${DATASOURCE_ADMIN_USER_NAME}@'%';`;
      case Engine.OCEANBASE:
        return `${createUserStatement}\n\nGRANT ALTER, CREATE, CREATE VIEW, DELETE, DROP, INDEX, INSERT, \nPROCESS, SELECT, SHOW DATABASES, SHOW VIEW, UPDATE, USAGE, \nREPLICATION CLIENT, REPLICATION SLAVE \nON *.* to ${DATASOURCE_ADMIN_USER_NAME}@'%';`;
      case Engine.CLICKHOUSE:
        return `CREATE USER ${DATASOURCE_ADMIN_USER_NAME} IDENTIFIED BY 'YOUR_DB_PWD';\n\nGRANT ALL ON *.* TO ${DATASOURCE_ADMIN_USER_NAME} WITH GRANT OPTION;`;
      case Engine.SNOWFLAKE:
        return getSnowflakeGrantStatement(
          DATASOURCE_ADMIN_USER_NAME,
          "BYTEBASE",
          "CREATE DATABASE, EXECUTE TASK, IMPORT SHARE, APPLY MASKING POLICY, APPLY ROW ACCESS POLICY, APPLY TAG ON ACCOUNT"
        );
      case Engine.POSTGRES:
        if (
          authenticationType ===
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        ) {
          return `GRANT pg_write_all_data TO "${DATASOURCE_ADMIN_USER_NAME}@{project-id}.iam";\n\n-- If you need to create databases via Bytebase\nALTER USER "${DATASOURCE_ADMIN_USER_NAME}@{project-id}.iam" WITH CREATEDB;`;
        } else if (
          authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM
        ) {
          return `CREATE USER ${DATASOURCE_ADMIN_USER_NAME};\n\nGRANT rds_iam TO ${DATASOURCE_ADMIN_USER_NAME};\n\nGRANT pg_write_all_data TO ${DATASOURCE_ADMIN_USER_NAME};\n\n-- If you need to create databases via Bytebase\nALTER USER ${DATASOURCE_ADMIN_USER_NAME} WITH CREATEDB;`;
        }
        return `CREATE USER ${DATASOURCE_ADMIN_USER_NAME} WITH ENCRYPTED PASSWORD 'YOUR_DB_PWD';\n\nALTER USER ${DATASOURCE_ADMIN_USER_NAME} WITH SUPERUSER;`;
      case Engine.REDSHIFT:
        return `CREATE USER ${DATASOURCE_ADMIN_USER_NAME} WITH PASSWORD 'YOUR_DB_PWD' CREATEUSER CREATEDB;`;
      case Engine.MONGODB:
        return `use admin;\ndb.createUser({\n  user: "${DATASOURCE_ADMIN_USER_NAME}",\n  pwd: "YOUR_DB_PWD",\n  roles: [\n    {role: "readWriteAnyDatabase", db: "admin"},\n    {role: "dbAdminAnyDatabase", db: "admin"},\n    {role: "userAdminAnyDatabase", db: "admin"}\n  ]\n});`;
      case Engine.REDIS:
        return `ACL SETUSER ${DATASOURCE_ADMIN_USER_NAME} on >YOUR_DB_PWD +@all &*`;
      case Engine.MSSQL:
        return `-- If you use Cloud RDS, you need to checkout their documentation for setting up a semi-super privileged user.\nCREATE LOGIN ${DATASOURCE_ADMIN_USER_NAME} WITH PASSWORD = 'YOUR_DB_PWD';\nALTER SERVER ROLE sysadmin ADD MEMBER ${DATASOURCE_ADMIN_USER_NAME};`;
      case Engine.ORACLE:
        return `-- Run in the database Bytebase connects to.\n-- In a container database (CDB), that is the pluggable database, not the root.\nCREATE USER ${DATASOURCE_ADMIN_USER_NAME} IDENTIFIED BY "YOUR_DB_PWD";\nGRANT ALL PRIVILEGES TO ${DATASOURCE_ADMIN_USER_NAME};`;
    }
  } else {
    const mysqlReadonlyGrant = `GRANT SELECT, SHOW DATABASES, SHOW VIEW, USAGE ON *.* to ${DATASOURCE_READONLY_USER_NAME}@'%';`;
    const mysqlReadonlyStatement = `CREATE USER ${DATASOURCE_READONLY_USER_NAME}@'%' IDENTIFIED BY 'YOUR_DB_PWD';\n\n${mysqlReadonlyGrant}`;
    switch (engine) {
      case Engine.MYSQL:
        if (
          authenticationType ===
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        ) {
          return mysqlReadonlyGrant;
        } else if (
          authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM
        ) {
          return `CREATE USER ${DATASOURCE_READONLY_USER_NAME}@'%' IDENTIFIED WITH AWSAuthenticationPlugin AS 'RDS';\n\nALTER USER '${DATASOURCE_READONLY_USER_NAME}'@'%' REQUIRE SSL;\n\n${mysqlReadonlyGrant}`;
        }
        return mysqlReadonlyStatement;
      case Engine.TIDB:
      case Engine.OCEANBASE:
        return mysqlReadonlyStatement;
      case Engine.CLICKHOUSE:
        return `CREATE USER ${DATASOURCE_READONLY_USER_NAME} IDENTIFIED BY 'YOUR_DB_PWD';\n\nGRANT SHOW TABLES, SELECT ON database.* TO ${DATASOURCE_READONLY_USER_NAME};`;
      case Engine.SNOWFLAKE:
        return getSnowflakeGrantStatement(
          DATASOURCE_READONLY_USER_NAME,
          "BYTEBASE_READER",
          "IMPORT SHARE"
        );
      case Engine.POSTGRES:
        if (
          authenticationType ===
          DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
        ) {
          return `GRANT pg_read_all_data TO "${DATASOURCE_READONLY_USER_NAME}@{project-id}.iam";`;
        } else if (
          authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM
        ) {
          return `CREATE USER ${DATASOURCE_READONLY_USER_NAME};\n\nGRANT rds_iam TO ${DATASOURCE_READONLY_USER_NAME};\n\nGRANT pg_read_all_data TO ${DATASOURCE_READONLY_USER_NAME};`;
        }
        return `CREATE USER ${DATASOURCE_READONLY_USER_NAME} WITH ENCRYPTED PASSWORD 'YOUR_DB_PWD';\n\nGRANT pg_read_all_data TO ${DATASOURCE_READONLY_USER_NAME};`;
      case Engine.MONGODB:
        return `use admin;\ndb.createUser({\n  user: "${DATASOURCE_READONLY_USER_NAME}",\n  pwd: passwordPrompt(),\n  roles: [\n    {role: "readAnyDatabase", db: "admin"}\n  ]\n});`;
      case Engine.REDIS:
        return `ACL SETUSER ${DATASOURCE_READONLY_USER_NAME} on >YOUR_DB_PWD +@read &*`;
    }
  }
  return "";
}

function EngineSpecificDescription({
  engine,
  authenticationType,
  userName,
}: {
  engine: Engine;
  authenticationType: DataSource_AuthenticationType;
  userName: string;
}) {
  const { t } = useTranslation();

  if (
    engine === Engine.MYSQL ||
    engine === Engine.TIDB ||
    engine === Engine.OCEANBASE
  ) {
    if (
      authenticationType === DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM
    ) {
      return (
        <span>
          {t("instance.sentence.google-cloud-sql.mysql.template", {
            user: userName,
          })}
        </span>
      );
    }
    if (authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM) {
      return (
        <span>
          {t("instance.sentence.aws-rds.mysql.template", {
            user: userName,
          })}
        </span>
      );
    }
    return (
      <span>
        {t("instance.sentence.create-user-example.mysql.template", {
          user: userName,
          password: "YOUR_DB_PWD",
        })}
      </span>
    );
  }

  if (engine === Engine.CLICKHOUSE) {
    return (
      <p>
        {t("instance.sentence.create-user-example.clickhouse.template", {
          user: userName,
          password: "YOUR_DB_PWD",
          link: t(
            "instance.sentence.create-user-example.clickhouse.sql-driven-workflow"
          ),
        })}
      </p>
    );
  }

  if (engine === Engine.POSTGRES) {
    return (
      <>
        <Alert
          variant="warning"
          className="my-2"
          description={t(
            "instance.sentence.create-user-example.postgresql.warn"
          )}
        />
        {authenticationType ===
        DataSource_AuthenticationType.GOOGLE_CLOUD_SQL_IAM ? (
          <p>
            {t("instance.sentence.google-cloud-sql.postgresql.template", {
              user: userName,
            })}
          </p>
        ) : authenticationType === DataSource_AuthenticationType.AWS_RDS_IAM ? (
          <p>
            {t("instance.sentence.aws-rds.postgresql.template", {
              user: userName,
            })}
          </p>
        ) : (
          <p>
            {t("instance.sentence.create-user-example.postgresql.template", {
              user: userName,
              password: "YOUR_DB_PWD",
            })}
          </p>
        )}
      </>
    );
  }

  if (engine === Engine.SNOWFLAKE) {
    return (
      <p>
        {t("instance.sentence.create-user-example.snowflake.template", {
          user: userName,
          password: "YOUR_DB_PWD",
          warehouse: "YOUR_COMPUTE_WAREHOUSE",
        })}
      </p>
    );
  }

  if (engine === Engine.REDIS) {
    return (
      <p>
        {t("instance.sentence.create-user-example.redis.template", {
          user: userName,
          password: "YOUR_DB_PWD",
        })}
      </p>
    );
  }

  return null;
}

function EngineSpecificWarning({ engine }: { engine: Engine }) {
  const { t } = useTranslation();

  let message: string;
  let docsPage: string;
  switch (engine) {
    case Engine.MYSQL:
      message = t("instance.sentence.create-user-example.mysql.warn");
      docsPage = "mysql";
      break;
    case Engine.ORACLE:
      message = t("instance.sentence.create-user-example.oracle.warn");
      docsPage = "oracle";
      break;
    default:
      return null;
  }

  return (
    <Alert
      variant="warning"
      className="mt-2"
      description={
        <>
          {message}{" "}
          <LearnMoreLink
            href={`https://docs.bytebase.com/get-started/connect/${docsPage}?source=console#create-a-user-for-bytebase`}
          />
        </>
      }
    />
  );
}

export function CreateDataSourceExample({
  engine,
  dataSourceType,
  authenticationType,
  createInstanceFlag,
  panel = false,
  className,
}: CreateDataSourceExampleProps) {
  const { t } = useTranslation();
  const [showExample, setShowExample] = useState(createInstanceFlag);

  const isEngineUsingSQL = useMemo(
    () => languageOfEngineV1(engine) === "sql",
    [engine]
  );

  const userName = useMemo(
    () =>
      dataSourceType === DataSourceType.ADMIN
        ? DATASOURCE_ADMIN_USER_NAME
        : DATASOURCE_READONLY_USER_NAME,
    [dataSourceType]
  );

  const grantStatement = useMemo(
    () => getGrantStatement(engine, dataSourceType, authenticationType),
    [engine, dataSourceType, authenticationType]
  );

  const toggleExample = useCallback(() => {
    setShowExample((prev) => !prev);
  }, []);

  const descriptionText = isEngineUsingSQL
    ? dataSourceType === DataSourceType.ADMIN
      ? t("instance.sentence.create-admin-user")
      : t("instance.sentence.create-readonly-user")
    : dataSourceType === DataSourceType.ADMIN
      ? t("instance.sentence.create-admin-user-non-sql")
      : t("instance.sentence.create-readonly-user-non-sql");

  if (panel && grantStatement) {
    const docsSlug: Partial<Record<Engine, string>> = {
      [Engine.POSTGRES]: "postgresql",
      [Engine.MYSQL]: "mysql",
      [Engine.MARIADB]: "mariadb",
      [Engine.TIDB]: "tidb",
      [Engine.OCEANBASE]: "oceanbase",
      [Engine.ORACLE]: "oracle",
      [Engine.MSSQL]: "sql-server",
      [Engine.SNOWFLAKE]: "snowflake",
      [Engine.CLICKHOUSE]: "clickhouse",
      [Engine.MONGODB]: "mongodb",
      [Engine.REDIS]: "redis",
      [Engine.REDSHIFT]: "redshift",
    };
    const docsPage = docsSlug[engine];
    return (
      <div className={cn("w-full flex flex-col", className)}>
        <h2 className="text-base font-semibold text-main">
          {t("instance.before-connect")}
        </h2>
        <p className="mt-1.5 text-sm leading-5 text-control-light">
          {descriptionText}
        </p>
        <div className="mt-3 overflow-hidden rounded-sm border border-block-border bg-background">
          <pre
            tabIndex={0}
            aria-label={t("instance.before-connect")}
            className="max-h-[min(24rem,45dvh)] min-w-0 w-full overflow-auto bg-control-bg/50 px-3.5 py-3 font-mono text-compact leading-5 text-main whitespace-pre-wrap wrap-anywhere focus-visible:outline-2 focus-visible:outline-focus"
          >
            {grantStatement}
          </pre>
          <div className="flex items-center justify-end border-t border-block-border bg-background px-2.5 py-1.5">
            <CopyButton
              content={grantStatement}
              size="sm"
              appearance="ghost"
              label={t("common.copy-sql")}
            >
              {t("common.copy")}
            </CopyButton>
          </div>
        </div>
        {engine === Engine.POSTGRES &&
        authenticationType === DataSource_AuthenticationType.PASSWORD ? (
          <p className="mt-3 text-xs leading-4 text-control-light">
            {t("instance.postgres-setup")}{" "}
            {docsPage && (
              <a
                href={`https://docs.bytebase.com/get-started/connect/${docsPage}?source=console#create-a-user-for-bytebase`}
                target="_blank"
                rel="noopener noreferrer"
                className="font-medium text-accent hover:text-main hover:underline"
              >
                {t("instance.before-connect-read-guide")}
              </a>
            )}
          </p>
        ) : (
          <div className="mt-3 text-xs leading-4 text-control-light">
            <EngineSpecificDescription
              engine={engine}
              authenticationType={authenticationType}
              userName={userName}
            />
            {dataSourceType === DataSourceType.ADMIN && (
              <EngineSpecificWarning engine={engine} />
            )}
          </div>
        )}
      </div>
    );
  }

  return (
    <div className={`w-full flex flex-col justify-start ${className ?? ""}`}>
      <p className="w-full text-sm text-control-light">
        {descriptionText}
        {!createInstanceFlag && grantStatement && (
          <span
            className="normal-link select-none ml-1 cursor-pointer"
            onClick={toggleExample}
          >
            {t("instance.show-how-to-create")}
          </span>
        )}
      </p>
      {showExample && grantStatement && (
        <div className="text-sm text-main">
          {createInstanceFlag &&
          engine === Engine.POSTGRES &&
          authenticationType === DataSource_AuthenticationType.PASSWORD ? (
            <p className="mt-2 text-control-light">
              {t("instance.postgres-setup")}
            </p>
          ) : (
            <EngineSpecificDescription
              engine={engine}
              authenticationType={authenticationType}
              userName={userName}
            />
          )}
          <div
            className={
              createInstanceFlag
                ? "relative mt-2"
                : "mt-2 flex flex-row-reverse items-start gap-x-2"
            }
          >
            <CopyButton
              content={grantStatement}
              size="sm"
              label={t("common.copy-sql")}
              className={
                createInstanceFlag
                  ? "absolute top-1 right-1 bg-control-bg"
                  : "shrink-0"
              }
            />
            <pre
              tabIndex={createInstanceFlag ? 0 : undefined}
              aria-label={
                createInstanceFlag ? t("instance.before-connect") : undefined
              }
              className={cn(
                "min-w-0 w-full px-3 py-2 border border-control-border bg-control-bg/50 text-compact whitespace-pre-line wrap-anywhere rounded-xs font-mono overflow-auto focus-visible:outline-2 focus-visible:outline-focus",
                createInstanceFlag ? "max-h-[min(24rem,45dvh)] pr-11" : "flex-1"
              )}
            >
              {grantStatement}
            </pre>
          </div>
          {dataSourceType === DataSourceType.ADMIN && (
            <EngineSpecificWarning engine={engine} />
          )}
        </div>
      )}
    </div>
  );
}
