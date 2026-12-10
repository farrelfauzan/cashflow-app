"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useId } from "react";
import { Controller } from "react-hook-form";

import { DateField } from "@/components/client/form/date-field";
import { FormAlert } from "@/components/client/form/form-alert";
import { RupiahField } from "@/components/client/form/rupiah-field";
import { useApiForm } from "@/components/client/form/use-api-form";
import { notify } from "@/components/client/toast/notify";
import { Button } from "@/components/ui/button";
import {
  getGetEmployeeQueryKey,
  getListEmployeePayQueryKey,
  getListEmployeesQueryKey,
  useSetEmployeePay,
} from "@/lib/api/generated/payroll/payroll";
import {
  NEW_PAY_TITLE,
  PAY_FORM_API_FIELDS,
  payDefaultDate,
  payFormSchema,
  paySavedToast,
} from "./utils";

type EmployeePayFormProps = {
  orgId: string;
  employeeId: string;
  // "Today" in Jakarta: the default first day, kept within the employee's working days.
  today: string;
  // The employee's first and (when set) last day: the dates "Berlaku mulai" offers.
  startedOn: string;
  endedOn: string | undefined;
  onSaved: () => void;
};

// "Gaji pokok baru": a new base pay from a date. Base pays are never changed; this adds a row to
// the history. "Berlaku mulai" offers the employee's working days only; the API still refuses a
// date before the start date or after the last day, under the field.
export function EmployeePayForm({
  orgId,
  employeeId,
  today,
  startedOn,
  endedOn,
  onSaved,
}: EmployeePayFormProps) {
  const id = useId();
  const queryClient = useQueryClient();
  const defaults = {
    basePay: "",
    effectiveFrom: payDefaultDate(today, startedOn, endedOn),
  };
  const { form, showApiError, alert } = useApiForm({
    schema: payFormSchema,
    defaultValues: defaults,
    apiFields: PAY_FORM_API_FIELDS,
  });

  // The history, the employee's base pay in force and the list's column all change.
  const save = useSetEmployeePay({
    mutation: {
      onSuccess: (pay) => {
        notify(paySavedToast(pay));
        return Promise.all(
          [
            getListEmployeePayQueryKey(orgId, employeeId),
            getGetEmployeeQueryKey(orgId, employeeId),
            getListEmployeesQueryKey(orgId),
          ].map((queryKey) => queryClient.invalidateQueries({ queryKey })),
        );
      },
    },
  });
  const saving = save.isPending;

  const submit = form.handleSubmit((input) => {
    if (saving) return;
    save.mutate(
      { orgId, employeeId, data: input },
      {
        onSuccess: () => {
          form.reset(defaults);
          onSaved();
        },
        onError: showApiError,
      },
    );
  });

  return (
    <form
      noValidate
      onSubmit={submit}
      aria-labelledby={`${id}-title`}
      className="flex flex-col gap-[18px]"
    >
      <h3
        id={`${id}-title`}
        className="text-[15px] leading-normal font-semibold md:text-base"
      >
        {NEW_PAY_TITLE}
      </h3>
      {alert !== undefined && <FormAlert message={alert} />}
      <Controller
        control={form.control}
        name="basePay"
        render={({ field, fieldState }) => (
          <RupiahField
            inputRef={field.ref}
            label="Gaji pokok"
            name="basePay"
            placeholder="0"
            hint="Per bulan."
            value={field.value}
            onChange={(text) => {
              field.onChange(text);
              form.clearErrors("basePay");
            }}
            error={fieldState.error?.message}
            disabled={saving}
          />
        )}
      />
      <Controller
        control={form.control}
        name="effectiveFrom"
        render={({ field, fieldState }) => (
          <DateField
            inputRef={field.ref}
            label="Berlaku mulai"
            name="effectiveFrom"
            value={field.value}
            min={startedOn}
            max={endedOn}
            onChange={(date) => {
              field.onChange(date);
              form.clearErrors("effectiveFrom");
            }}
            hint="Gaji pokok lama tetap tercatat di riwayat."
            error={fieldState.error?.message}
            disabled={saving}
          />
        )}
      />
      <Button
        type="submit"
        disabled={saving}
        className="h-13 rounded-xl px-5 text-[17px] font-semibold whitespace-normal"
      >
        {saving ? "Menyimpan…" : "Simpan gaji pokok"}
      </Button>
    </form>
  );
}
