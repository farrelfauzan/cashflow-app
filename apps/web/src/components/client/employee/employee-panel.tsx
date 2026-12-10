"use client";

import { useState } from "react";

import { FormSheet } from "@/components/client/form-sheet/form-sheet";
import { FormSheetContent } from "@/components/client/form-sheet/form-sheet-content";
import {
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
import type { Employee } from "@/lib/api/generated/model";
import type { EmployeePanelState, EmployeePermissions } from "./type";
import {
  EMPLOYEE_FORM_DESCRIPTION,
  EMPLOYEE_FORM_TITLES,
  employeeAddedNotice,
  employeeSavedNotice,
} from "./utils";

import { EmployeeForm } from "./employee-form";

type EmployeePanelProps = {
  orgId: string;
  permissions: EmployeePermissions;
  panel: EmployeePanelState;
  onPanelChange: (panel: EmployeePanelState) => void;
  onNotice: (notice: string) => void;
};

type OpenEmployeePanel = Exclude<EmployeePanelState, { kind: "closed" }>;

// "Tambah karyawan" and "Ubah data karyawan": from the right on iPad and desktop, a sheet from
// the bottom on the phone, which asks before a close drops unsaved changes.
export function EmployeePanel({
  orgId,
  permissions,
  panel,
  onPanelChange,
  onNotice,
}: EmployeePanelProps) {
  // The last panel that was open stays rendered while the sheet slides away.
  const [shown, setShown] = useState<OpenEmployeePanel | null>(null);
  if (panel.kind !== "closed" && panel !== shown) setShown(panel);
  const close = () => onPanelChange({ kind: "closed" });
  const mode = shown?.kind === "edit" ? "edit" : "create";
  const employee: Employee | undefined =
    shown?.kind === "edit" ? shown.employee : undefined;

  return (
    <FormSheet
      open={panel.kind !== "closed"}
      onOpenChange={(next) => {
        if (!next) close();
      }}
    >
      <FormSheetContent>
        <SheetHeader className="gap-1 border-b px-6 pt-6 pr-16 pb-4">
          <SheetTitle className="text-2xl font-bold">
            {EMPLOYEE_FORM_TITLES[mode]}
          </SheetTitle>
          <SheetDescription className="text-base text-muted-foreground">
            {EMPLOYEE_FORM_DESCRIPTION}
          </SheetDescription>
        </SheetHeader>
        {shown !== null && (
          <EmployeeForm
            key={employee?.id ?? "add"}
            orgId={orgId}
            employee={employee}
            permissions={permissions}
            onSaved={(saved) => {
              onNotice(
                mode === "create"
                  ? employeeAddedNotice(saved.name)
                  : employeeSavedNotice(saved.name),
              );
              close();
            }}
          />
        )}
      </FormSheetContent>
    </FormSheet>
  );
}
