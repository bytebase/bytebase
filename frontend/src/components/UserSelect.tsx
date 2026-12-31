import { useCallback, useEffect, useMemo, useState } from "react";
import { Combobox, type ComboboxOption } from "@/components/ui/combobox";
import { usePaginatedSelect } from "@/hooks/usePaginatedSelect";
import { useAppStore } from "@/stores/app";
import { userNamePrefix } from "@/stores/modules/v1/common";
import { ALL_USERS_USER_EMAIL } from "@/types";
import type { User } from "@/types/proto-es/v1/user_service_pb";
import { getDefaultPagination, isValidEmail } from "@/utils";

interface UserSelectProps {
  /** Selected user's full name, e.g. "users/foo@bar.com" (or empty). */
  value: string;
  onChange: (value: string) => void;
  disabled?: boolean;
  placeholder?: string;
  className?: string;
  /** Include the `users/allUsers` synthetic account in the list. */
  includeAllUsers?: boolean;
}

function toOption(user: User): ComboboxOption {
  const label = user.title || user.email;
  return {
    value: user.name,
    label,
    description: user.email && user.email !== label ? user.email : undefined,
  };
}

export function UserSelect({
  value,
  onChange,
  disabled,
  placeholder,
  className,
  includeAllUsers,
}: UserSelectProps) {
  const listUsers = useAppStore((state) => state.listUsers);
  const getOrFetchUserByIdentifier = useAppStore(
    (state) => state.getOrFetchUserByIdentifier
  );
  const [selectedUser, setSelectedUser] = useState<User | undefined>(undefined);
  const [search, setSearch] = useState("");

  // Hydrate the selected user so its label renders even when it isn't in
  // the current search results.
  useEffect(() => {
    if (!value) {
      setSelectedUser(undefined);
      return;
    }
    let cancelled = false;
    getOrFetchUserByIdentifier({ identifier: value }).then((user) => {
      if (!cancelled) setSelectedUser(user);
    });
    return () => {
      cancelled = true;
    };
  }, [value, getOrFetchUserByIdentifier]);

  const fetchPage = useCallback(
    async (query: string, pageToken: string) => {
      const response = await listUsers({
        pageSize: getDefaultPagination(),
        pageToken,
        filter: { query },
      });
      return {
        items: response.users,
        nextPageToken: response.nextPageToken,
      };
    },
    [listUsers]
  );
  const {
    items: users,
    search: searchUsers,
    hasMore,
    loading,
    loadError,
    loadingMore,
    loadMore,
  } = usePaginatedSelect({ fetchPage });
  const handleSearch = useCallback(
    (query: string) => {
      setSearch(query);
      void searchUsers(query.trim());
    },
    [searchUsers]
  );

  const options: ComboboxOption[] = useMemo(() => {
    const list: ComboboxOption[] = [];
    const seen = new Set<string>();
    if (includeAllUsers) {
      list.push({
        value: `${userNamePrefix}${ALL_USERS_USER_EMAIL}`,
        label: ALL_USERS_USER_EMAIL,
      });
      seen.add(`${userNamePrefix}${ALL_USERS_USER_EMAIL}`);
    }
    for (const user of users) {
      if (seen.has(user.name)) continue;
      list.push(toOption(user));
      seen.add(user.name);
    }
    if (selectedUser && !seen.has(selectedUser.name)) {
      list.push({ ...toOption(selectedUser), selectedOnly: true });
      seen.add(selectedUser.name);
    }
    // Allow selecting arbitrary emails typed in the search box — same pattern
    // as AccountMultiSelect. Supports SaaS flows where admins grant access to
    // emails before signup (invited-but-not-yet-signed-in accounts).
    const trimmed = search.trim();
    if (isValidEmail(trimmed) && !users.some((u) => u.email === trimmed)) {
      const customName = `${userNamePrefix}${trimmed}`;
      if (!seen.has(customName)) {
        list.push({ value: customName, label: trimmed });
      }
    }
    return list;
  }, [users, selectedUser, includeAllUsers, search]);

  return (
    <Combobox
      value={value}
      onChange={onChange}
      options={options}
      onSearch={handleSearch}
      hasMore={hasMore}
      loading={loading}
      loadError={loadError}
      loadingMore={loadingMore}
      onLoadMore={loadMore}
      placeholder={placeholder}
      disabled={disabled}
      className={className}
    />
  );
}
