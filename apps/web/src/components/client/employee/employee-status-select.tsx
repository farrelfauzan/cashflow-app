"use client";

import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { EmployeeStatusChoice } from "./type";
import { STATUS_OPTIONS } from "./utils";

type EmployeeStatusSelectProps = {
  value: EmployeeStatusChoice;
  onValueChange: (value: EmployeeStatusChoice) => void;
};

// "Masih bekerja" (the default), "Sudah berhenti" or "Semua".
export function EmployeeStatusSelect({
  value,
  onValueChange,
}: EmployeeStatusSelectProps) {
  return (
    <Select
      value={value}
      onValueChange={(next) => {
        const picked = STATUS_OPTIONS.find((option) => option.value === next);
        if (picked !== undefined) onValueChange(picked.value);
      }}
    >
      <SelectTrigger
        aria-label="Filter status"
        className="w-full rounded-xl border-[1.5px] bg-card px-3.5 text-[15px] data-[size=default]:h-12 md:text-[17px] lg:w-[200px]"
      >
        <SelectValue />
      </SelectTrigger>
      <SelectContent position="popper">
        {STATUS_OPTIONS.map((option) => (
          <SelectItem
            key={option.value}
            value={option.value}
            className="min-h-11 text-base"
          >
            {option.label}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  );
}
