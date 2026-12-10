"use client";

import { FormAlert } from "@/components/client/form/form-alert";
import { Button } from "@/components/ui/button";

type EmployeeLoadErrorProps = {
  // The API's own message, already in Bahasa Indonesia ("Anda tidak punya akses …" for a member
  // limited to a property).
  message: string;
  onRetry: () => void;
};

// A page that did not load: the API's message and "Coba lagi".
export function EmployeeLoadError({
  message,
  onRetry,
}: EmployeeLoadErrorProps) {
  return (
    <div className="flex flex-col items-start gap-3">
      <FormAlert message={message} />
      <Button
        type="button"
        variant="outline"
        className="h-11 font-semibold"
        onClick={onRetry}
      >
        Coba lagi
      </Button>
    </div>
  );
}
