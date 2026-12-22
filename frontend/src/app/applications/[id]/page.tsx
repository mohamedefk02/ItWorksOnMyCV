"use client";

import { use, useCallback, useEffect, useState } from "react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface AppDetail {
  application: {
    id: string;
    company_name: string;
    job_title: string;
    status: string;
    original_url: string | null;
  };
  job_description: {
    source_type: string;
    raw_text: string;
    extraction_status: string;
    extraction_error: string | null;
    company_name: string;
    job_title: string;
    location: string;
    employment_type: string;
  } | null;
  research_status: string;
  analysis_status: string;
  matching_status: string;
}

export default function ApplicationOverviewPage({
  params,
}: {
  params: Promise<{ id: string }>;
}) {
  const { id } = use(params);
  const [data, setData] = useState<AppDetail | null>(null);
  const [company, setCompany] = useState("");
  const [title, setTitle] = useState("");
  const [location, setLocation] = useState("");
  const [rawText, setRawText] = useState("");
  const [status, setStatus] = useState("ingested");
  const [msg, setMsg] = useState<string | null>(null);

  const load = useCallback(async () => {
    const res = await apiFetch<AppDetail>(`/api/v1/applications/${id}`);
    setData(res);
    setStatus(res.application.status);
    setCompany(res.job_description?.company_name || res.application.company_name || "");
    setTitle(res.job_description?.job_title || res.application.job_title || "");
    setLocation(res.job_description?.location || "");
    setRawText(res.job_description?.raw_text || "");
  }, [id]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function saveJD() {
    await apiFetch(`/api/v1/applications/${id}/job-description`, {
      method: "PUT",
      body: JSON.stringify({
        company_name: company,
        job_title: title,
        location,
        raw_text: rawText,
        normalized_data: {},
      }),
    });
    setMsg("Job description saved.");
    await load();
  }

  async function saveStatus(next: string) {
    setStatus(next);
    await apiFetch(`/api/v1/applications/${id}`, {
      method: "PATCH",
      body: JSON.stringify({ status: next }),
    });
  }

  if (!data) {
    return <p className="text-sm text-muted-foreground">Loading application…</p>;
  }

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">
            {title || "Untitled role"}
          </h1>
          <p className="text-sm text-muted-foreground">{company || "Unknown company"}</p>
        </div>
        <select
          value={status}
          onChange={(e) => saveStatus(e.target.value)}
          className="h-9 rounded-md border border-border bg-white px-3 text-sm"
        >
          {["draft", "ingested", "researched", "analyzed", "matched", "tailored", "approved", "applied", "archived"].map(
            (s) => (
              <option key={s} value={s}>
                {s}
              </option>
            )
          )}
        </select>
      </div>

      <ApplicationTabs appId={id} />

      <div className="grid gap-3 sm:grid-cols-3">
        <Card>
          <CardHeader>
            <CardDescription>Company Research</CardDescription>
            <CardTitle><Badge variant="outline">{data.research_status || "not run"}</Badge></CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader>
            <CardDescription>Job Analysis</CardDescription>
            <CardTitle><Badge variant="outline">{data.analysis_status || "not run"}</Badge></CardTitle>
          </CardHeader>
        </Card>
        <Card>
          <CardHeader>
            <CardDescription>CV Matching</CardDescription>
            <CardTitle><Badge variant="outline">{data.matching_status || "not run"}</Badge></CardTitle>
          </CardHeader>
        </Card>
      </div>

      {data.job_description?.extraction_status === "failed" && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-4 text-sm text-amber-900">
          URL extraction failed: {data.job_description.extraction_error}. Paste the job description below and click Save.
        </div>
      )}

      {msg && <p className="text-xs text-emerald-700">{msg}</p>}

      <Card>
        <CardHeader>
          <CardTitle>Normalized Job Description</CardTitle>
          <CardDescription>Review and correct extracted details before researching and matching.</CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="grid gap-3 sm:grid-cols-3">
            <input
              value={company}
              onChange={(e) => setCompany(e.target.value)}
              placeholder="Company"
              className="h-9 rounded-md border border-border px-3 text-sm"
            />
            <input
              value={title}
              onChange={(e) => setTitle(e.target.value)}
              placeholder="Job title"
              className="h-9 rounded-md border border-border px-3 text-sm"
            />
            <input
              value={location}
              onChange={(e) => setLocation(e.target.value)}
              placeholder="Location"
              className="h-9 rounded-md border border-border px-3 text-sm"
            />
          </div>
          <textarea
            rows={12}
            value={rawText}
            onChange={(e) => setRawText(e.target.value)}
            className="w-full rounded-md border border-border p-3 text-sm"
          />
          <Button onClick={saveJD}>Save Changes</Button>
        </CardContent>
      </Card>
    </div>
  );
}
