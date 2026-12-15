import { apiErrorMessage } from "@/lib/api/errors";

/** An API error under a form, or nothing. */
export function FormError({ error, fallback }: { error: unknown; fallback: string }) {
  if (!error) return null;
  return (
    <p className="text-destructive text-sm" role="alert">
      {apiErrorMessage(error, fallback)}
    </p>
  );
}
