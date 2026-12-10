"use client";

import { LINKED_ACCOUNT_LABEL, NO_ACCOUNT_LABEL } from "./utils";

import { EmployeeChip } from "./employee-chip";

type EmployeeAccountChipProps = {
  hasAccount: boolean;
};

// "Terhubung" for an employee linked to a member of the app, "Tanpa akun" otherwise.
export function EmployeeAccountChip({ hasAccount }: EmployeeAccountChipProps) {
  return hasAccount ? (
    <EmployeeChip tone="accent">{LINKED_ACCOUNT_LABEL}</EmployeeChip>
  ) : (
    <EmployeeChip tone="neutral">{NO_ACCOUNT_LABEL}</EmployeeChip>
  );
}
