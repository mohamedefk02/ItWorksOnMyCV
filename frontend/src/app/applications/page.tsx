"use client";

import { useCallback, useEffect, useState } from "react";
import Link from "next/link";
import { Trash2 } from "lucide-react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface AppRow {
  id: string;
  company_name: string;
  job_title: string;
  status: string;
  updated_at: string;
}

const statuses = ["", "draft", "ingested", "researched", "analyzed", "matched", "tailored", "approved", "applied", "archived"];

export default function ApplicationsHistoryPage() {
  const [apps, setApps] = useState<AppRow[]>([]);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");

  const load = useCallback(async () => {
    const q = new URLSearchParams();
    if (search) q.set("search", search);
    if (status) q.set("status", status);
    const res = await apiFetch<{ applications: AppRow[] }>(`/api/v1/applications?${q.toString()}`);
    setApps(res.applications);
  }, [search, status]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function handleDelete(id: string) {
    await apiFetch(`/api/v1/applications/${id}`, { method: "DELETE" });
    await load();
  }

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Application History</h1>
          <p className="text-sm text-muted-foreground">
            Revisit previous opportunities, research reports, matching analyses, and tailored CV versions.
          </p>
        </div>
        <Link href="/applications/new">
          <Button>New Application</Button>
        </Link>
      </div>

      <div className="flex flex-wrap gap-2">
        <input
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          placeholder="Search company or role…"
          className="h-9 flex-1 min-w-[200px] rounded-md border border-border px-3 text-sm"
        />
        <select
          value={status}
          onChange={(e) => setStatus(e.target.value)}
          className="h-9 rounded-md border border-border bg-white px-3 text-sm"
        >
          {statuses.map((s) => (
            <option key={s || "all"} value={s}>
              {s || "All statuses"}
            </option>
          ))}
        </select>
      </div>

      <Card>
        <CardContent className="divide-y divide-border p-0">
          {apps.map((app) => (
            <div key={app.id} className="flex items-center justify-between gap-4 px-5 py-3.5 text-sm">
              <Link href={`/applications/${app.id}`} className="min-w-0 flex-1">
                <p className="truncate font-medium hover:underline">{app.job_title || "Untitled role"}</p>
                <p className="truncate text-xs text-muted-foreground">{app.company_name || "Unknown company"}</p>
              </Link>
              <div className="flex items-center gap-3">
                <Badge variant="outline">{app.status}</Badge>
                <span className="hidden text-xs text-muted-foreground sm:inline">
                  {new Date(app.updated_at).toLocaleDateString()}
                </span>
                <button
                  onClick={() => handleDelete(app.id)}
                  title="Delete application"
                  className="rounded p-1 text-muted-foreground hover:bg-red-50 hover:text-red-600"
                >
                  <Trash2 className="h-4 w-4" />
                </button>
              </div>
            </div>
          ))}
          {apps.length === 0 && (
            <p className="p-8 text-center text-sm text-muted-foreground">No matching applications found.</p>
          )}
        </CardContent>
      </Card>
    </div>
  );
}
