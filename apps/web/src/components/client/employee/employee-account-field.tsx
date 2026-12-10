"use client";

import { useState, type Ref } from "react";

import { SearchSelectField } from "@/components/client/form/search-select-field";
import { useDebouncedValue } from "@/components/client/form/use-debounced-value";
import { toFormError } from "@/lib/api/form-error";
import { useListMembers } from "@/lib/api/generated/members/members";
import {
  ACCOUNT_HINT,
  accountOptions,
  MEMBER_LIST_LABEL,
  MEMBER_SEARCH_PLACEHOLDER,
  MEMBERS_LOADING_TEXT,
  NO_ACCOUNT,
  NO_ACCOUNT_LABEL,
  NO_MEMBER_FOUND_TEXT,
} from "./utils";

type EmployeeAccountFieldProps = {
  orgId: string;
  triggerRef: Ref<HTMLButtonElement>;
  // A member id, or "none".
  value: string;
  // The linked member's name when the form opened, for the trigger while the list does not hold
  // that member (a search, or a member disabled since).
  initialLabel: string | undefined;
  onValueChange: (value: string) => void;
  error: string | undefined;
  disabled: boolean;
};

// "Akun di aplikasi (opsional)": "Tanpa akun" or one of the organization's active members, found
// by name on the server.
export function EmployeeAccountField({
  orgId,
  triggerRef,
  value,
  initialLabel,
  onValueChange,
  error,
  disabled,
}: EmployeeAccountFieldProps) {
  const [search, setSearch] = useState("");
  const typed = search.trim();
  const settled = useDebouncedValue(typed);
  const q = typed === "" ? "" : settled;
  const members = useListMembers(
    orgId,
    { status: "active", pageSize: 20, ...(q === "" ? {} : { q }) },
    { query: { refetchOnMount: "always" } },
  );
  // "Tanpa akun" leads the full list; a search shows only the members it finds.
  const allOptions = accountOptions(members.data?.items ?? []);
  const options = q === "" ? allOptions : allOptions.slice(1);
  const [pickedLabel, setPickedLabel] = useState(initialLabel);
  const searching = (typed !== "" && settled !== typed) || members.isLoading;

  return (
    <SearchSelectField
      triggerRef={triggerRef}
      label="Akun di aplikasi (opsional)"
      value={value}
      selectedLabel={value === NO_ACCOUNT ? NO_ACCOUNT_LABEL : pickedLabel}
      placeholder={NO_ACCOUNT_LABEL}
      options={options}
      onValueChange={(next) => {
        setPickedLabel(options.find((option) => option.value === next)?.label);
        onValueChange(next);
      }}
      search={search}
      onSearchChange={setSearch}
      searchPlaceholder={MEMBER_SEARCH_PLACEHOLDER}
      listLabel={MEMBER_LIST_LABEL}
      loading={searching}
      loadingText={MEMBERS_LOADING_TEXT}
      emptyText={
        members.isError
          ? toFormError(members.error, []).message
          : NO_MEMBER_FOUND_TEXT
      }
      listNote={null}
      hint={ACCOUNT_HINT}
      error={error}
      disabled={disabled}
    />
  );
}
