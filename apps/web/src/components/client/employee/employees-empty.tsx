"use client";

import { Plus } from "lucide-react";

import { Button } from "@/components/ui/button";
import { ADD_EMPLOYEE_TEXT } from "./utils";

type EmployeesEmptyProps = {
  // employee:manage for the whole organization. The header hides its button meanwhile, so the
  // screen keeps one primary action.
  canAdd: boolean;
  onAdd: () => void;
};

// The organization has no employee yet.
export function EmployeesEmpty({ canAdd, onAdd }: EmployeesEmptyProps) {
  return (
    <div className="flex flex-col items-center gap-3 rounded-[14px] border bg-card px-5 py-8 text-center md:rounded-2xl md:px-7 md:py-11">
      <p className="text-base leading-[1.55] text-muted-foreground md:text-[17px]">
        Belum ada karyawan.
      </p>
      {canAdd && (
        <Button
          type="button"
          onClick={onAdd}
          className="h-12 rounded-xl px-5 text-[17px] font-semibold"
        >
          <Plus aria-hidden="true" className="size-5" strokeWidth={2.2} />
          {ADD_EMPLOYEE_TEXT}
        </Button>
      )}
    </div>
  );
}
