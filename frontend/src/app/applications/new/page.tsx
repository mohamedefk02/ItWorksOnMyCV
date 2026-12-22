"use client";

import { useState } from "react";
import { useRouter } from "next/navigation";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

type Mode = "text" | "url" | "file" | "manual";

export default function NewApplicationPage() {
  const router = useRouter();
  const [mode, setMode] = useState<Mode>("text");
  const [company, setCompany] = useState("");
  const [title, setTitle] = useState("");
  const [rawText, setRawText] = useState("");
  const [url, setUrl] = useState("");
  const [file, setFile] = useState<File | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function handleSubmit() {
    setBusy(true);
    setError(null);
    try {
      const app = await apiFetch<{ id: string }>("/api/v1/applications", {
        method: "POST",
        body: JSON.stringify({
          company_name: company,
          job_title: title,
          original_url: mode === "url" ? url : "",
        }),
      });

      if (mode === "text" || mode === "manual") {
        await apiFetch(`/api/v1/applications/${app.id}/ingest/text`, {
          method: "POST",
          body: JSON.stringify({
            source_type: mode,
            company_name: company,
            job_title: title,
            raw_text: rawText,
          }),
        });
      } else if (mode === "url") {
        await apiFetch(`/api/v1/applications/${app.id}/ingest/url`, {
          method: "POST",
          body: JSON.stringify({ url }),
        });
      } else if (mode === "file") {
        if (!file) throw new Error("Select a PDF, DOCX, or screenshot image.");
        const fd = new FormData();
        fd.append("file", file);
        await apiFetch(`/api/v1/applications/${app.id}/ingest/file`, {
          method: "POST",
          body: fd,
        });
      }

      router.push(`/applications/${app.id}`);
    } catch (e) {
      setError(e instanceof Error ? e.message : "Failed to ingest job opportunity.");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-3xl space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">New Job Application</h1>
        <p className="text-sm text-muted-foreground">
          Ingest a job opportunity from plain text, URL, PDF, DOCX, screenshot, or manual entry.
        </p>
      </div>

      <div className="flex flex-wrap gap-2">
        {(
          [
            ["text", "Paste Text"],
            ["url", "Job URL"],
            ["file", "Upload PDF / DOCX / Image"],
            ["manual", "Manual Entry"],
          ] as [Mode, string][]
        ).map(([m, label]) => (
          <Button key={m} variant={mode === m ? "default" : "outline"} size="sm" onClick={() => setMode(m)}>
            {label}
          </Button>
        ))}
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Job Source Details</CardTitle>
          <CardDescription>
            {mode === "url"
              ? "If a site blocks automated extraction, you'll be prompted to paste or upload instead—no fabricated content."
              : "All inputs are normalized into a single structured job description."}
          </CardDescription>
        </CardHeader>
        <CardContent className="space-y-4">
          {mode !== "url" && mode !== "file" && (
            <div className="grid gap-3 sm:grid-cols-2">
              <div className="space-y-1">
                <label className="text-xs font-medium">Company name</label>
                <input
                  value={company}
                  onChange={(e) => setCompany(e.target.value)}
                  placeholder="e.g. Stripe"
                  className="h-9 w-full rounded-md border border-border px-3 text-sm"
                />
              </div>
              <div className="space-y-1">
                <label className="text-xs font-medium">Job title</label>
                <input
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g. Backend Engineer Intern"
                  className="h-9 w-full rounded-md border border-border px-3 text-sm"
                />
              </div>
            </div>
          )}

          {(mode === "text" || mode === "manual") && (
            <div className="space-y-1">
              <label className="text-xs font-medium">Job description</label>
              <textarea
                rows={12}
                value={rawText}
                onChange={(e) => setRawText(e.target.value)}
                placeholder="Paste the complete job posting here…"
                className="w-full rounded-md border border-border p-3 text-sm"
              />
            </div>
          )}

          {mode === "url" && (
            <div className="space-y-1">
              <label className="text-xs font-medium">Job posting URL</label>
              <input
                type="url"
                value={url}
                onChange={(e) => setUrl(e.target.value)}
                placeholder="https://company.com/careers/role"
                className="h-9 w-full rounded-md border border-border px-3 text-sm"
              />
            </div>
          )}

          {mode === "file" && (
            <div className="space-y-2 rounded-md border border-dashed border-border p-6 text-center">
              <input
                type="file"
                accept=".pdf,.docx,.png,.jpg,.jpeg,.webp"
                onChange={(e) => setFile(e.target.files?.[0] ?? null)}
                className="text-sm"
              />
              <p className="text-xs text-muted-foreground">
                Supports PDF, DOCX, and screenshots (PNG/JPG/WEBP via Gemini vision OCR).
              </p>
            </div>
          )}

          {error && (
            <div className="rounded-md border border-amber-300 bg-amber-50 p-3 text-xs text-amber-900">
              {error}
            </div>
          )}

          <Button onClick={handleSubmit} disabled={busy}>
            {busy ? "Ingesting…" : "Create & Normalize Application"}
          </Button>
        </CardContent>
      </Card>
    </div>
  );
}
