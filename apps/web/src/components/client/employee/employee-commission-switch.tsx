"use client";

import { useId, type Ref } from "react";

import { FieldError } from "@/components/client/form/field-error";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { COMMISSION_HINT, COMMISSION_LABEL } from "./utils";

type EmployeeCommissionSwitchProps = {
  switchRef: Ref<HTMLButtonElement>;
  checked: boolean;
  onCheckedChange: (checked: boolean) => void;
  error: string | undefined;
  // Off and disabled while no account is chosen: commission needs one.
  disabled: boolean;
};

// "Dapat komisi tagih": a switch row with its hint, as tall as a touch target.
export function EmployeeCommissionSwitch({
  switchRef,
  checked,
  onCheckedChange,
  error,
  disabled,
}: EmployeeCommissionSwitchProps) {
  const id = useId();
  const switchId = `${id}-switch`;
  const nameId = `${id}-name`;
  const hintId = `${id}-hint`;
  const errorId = `${id}-error`;

  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-3">
        <Label
          htmlFor={switchId}
          className="min-h-11 min-w-0 flex-1 flex-col items-start justify-center gap-0.5 text-base leading-normal font-semibold md:text-[17px]"
        >
          <span id={nameId}>{COMMISSION_LABEL}</span>
          <span
            id={hintId}
            className="text-[15px] font-normal text-muted-foreground md:text-base"
          >
            {COMMISSION_HINT}
          </span>
        </Label>
        <Switch
          ref={switchRef}
          id={switchId}
          checked={checked}
          onCheckedChange={onCheckedChange}
          disabled={disabled}
          aria-labelledby={nameId}
          aria-describedby={
            error !== undefined ? `${hintId} ${errorId}` : hintId
          }
          aria-invalid={error !== undefined}
          className="relative h-7 w-12 after:absolute after:-inset-x-1 after:-inset-y-2.5 after:content-[''] data-[size=default]:h-7 data-[size=default]:w-12 [&>span]:size-6!"
        />
      </div>
      {error !== undefined && <FieldError id={errorId} message={error} />}
    </div>
  );
}
