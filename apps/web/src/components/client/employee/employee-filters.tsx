"use client";

import { ListSearchField } from "@/components/client/list/list-search-field";
import { ListSortSelect } from "@/components/client/list/list-sort-select";
import type { ListUrl } from "@/components/client/list/type";
import { SEARCH_PARAM } from "@/components/client/list/utils";
import type { EmployeeSort, EmployeeStatusChoice } from "./type";
import { SEARCH_LABEL, SORT_OPTIONS, STATUS_PARAM, statusParam } from "./utils";

import { EmployeeStatusSelect } from "./employee-status-select";

type EmployeeFiltersProps = {
  // The search as typed, from the URL.
  search: string;
  status: EmployeeStatusChoice;
  sort: EmployeeSort;
  onChange: ListUrl["change"];
};

// Search and status on one line on iPad, then "Urutkan". Each change goes into the URL and the API
// narrows or orders the list.
export function EmployeeFilters({
  search,
  status,
  sort,
  onChange,
}: EmployeeFiltersProps) {
  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:gap-3">
        <div className="lg:min-w-0 lg:flex-1">
          <ListSearchField
            value={search}
            label={SEARCH_LABEL}
            onSearch={(q) => onChange({ [SEARCH_PARAM]: q }, { replace: true })}
          />
        </div>
        <EmployeeStatusSelect
          value={status}
          onValueChange={(next) =>
            onChange({ [STATUS_PARAM]: statusParam(next) })
          }
        />
      </div>
      <ListSortSelect options={SORT_OPTIONS} value={sort} onChange={onChange} />
    </div>
  );
}
