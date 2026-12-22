"use client";

import { use, useCallback, useEffect, useState } from "react";
import { ExternalLink, Search } from "lucide-react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface Source {
  id?: string;
  source_id?: string;
  url: string;
  title: string;
  snippet: string;
  publisher: string;
}

interface ResearchData {
  status: string;
  error_message?: string | null;
  report?: {
    overview?: string;
    business_domain?: string;
    products_and_services?: string[];
    main_technical_activities?: string[];
    tech_stack?: { technology: string; evidence_type: string; confidence: string; notes?: string }[];
    recent_projects?: { summary: string; evidence_type: string; confidence: string }[];
    engineering_environment?: string;
    missing_information?: string[];
  };
  sources: Source[];
}

export default function ResearchPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const [data, setData] = useState<ResearchData | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const res = await apiFetch<ResearchData>(`/api/v1/applications/${id}/research`);
    setData(res);
  }, [id]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function runResearch() {
    setBusy(true);
    setError(null);
    try {
      const res = await apiFetch<ResearchData>(`/api/v1/applications/${id}/research`, {
        method: "POST",
      });
      setData(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Research failed");
    } finally {
      setBusy(false);
    }
  }

  const report = data?.report;

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Company Research</h1>
          <p className="text-sm text-muted-foreground">
            Web-grounded intelligence distinguishing verified facts, reasonable inferences, and JD-only mentions.
          </p>
        </div>
        <Button onClick={runResearch} disabled={busy}>
          <Search className="h-4 w-4" />
          {busy ? "Researching…" : "Run Company Research"}
        </Button>
      </div>

      <ApplicationTabs appId={id} />

      {error && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900">
          {error}
        </div>
      )}

      {report ? (
        <div className="space-y-4">
          <Card>
            <CardHeader>
              <CardTitle>Overview & Domain</CardTitle>
              <CardDescription>{report.business_domain}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-3 text-sm">
              <p>{report.overview}</p>
              {report.engineering_environment && (
                <div>
                  <p className="font-medium">Engineering Environment</p>
                  <p className="text-muted-foreground">{report.engineering_environment}</p>
                </div>
              )}
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>Technology Stack & Evidence</CardTitle>
              <CardDescription>
                Technologies appearing only in the job description are marked separately.
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-2">
              {(report.tech_stack ?? []).map((t, i) => (
                <div key={i} className="flex flex-wrap items-center justify-between gap-2 rounded border border-border p-2.5 text-sm">
                  <div>
                    <span className="font-medium">{t.technology}</span>
                    {t.notes && <p className="text-xs text-muted-foreground">{t.notes}</p>}
                  </div>
                  <div className="flex gap-1.5">
                    <Badge variant={t.evidence_type === "verified_fact" ? "success" : "warning"}>
                      {t.evidence_type}
                    </Badge>
                    <Badge variant="outline">{t.confidence}</Badge>
                  </div>
                </div>
              ))}
            </CardContent>
          </Card>

          {(report.missing_information?.length ?? 0) > 0 && (
            <Card>
              <CardHeader><CardTitle>Missing Information</CardTitle></CardHeader>
              <CardContent>
                <ul className="list-disc space-y-1 pl-5 text-sm text-muted-foreground">
                  {report.missing_information!.map((m, i) => <li key={i}>{m}</li>)}
                </ul>
              </CardContent>
            </Card>
          )}
        </div>
      ) : (
        <Card>
          <CardContent className="p-8 text-center text-sm text-muted-foreground">
            No research report yet. Requires `SEARCH_API_KEY` and `GEMINI_API_KEY`.
          </CardContent>
        </Card>
      )}

      {(data?.sources?.length ?? 0) > 0 && (
        <Card>
          <CardHeader><CardTitle>Retrieved Sources ({data!.sources.length})</CardTitle></CardHeader>
          <CardContent className="space-y-2">
            {data!.sources.map((s, i) => (
              <a
                key={s.id ?? s.source_id ?? i}
                href={s.url}
                target="_blank"
                rel="noreferrer"
                className="block rounded-md border border-border p-3 text-sm hover:bg-neutral-50"
              >
                <div className="flex items-center justify-between gap-2">
                  <span className="font-medium">{s.title || s.url}</span>
                  <ExternalLink className="h-3.5 w-3.5 shrink-0 text-muted-foreground" />
                </div>
                <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{s.snippet}</p>
              </a>
            ))}
          </CardContent>
        </Card>
      )}
    </div>
  );
}
