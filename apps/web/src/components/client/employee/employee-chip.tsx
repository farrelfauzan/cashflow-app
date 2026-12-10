"use client";

import type { ReactNode } from "react";

import { cn } from "@/lib/utils";

type EmployeeChipProps = {
  // "accent" for an account that is linked; "neutral" for "Tanpa akun" and "Berhenti …".
  tone: "accent" | "neutral";
  children: ReactNode;
};

// A small label in the employee list and on the employee's page.
export function EmployeeChip({ tone, children }: EmployeeChipProps) {
  return (
    <span
      className={cn(
        "inline-flex min-h-7 items-center rounded-lg px-2.5 text-sm font-semibold whitespace-nowrap md:text-base",
        tone === "accent"
          ? "bg-accent text-primary"
          : "bg-secondary text-muted-foreground",
      )}
    >
      {children}
    </span>
  );
}
