"use client";

import { useQueryClient } from "@tanstack/react-query";
import { useId, useState } from "react";
import { useController } from "react-hook-form";

import { DateField } from "@/components/client/form/date-field";
import { FieldError } from "@/components/client/form/field-error";
import { FormAlert } from "@/components/client/form/form-alert";
import { RupiahField } from "@/components/client/form/rupiah-field";
import { SelectField } from "@/components/client/form/select-field";
import { useApiForm } from "@/components/client/form/use-api-form";
import {
  FIELD_HINT_CLASS,
  FIELD_LABEL_CLASS,
  INPUT_CLASS,
} from "@/components/client/form/utils";
import { notify } from "@/components/client/toast/notify";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { SheetClose } from "@/components/ui/sheet";
import type { Employee } from "@/lib/api/generated/model";
import {
  getGetEmployeeQueryKey,
  getListEmployeesQueryKey,
  useCreateEmployee,
  useUpdateEmployee,
} from "@/lib/api/generated/payroll/payroll";
import { useListProperties } from "@/lib/api/generated/properties/properties";
import { jakartaToday } from "@/lib/format/date";
import type { EmployeePermissions } from "./type";
import {
  ALL_PROPERTIES_LABEL,
  EMPLOYEE_FORM_API_FIELDS,
  EMPLOYEE_FORM_SUBMIT,
  EMPLOYEE_NAME_MAX_LENGTH,
  employeeAddedToast,
  employeeFormSchema,
  employeeFormValues,
  employeeSavedToast,
  ENDED_ON_HINT,
  JOB_TITLE_MAX_LENGTH,
  JOB_TITLE_PLACEHOLDER,
  NO_ACCOUNT,
  PHONE_HINT,
  propertyOptions,
  toEmployeeCreate,
  toEmployeeUpdate,
} from "./utils";

import { EmployeeAccountField } from "./employee-account-field";
import { EmployeeCommissionSwitch } from "./employee-commission-switch";

type EmployeeFormProps = {
  orgId: string;
  // The employee being changed; none when adding.
  employee: Employee | undefined;
  permissions: EmployeePermissions;
  onSaved: (employee: Employee) => void;
};

