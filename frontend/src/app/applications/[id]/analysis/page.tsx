"use client";

import { use, useCallback, useEffect, useState } from "react";
import { Sparkles } from "lucide-react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface AnalysisData {
  status?: string;
  mandatory_reqs?: { item: string; importance?: string; evidence?: string }[];
  preferred_reqs?: { item: string; evidence?: string }[];
  technical_skills?: string[];
  frameworks_languages?: string[];
  architecture_concepts?: string[];
  tools_infrastructure?: string[];
  responsibilities?: string[];
  ats_keywords?: { keyword: string; category: string }[];
  distinction_notes?: string[];
}

export default function JobAnalysisPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const [data, setData] = useState<AnalysisData | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const res = await apiFetch<AnalysisData>(`/api/v1/applications/${id}/job-analysis`);
    setData(res);
  }, [id]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function runAnalyze() {
    setBusy(true);
    setError(null);
    try {
      const res = await apiFetch<AnalysisData>(`/api/v1/applications/${id}/analyze-job`, {
        method: "POST",
      });
      setData(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Analysis failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Job Description Analysis</h1>
          <p className="text-sm text-muted-foreground">
            Separates genuinely mandatory requirements from contextual keywords.
          </p>
        </div>
        <Button onClick={runAnalyze} disabled={busy}>
          <Sparkles className="h-4 w-4" />
          {busy ? "Analyzing…" : "Analyze Job"}
        </Button>
      </div>

      <ApplicationTabs appId={id} />

      {error && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900">
          {error}
        </div>
      )}

      {data && data.status !== "none" ? (
        <div className="grid gap-4 md:grid-cols-2">
          <Card>
            <CardHeader><CardTitle>Mandatory Requirements</CardTitle></CardHeader>
            <CardContent className="space-y-2 text-sm">
              {(data.mandatory_reqs ?? []).map((r, i) => (
                <div key={i} className="rounded border border-border p-2.5">
                  <div className="flex items-center justify-between gap-2">
                    <span className="font-medium">{r.item}</span>
                    {r.importance && <Badge variant="danger">{r.importance}</Badge>}
                  </div>
                  {r.evidence && <p className="mt-1 text-xs text-muted-foreground">{r.evidence}</p>}
                </div>
              ))}
            </CardContent>
          </Card>

          <Card>
            <CardHeader><CardTitle>Preferred Requirements</CardTitle></CardHeader>
            <CardContent className="space-y-2 text-sm">
              {(data.preferred_reqs ?? []).map((r, i) => (
                <div key={i} className="rounded border border-border p-2.5">
                  <p className="font-medium">{r.item}</p>
                  {r.evidence && <p className="mt-1 text-xs text-muted-foreground">{r.evidence}</p>}
                </div>
              ))}
            </CardContent>
          </Card>

          <Card className="md:col-span-2">
            <CardHeader><CardTitle>ATS Keywords & Classification</CardTitle></CardHeader>
            <CardContent className="flex flex-wrap gap-2">
              {(data.ats_keywords ?? []).map((k, i) => (
                <Badge
                  key={i}
                  variant={
                    k.category === "required"
                      ? "default"
                      : k.category === "preferred"
                        ? "secondary"
                        : "outline"
                  }
                >
                  {k.keyword} · {k.category}
                </Badge>
              ))}
            </CardContent>
          </Card>

          <Card>
            <CardHeader><CardTitle>Languages & Frameworks</CardTitle></CardHeader>
            <CardContent className="flex flex-wrap gap-1.5">
              {(data.frameworks_languages ?? []).map((s, i) => <Badge key={i} variant="secondary">{s}</Badge>)}
            </CardContent>
          </Card>

          <Card>
            <CardHeader><CardTitle>Tools & Infrastructure</CardTitle></CardHeader>
            <CardContent className="flex flex-wrap gap-1.5">
              {(data.tools_infrastructure ?? []).map((s, i) => <Badge key={i} variant="outline">{s}</Badge>)}
            </CardContent>
          </Card>
        </div>
      ) : (
        <Card>
          <CardContent className="p-8 text-center text-sm text-muted-foreground">
            Click &quot;Analyze Job&quot; to extract requirements and ATS keywords.
          </CardContent>
        </Card>
      )}
    </div>
  );
}
