"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { ArrowRight, FileText, PlusCircle } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface AppSummary {
  id: string;
  company_name: string;
  job_title: string;
  status: string;
  updated_at: string;
}

interface UsageSummary {
  calls: number;
  input_tokens: number;
  output_tokens: number;
  estimated_cost_usd: number;
}

export default function DashboardPage() {
  const [masterCount, setMasterCount] = useState(0);
  const [apps, setApps] = useState<AppSummary[]>([]);
  const [usage, setUsage] = useState<UsageSummary>({
    calls: 0,
    input_tokens: 0,
    output_tokens: 0,
    estimated_cost_usd: 0,
  });

  useEffect(() => {
    apiFetch<{ master_cvs: unknown[] }>("/api/v1/master-cvs")
      .then((d) => setMasterCount(d.master_cvs.length))
      .catch(() => {});
    apiFetch<{ applications: AppSummary[] }>("/api/v1/applications")
      .then((d) => setApps(d.applications))
      .catch(() => {});
    apiFetch<UsageSummary>("/api/v1/usage")
      .then(setUsage)
      .catch(() => {});
  }, []);

  const approvedCount = apps.filter((a) => a.status === "approved" || a.status === "applied").length;

  return (
    <div className="mx-auto max-w-6xl space-y-8">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Dashboard</h1>
          <p className="text-sm text-muted-foreground">
            Evidence-driven LaTeX CV tailoring powered by Gemini and isolated compilation.
          </p>
        </div>
        <div className="flex gap-2">
          <Link href="/master-cv">
            <Button variant="outline">
              <FileText className="h-4 w-4" />
              Master CV
            </Button>
          </Link>
          <Link href="/applications/new">
            <Button>
              <PlusCircle className="h-4 w-4" />
              New Application
            </Button>
          </Link>
        </div>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Card>
          <CardHeader>
            <CardDescription>Master CVs</CardDescription>
            <CardTitle className="text-2xl">{masterCount}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader>
            <CardDescription>Applications</CardDescription>
            <CardTitle className="text-2xl">{apps.length}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader>
            <CardDescription>Approved / Applied</CardDescription>
            <CardTitle className="text-2xl">{approvedCount}</CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader>
            <CardDescription>Gemini API Usage</CardDescription>
            <CardTitle className="text-2xl">
              ${usage.estimated_cost_usd.toFixed(4)}
            </CardTitle>
          </CardHeader>
          <CardContent>
            <p className="text-xs text-muted-foreground">
              {usage.calls} calls · {usage.input_tokens + usage.output_tokens} tokens
            </p>
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-center justify-between">
          <div>
            <CardTitle>Recent Applications</CardTitle>
            <CardDescription>Continue researching, matching, editing, or exporting.</CardDescription>
          </div>
          <Link href="/applications" className="text-xs font-medium text-muted-foreground hover:text-foreground">
            View all →
          </Link>
        </CardHeader>
        <CardContent>
          {apps.length === 0 ? (
            <div className="rounded-md border border-dashed border-border p-8 text-center">
              <p className="text-sm text-muted-foreground">
                No applications yet. Start by uploading your master LaTeX CV, then add a job opportunity.
              </p>
            </div>
          ) : (
            <div className="divide-y divide-border">
              {apps.slice(0, 6).map((app) => (
                <Link
                  key={app.id}
                  href={`/applications/${app.id}`}
                  className="flex items-center justify-between py-3 text-sm transition-colors hover:bg-neutral-50"
                >
                  <div>
                    <p className="font-medium">{app.job_title || "Untitled role"}</p>
                    <p className="text-xs text-muted-foreground">{app.company_name || "Unknown company"}</p>
                  </div>
                  <div className="flex items-center gap-3">
                    <Badge variant="outline">{app.status}</Badge>
                    <ArrowRight className="h-4 w-4 text-muted-foreground" />
                  </div>
                </Link>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