// "Tambah karyawan" and "Ubah data karyawan": name, WhatsApp number, job title and place, the
// first base pay and start date (adding only; the base pay changes on the employee's page and the
// start date never), the last day (editing only), the app account and commission. The save button
// sits in the panel's footer and submits the form through its `form` attribute.
export function EmployeeForm({
  orgId,
  employee,
  permissions,
  onSaved,
}: EmployeeFormProps) {
  const id = useId();
  const formId = `${id}-form`;
  const mode = employee === undefined ? "create" : "edit";
  const queryClient = useQueryClient();
  const [today] = useState(() => jakartaToday(new Date()));
  const { form, field, showApiError, alert } = useApiForm({
    schema: employeeFormSchema(mode),
    defaultValues: employeeFormValues(employee, today),
    apiFields: EMPLOYEE_FORM_API_FIELDS,
  });
  const { control, clearErrors, setValue } = form;
  const { errors } = form.formState;
  const nameError = errors.name?.message;
  const phoneError = errors.phone?.message;
  const jobTitleError = errors.jobTitle?.message;
  // In the form's order, which is the order a failed check focuses them in.
  const { field: property } = useController({ control, name: "propertyId" });
  const { field: basePay } = useController({ control, name: "basePay" });
  const { field: startedOn } = useController({ control, name: "startedOn" });
  const { field: endedOn } = useController({ control, name: "endedOn" });
  const { field: account } = useController({ control, name: "membershipId" });
  const { field: commission } = useController({
    control,
    name: "commissionEligible",
  });

  const properties = useListProperties(
    orgId,
    { pageSize: 100 },
    { query: { enabled: permissions.canReadProperties } },
  );
  const placeOptions = propertyOptions(
    permissions.canReadProperties ? (properties.data?.items ?? []) : [],
    employee,
  );

  const invalidateList = () =>
    queryClient.invalidateQueries({
      queryKey: getListEmployeesQueryKey(orgId),
    });
  // The toasts are raised here, not in mutate()'s callbacks, so they show even when the panel
  // closed while the request ran.
  const create = useCreateEmployee({
    mutation: {
      onSuccess: (saved) => {
        notify(employeeAddedToast(saved.name));
        return invalidateList();
      },
    },
  });
  const update = useUpdateEmployee({
    mutation: {
      onSuccess: (saved) => {
        notify(employeeSavedToast(saved.name));
        return Promise.all([
          invalidateList(),
          queryClient.invalidateQueries({
            queryKey: getGetEmployeeQueryKey(orgId, saved.id),
          }),
        ]);
      },
    },
  });
  const saving = create.isPending || update.isPending;
  const hasAccount = account.value !== NO_ACCOUNT && account.value !== "";

  const submit = form.handleSubmit((output) => {
    if (saving) return;
    const options = { onSuccess: onSaved, onError: showApiError };
    if (employee === undefined) {
      create.mutate({ orgId, data: toEmployeeCreate(output) }, options);
    } else {
      update.mutate(
        { orgId, employeeId: employee.id, data: toEmployeeUpdate(output) },
        options,
      );
    }
  });

  return (
    <>
      <form
        id={formId}
        noValidate
        onSubmit={submit}
        data-slot="form-sheet-body"
        className="flex min-h-0 flex-1 flex-col gap-[18px] overflow-y-auto px-6 py-5"
      >
        {alert !== undefined && <FormAlert message={alert} />}

        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-name`} className={FIELD_LABEL_CLASS}>
            Nama lengkap
          </Label>
          <Input
            id={`${id}-name`}
            type="text"
            autoComplete="off"
            maxLength={EMPLOYEE_NAME_MAX_LENGTH}
            placeholder="Contoh: Pak Darto Sulistyo"
            {...field("name")}
            disabled={saving}
            aria-invalid={nameError !== undefined}
            aria-describedby={
              nameError !== undefined ? `${id}-name-error` : undefined
            }
            className={INPUT_CLASS}
          />
          {nameError !== undefined && (
            <FieldError id={`${id}-name-error`} message={nameError} />
          )}
        </div>

        <div className="flex flex-col gap-2">
          <Label htmlFor={`${id}-phone`} className={FIELD_LABEL_CLASS}>
            Nomor WhatsApp
          </Label>
          <Input
            id={`${id}-phone`}
            type="tel"
            inputMode="tel"
            autoComplete="off"
            placeholder="0812-3456-7890"
            {...field("phone")}
            disabled={saving}
            aria-invalid={phoneError !== undefined}
            aria-describedby={
              phoneError !== undefined
                ? `${id}-phone-error ${id}-phone-hint`
                : `${id}-phone-hint`
            }
            className={INPUT_CLASS}
          />
          {phoneError !== undefined && (
            <FieldError id={`${id}-phone-error`} message={phoneError} />
          )}
          <p id={`${id}-phone-hint`} className={FIELD_HINT_CLASS}>
            {PHONE_HINT}
          </p>
        </div>

        <div className="flex flex-col gap-[18px] md:grid md:grid-cols-2 md:items-start md:gap-x-4">
          <div className="flex min-w-0 flex-col gap-2">
            <Label htmlFor={`${id}-job`} className={FIELD_LABEL_CLASS}>
              Peran
            </Label>
            <Input
              id={`${id}-job`}
              type="text"
              autoComplete="off"
              maxLength={JOB_TITLE_MAX_LENGTH}
              placeholder={JOB_TITLE_PLACEHOLDER}
              {...field("jobTitle")}
              disabled={saving}
              aria-invalid={jobTitleError !== undefined}
              aria-describedby={
                jobTitleError !== undefined ? `${id}-job-error` : undefined
              }
              className={INPUT_CLASS}
            />
            {jobTitleError !== undefined && (
              <FieldError id={`${id}-job-error`} message={jobTitleError} />
            )}
          </div>
          <SelectField
            triggerRef={property.ref}
            label="Tempat"
            value={property.value}
            placeholder={ALL_PROPERTIES_LABEL}
            options={placeOptions}
            onValueChange={(next) => {
              property.onChange(next);
              clearErrors("propertyId");
            }}
            hint={null}
            error={errors.propertyId?.message}
            disabled={saving}
          />
        </div>

        {mode === "create" && (
          <div className="flex flex-col gap-[18px] md:grid md:grid-cols-[minmax(0,1fr)_minmax(0,1.3fr)] md:items-start md:gap-x-4">
            <RupiahField
              inputRef={basePay.ref}
              label="Gaji pokok"
              name="basePay"
              placeholder="0"
              hint="Per bulan."
              value={basePay.value}
              onChange={(text) => {
                basePay.onChange(text);
                clearErrors("basePay");
              }}
              error={errors.basePay?.message}
              disabled={saving}
            />
            <DateField
              inputRef={startedOn.ref}
              label="Mulai bekerja"
              name="startedOn"
              value={startedOn.value}
              onChange={(date) => {
                startedOn.onChange(date);
                clearErrors("startedOn");
              }}
              hint={null}
              error={errors.startedOn?.message}
              disabled={saving}
            />
          </div>
        )}

        {mode === "edit" && (
          <div className="flex flex-col gap-2">
            <DateField
              inputRef={endedOn.ref}
              label="Hari terakhir bekerja (opsional)"
              name="endedOn"
              value={endedOn.value}
              min={employee?.startedOn}
              onChange={(date) => {
                endedOn.onChange(date);
                clearErrors("endedOn");
              }}
              hint={ENDED_ON_HINT}
              error={errors.endedOn?.message}
              disabled={saving}
            />
            {endedOn.value !== "" && (
              <Button
                type="button"
                variant="ghost"
                disabled={saving}
                onClick={() => {
                  setValue("endedOn", "", { shouldDirty: true });
                  clearErrors("endedOn");
                }}
                className="h-11 self-start px-3 text-base font-semibold text-primary"
              >
                Kosongkan tanggal
              </Button>
            )}
          </div>
        )}

        {permissions.canReadMembers && (
          <EmployeeAccountField
            orgId={orgId}
            triggerRef={account.ref}
            value={account.value}
            initialLabel={employee?.memberName}
            onValueChange={(next) => {
              account.onChange(next);
              // Commission needs an account: it goes off with it.
              if (next === NO_ACCOUNT) {
                setValue("commissionEligible", false, { shouldDirty: true });
              }
              clearErrors(["membershipId", "commissionEligible"]);
            }}
            error={errors.membershipId?.message}
            disabled={saving}
          />
        )}

        <EmployeeCommissionSwitch
          switchRef={commission.ref}
          checked={hasAccount && commission.value}
          onCheckedChange={(on) => {
            commission.onChange(on);
            clearErrors("commissionEligible");
          }}
          error={errors.commissionEligible?.message}
          disabled={saving || !hasAccount}
        />
      </form>
      <div
        data-slot="form-sheet-footer"
        className="flex gap-2.5 border-t px-6 py-4"
      >
        <SheetClose asChild>
          <Button
            type="button"
            variant="outline"
            className="h-13 flex-1 rounded-xl border-[1.5px] bg-card text-[17px] font-semibold"
          >
            Batal
          </Button>
        </SheetClose>
        <Button
          type="submit"
          form={formId}
          disabled={saving}
          className="h-13 flex-2 rounded-xl px-3 text-[17px] font-semibold whitespace-normal"
        >
          {saving ? "Menyimpan…" : EMPLOYEE_FORM_SUBMIT[mode]}
        </Button>
      </div>
    </>
  );
}
