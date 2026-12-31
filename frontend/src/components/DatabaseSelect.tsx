import { useCallback, useEffect, useMemo, useRef } from "react";
import { useTranslation } from "react-i18next";
import { DatabaseSelectOption } from "@/components/DatabaseSelectOption";
import { DatabaseTargetDisplay } from "@/components/DatabaseTargetDisplay";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import {
  type SelectPage,
  usePaginatedSelect,
} from "@/hooks/usePaginatedSelect";
import { useAppStore } from "@/stores/app";
import type { Engine } from "@/types/proto-es/v1/common_pb";
import type { Database } from "@/types/proto-es/v1/database_service_pb";
import { extractDatabaseResourceName, getDefaultPagination } from "@/utils";

interface BaseProps {
  id?: string;
  triggerRef?: React.Ref<HTMLDivElement>;
  placeholder?: string;
  disabled?: boolean;
  className?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
  "aria-describedby"?: string;
  projectName?: string;
  environmentName?: string;
  allowedEngineTypeList?: Engine[];
  // List a database with no environment as disabled, marked "No
  // environment". For pickers whose result is deployed by environment.
  requireEnvironment?: boolean;
  // The first page of the same parent and filters, when the owner has already
  // loaded it. The select starts from it instead of loading on mount.
  initialPage?: SelectPage<Database>;
}

interface SingleProps {
  multiple?: false;
  value: string;
  onChange: (value: string, database: Database | undefined) => void;
}

interface MultiProps {
  multiple: true;
  value: string[];
  // `databases[i]` corresponds to `values[i]`, resolved best-effort from the
  // current page and the app store's database cache; a value neither has (yet)
  // resolved is `undefined` (the chip still renders from its resource name).
  onChange: (values: string[], databases: (Database | undefined)[]) => void;
}

export type DatabaseSelectProps = BaseProps & (SingleProps | MultiProps);

