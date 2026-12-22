"use client";

import { use, useEffect, useState } from "react";
import { Download } from "lucide-react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch, apiURL } from "@/lib/api";

interface GenSummary {
  id: string;
  version_number: number;
  status: string;
  compile_status: string;
}

export default function ExportsPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const [versions, setVersions] = useState<GenSummary[]>([]);

  useEffect(() => {
    apiFetch<{ versions: GenSummary[] }>(`/api/v1/applications/${id}/generated`)
      .then((res) => setVersions(res.versions))
      .catch(() => {});
  }, [id]);

  const active = versions[0];

  const downloads = [
    { type: "pdf", label: "Final Tailored PDF", desc: "Compiled ATS-friendly PDF preserving original layout." },
    { type: "tex", label: "Tailored .tex Source", desc: "Entry LaTeX file with deterministically spliced content." },
    { type: "zip", label: "Complete LaTeX Project ZIP", desc: "All .tex, .cls, .sty, fonts, and assets ready for Overleaf/local builds." },
    { type: "research-json", label: "Company Research Report (JSON)", desc: "Structured findings with evidence labels." },
    { type: "matching-json", label: "Matching Report (JSON)", desc: "Strong/partial/missing skills linked to master CV facts." },
  ];

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Exports</h1>
        <p className="text-sm text-muted-foreground">
          Download compiled outputs, LaTeX source bundles, and research/matching reports.
        </p>
      </div>

      <ApplicationTabs appId={id} />

      {!active ? (
        <Card>
          <CardContent className="p-8 text-center text-sm text-muted-foreground">
            Generate and compile a tailored CV version in &quot;Tailor &amp; Preview&quot; first.
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-4 sm:grid-cols-2">
          {downloads.map((d) => (
            <Card key={d.type}>
              <CardHeader>
                <CardTitle>{d.label}</CardTitle>
                <CardDescription>{d.desc}</CardDescription>
              </CardHeader>
              <CardContent>
                <a href={apiURL(`/api/v1/generated-versions/${active.id}/export/${d.type}`)}>
                  <Button variant="outline" size="sm">
                    <Download className="h-3.5 w-3.5" />
                    Download
                  </Button>
                </a>
              </CardContent>
            </Card>
          ))}
        </div>
      )}
    </div>
  );
}
