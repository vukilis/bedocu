import { DownloadIcon } from "lucide-react";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import { API_BASE } from "@/lib/api/client";
import { apiErrorMessage } from "@/lib/api/errors";
import { type OpenApi, useOpenApi } from "@/lib/api/openapi";
import { ApiGuide } from "./ApiGuide";
import { ApiReference } from "./ApiReference";

/**
 * Settings → Developer → API docs: a short guide (ApiGuide) and every
 * endpoint (ApiReference), drawn from GET /api/v1/openapi.json.
 */
export function ApiDocsPanel() {
  const spec = useOpenApi();
  if (spec.isPending) return <Skeleton className="h-64" />;
  if (spec.isError) {
    return (
      <Card>
        <CardHeader>
          <CardTitle>API docs</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col items-start gap-3">
          <p className="text-destructive text-sm" role="alert">
            {apiErrorMessage(spec.error, "Could not load the API description.")}
          </p>
          <Button variant="outline" onClick={() => void spec.refetch()}>
            Try again
          </Button>
        </CardContent>
      </Card>
    );
  }
  return <Docs spec={spec.data} />;
}

function Docs({ spec }: { spec: OpenApi }) {
  // The address the reader uses works for them; BEDOCU_BASE_URL may not.
  const base = window.location.origin;
  return (
    <>
      <Card>
        <CardHeader className="max-sm:grid-cols-1!">
          <CardTitle>API docs</CardTitle>
          <CardDescription>
            Use bedocu from scripts and other apps. This describes the version you are running (
            {spec.info.version}).
          </CardDescription>
          <CardAction className="max-sm:col-start-1 max-sm:row-span-1 max-sm:row-start-3 max-sm:justify-self-start">
            <Button variant="outline" asChild>
              <a href={`${API_BASE}/openapi.json`} download="bedocu-openapi.json">
                <DownloadIcon /> OpenAPI file
              </a>
            </Button>
          </CardAction>
        </CardHeader>
        <CardContent>
          <ApiGuide spec={spec} base={base} />
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Endpoints</CardTitle>
          <CardDescription>
            Addresses start with {base}
            {API_BASE}. Open one for its fields and an example.
          </CardDescription>
        </CardHeader>
        <CardContent>
          <ApiReference spec={spec} base={base} />
        </CardContent>
      </Card>
    </>
  );
}
