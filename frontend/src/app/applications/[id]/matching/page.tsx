"use client";

import { use, useCallback, useEffect, useState } from "react";
import { GitCompare } from "lucide-react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface MatchData {
  status?: string;
  overall_summary?: string;
  strong_matches?: { requirement: string; explanation: string; source_fact_ids?: string[]; evidence_level?: string }[];
  partial_matches?: { requirement: string; gap: string; explanation: string }[];
  missing_skills?: { skill: string; priority: string; note: string }[];
  recommended_experiences?: { fact_id: string; reason: string; priority: string }[];
  recommended_projects?: { fact_id: string; reason: string; priority: string }[];
}

export default function MatchingPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const [data, setData] = useState<MatchData | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const load = useCallback(async () => {
    const res = await apiFetch<MatchData>(`/api/v1/applications/${id}/matching`);
    setData(res);
  }, [id]);

  useEffect(() => {
    load().catch(() => {});
  }, [load]);

  async function runMatch() {
    setBusy(true);
    setError(null);
    try {
      const res = await apiFetch<MatchData>(`/api/v1/applications/${id}/match`, {
        method: "POST",
      });
      setData(res);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Matching failed");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-5xl space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Evidence-Based CV Matching</h1>
          <p className="text-sm text-muted-foreground">
            Every recommendation is traced to master CV facts; missing skills are stated honestly.
          </p>
        </div>
        <Button onClick={runMatch} disabled={busy}>
          <GitCompare className="h-4 w-4" />
          {busy ? "Matching…" : "Run CV Matching"}
        </Button>
      </div>

      <ApplicationTabs appId={id} />

      {error && (
        <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-sm text-amber-900">
          {error}
        </div>
      )}

      {data && data.status !== "none" ? (
        <div className="space-y-4">
          {data.overall_summary && (
            <Card>
              <CardHeader><CardTitle>Overall Summary</CardTitle></CardHeader>
              <CardContent className="text-sm">{data.overall_summary}</CardContent>
            </Card>
          )}
          <div className="grid gap-4 md:grid-cols-3">
            <Card>
              <CardHeader><CardTitle>Strong Matches ({data.strong_matches?.length ?? 0})</CardTitle></CardHeader>
              <CardContent className="space-y-2 text-xs">
                {(data.strong_matches ?? []).map((m, i) => (
                  <div key={i} className="rounded border border-emerald-200 bg-emerald-50/50 p-2.5">
                    <p className="font-medium text-emerald-900">{m.requirement}</p>
                    <p className="mt-1 text-emerald-800">{m.explanation}</p>
                    {m.evidence_level && <Badge variant="success" className="mt-1.5">{m.evidence_level}</Badge>}
                  </div>
                ))}
              </CardContent>
            </Card>

            <Card>
              <CardHeader><CardTitle>Partial Matches ({data.partial_matches?.length ?? 0})</CardTitle></CardHeader>
              <CardContent className="space-y-2 text-xs">
                {(data.partial_matches ?? []).map((m, i) => (
                  <div key={i} className="rounded border border-amber-200 bg-amber-50/50 p-2.5">
                    <p className="font-medium text-amber-900">{m.requirement}</p>
                    <p className="mt-1 text-amber-800">{m.explanation}</p>
                    {m.gap && <p className="mt-1 text-[11px] text-amber-700">Gap: {m.gap}</p>}
                  </div>
                ))}
              </CardContent>
            </Card>

            <Card>
              <CardHeader><CardTitle>Missing Skills ({data.missing_skills?.length ?? 0})</CardTitle></CardHeader>
              <CardContent className="space-y-2 text-xs">
                {(data.missing_skills ?? []).map((m, i) => (
                  <div key={i} className="rounded border border-border bg-neutral-50 p-2.5">
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium">{m.skill}</span>
                      <Badge variant="outline">{m.priority}</Badge>
                    </div>
                    <p className="mt-1 text-muted-foreground">{m.note}</p>
                  </div>
                ))}
              </CardContent>
            </Card>
          </div>
        </div>
      ) : (
        <Card>
          <CardContent className="p-8 text-center text-sm text-muted-foreground">
            Run Job Analysis first, then click &quot;Run CV Matching&quot;.
          </CardContent>
        </Card>
      )}
    </div>
  );
}