export function DatabaseSelect(props: DatabaseSelectProps) {
  const {
    id,
    triggerRef,
    placeholder,
    disabled,
    className,
    "aria-label": ariaLabel,
    "aria-labelledby": ariaLabelledBy,
    "aria-describedby": ariaDescribedBy,
    projectName,
    environmentName,
    allowedEngineTypeList,
    requireEnvironment,
    initialPage,
  } = props;
  const { t } = useTranslation();
  const workspaceResourceName = useAppStore((s) => s.workspaceResourceName());
  // The app store's global database cache — populated by every fetch below
  // (upserted fresh) plus databases fetched elsewhere (e.g. Sync Schema's
  // deep-link preload) and not evicted by this picker's own project-parent
  // fetches. It resolves a selected value that is not on the current page, so
  // chips stay labeled across searches and `onChange` payloads carry the real,
  // fresh `Database`. Read non-reactively on purpose: `onChange` reads it live
  // at click time (payload always current), and every flow that sets a selected
  // value either populates the cache first (deep-link) or triggers a local
  // re-render (search -> setDatabases), so a selected option never lingers as a
  // synthesized label in practice.
  const getDatabaseByName = useAppStore((s) => s.getDatabaseByName);

  // Stabilize engines array to avoid re-fetching on every render.
  const enginesRef = useRef(allowedEngineTypeList);
  const stableEngines = useMemo(() => {
    const prev = enginesRef.current;
    if (
      prev &&
      allowedEngineTypeList &&
      prev.length === allowedEngineTypeList.length &&
      prev.every((e, i) => e === allowedEngineTypeList[i])
    ) {
      return prev;
    }
    enginesRef.current = allowedEngineTypeList;
    return allowedEngineTypeList;
  }, [allowedEngineTypeList]);

  const fetchPage = useCallback(
    async (query: string, pageToken: string) => {
      const result = await useAppStore.getState().fetchDatabases({
        parent: projectName ?? workspaceResourceName,
        filter: {
          environment: environmentName,
          engines: stableEngines,
          query,
        },
        pageSize: getDefaultPagination(),
        pageToken,
        silent: true,
      });
      return {
        items: result.databases,
        nextPageToken: result.nextPageToken,
      };
    },
    [projectName, environmentName, stableEngines, workspaceResourceName]
  );
  const {
    items: databases,
    search,
    hasMore,
    loading,
    loadError,
    loadingMore,
    loadMore,
  } = usePaginatedSelect({ fetchPage, initialPage });

  // The initial page answers the first search only: a later change to what
  // the list queries makes a new `search`, which loads.
  const seededSearch = useRef(initialPage ? search : undefined);
  useEffect(() => {
    if (seededSearch.current !== search) search("");
  }, [search]);

  const selectedValues: string[] = useMemo(() => {
    if (props.multiple === true) return props.value;
    return props.value ? [props.value] : [];
  }, [props.multiple, props.value]);

  // Resolve a database name to its real `Database`: current page first, then
  // the store cache. Returns undefined when neither has it (a never-fetched
  // value) so callers can synthesize a label / omit it from the payload.
  // The store upserts every fetched database into its global cache, so the
  // current page is always a subset of the cache — resolve straight from it.
  // getDatabaseByName returns an "unknown" placeholder on a miss (its name won't
  // equal what we asked for), which we treat as unresolved.
  const resolveDatabase = useCallback(
    (name: string): Database | undefined => {
      const cached = getDatabaseByName(name);
      return cached.name === name ? cached : undefined;
    },
    [getDatabaseByName]
  );

  // A search can hide the other database without resolving the ambiguity.
  const selectedCollisions = useRef(new Map<string, string>());
  const { options, instanceLabels, committedCollisions } = useMemo(() => {
    const page = new Map(databases.map((db) => [db.name, db]));
    const selected = new Set(selectedValues.filter(Boolean));
    const names = new Set([...page.keys(), ...selected]);
    const committedCollisions = new Map<string, string>();
    const instanceLabels = new Map<string, string>();
    const seen = new Set<string>();
    const collisions = new Set<string>();
    const targets = Array.from(names, (name) => {
      const database = page.get(name) ?? resolveDatabase(name);
      const { instance, instanceName, databaseName } =
        extractDatabaseResourceName(name);
      const title = database?.instanceResource?.title || instanceName;
      const label = `${title} / ${databaseName}`;
      if (seen.has(label)) collisions.add(label);
      seen.add(label);
      return { name, database, instance, title, label, databaseName };
    });

    const options = targets.map(
      ({
        name,
        database,
        instance,
        title,
        label,
        databaseName,
      }): ComboboxOption => {
        // An instance ID alone can repeat under different project parents.
        const ambiguous =
          collisions.has(label) ||
          (selected.has(name) &&
            selectedCollisions.current.get(name) === label);
        if (ambiguous && selected.has(name)) {
          committedCollisions.set(name, label);
        }
        const instanceLabel = ambiguous ? instance : title;
        instanceLabels.set(name, instanceLabel);
        const noEnvironment =
          requireEnvironment === true && !database?.effectiveEnvironment;
        return {
          value: name,
          label: database ? `${instanceLabel} / ${databaseName}` : name,
          selectedOnly: !page.has(name),
          disabled: noEnvironment,
          render: database
            ? (keyword) => (
                <DatabaseSelectOption
                  database={database}
                  instanceLabel={instanceLabel}
                  keyword={keyword}
                  disabledReason={
                    noEnvironment
                      ? t("database.select-no-environment")
                      : undefined
                  }
                />
              )
            : undefined,
        };
      }
    );
    return { options, instanceLabels, committedCollisions };
  }, [databases, selectedValues, requireEnvironment, resolveDatabase, t]);

  useEffect(() => {
    selectedCollisions.current = committedCollisions;
  }, [committedCollisions]);

  const commonProps = {
    placeholder: placeholder ?? t("database.select"),
    noResultsText: t("common.no-data"),
    onSearch: search,
    hasMore,
    loading,
    loadError,
    loadingMore,
    onLoadMore: loadMore,
    id,
    triggerRef,
    disabled,
    className,
    "aria-label": ariaLabel,
    "aria-labelledby": ariaLabelledBy,
    "aria-describedby": ariaDescribedBy,
    options,
  };

  if (props.multiple === true) {
    const onChange = props.onChange;
    return (
      <Combobox
        {...commonProps}
        multiple
        renderValue={({ value }) => (
          <span className="flex min-w-0 gap-1">
            <span className="min-w-0 shrink-[2] truncate" dir="rtl">
              <bdi>{instanceLabels.get(value)}</bdi>
            </span>
            <span className="shrink-0 text-control-light">/</span>
            <span className="min-w-0 truncate">
              {extractDatabaseResourceName(value).databaseName}
            </span>
          </span>
        )}
        value={props.value}
        onChange={(values) => {
          // Index-aligned with `values`; unresolved entries are undefined.
          onChange(
            values,
            values.map((v) => resolveDatabase(v))
          );
        }}
      />
    );
  }

  const onChange = props.onChange;
  return (
    <Combobox
      {...commonProps}
      value={props.value}
      onChange={(name) => onChange(name, resolveDatabase(name))}
      renderValue={(opt) => {
        const database = resolveDatabase(opt.value);
        if (!database) return <DatabaseTargetDisplay target={opt.value} />;
        return (
          <DatabaseTargetDisplay
            database={database}
            instanceLabel={instanceLabels.get(opt.value)}
          />
        );
      }}
    />
  );
}
