"use client";

import { use, useCallback, useEffect, useState } from "react";
import { Check, CheckCircle2, RefreshCw, RotateCcw, Save, Sparkles, X } from "lucide-react";
import { ApplicationTabs } from "@/components/app-nav-tabs";
import { LatexEditor } from "@/components/latex-editor/latex-editor";
import { PDFPreview } from "@/components/pdf-preview/pdf-preview";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch, apiURL } from "@/lib/api";

interface TailoredItem {
  id: string;
  section_key: string;
  original_text: string;
  tailored_text: string;
  source_fact_ids: string[];
  change_type: string;
  rationale: string;
  decision: "pending" | "accepted" | "rejected" | "edited";
}

interface TailoredContent {
  professional_summary: string;
  selected_experiences: TailoredItem[];
  selected_projects: TailoredItem[];
  technical_skills: TailoredItem[];
  education: TailoredItem[];
  changes: string[];
  warnings: string[];
}

interface ValidationWarning {
  severity: "error" | "warning";
  code: string;
  item_id: string;
  message: string;
}

interface GenVer {
  id: string;
  version_number: number;
  status: string;
  tailored_content: TailoredContent;
  validation_warnings: ValidationWarning[];
  compile_status: string;
  has_pdf: boolean;
  page_count: number | null;
  baseline_page_count: number | null;
  layout_warnings: { type: string; message: string }[];
}

type GroupKey = "selected_experiences" | "selected_projects" | "technical_skills" | "education";

export default function TailorEditorPage({ params }: { params: Promise<{ id: string }> }) {
  const { id } = use(params);
  const [versions, setVersions] = useState<{ id: string; version_number: number; status: string }[]>([]);
  const [genVer, setGenVer] = useState<GenVer | null>(null);
  const [leftTab, setLeftTab] = useState<"content" | "latex">("content");
  const [sourceFiles, setSourceFiles] = useState<string[]>([]);
  const [activeFile, setActiveFile] = useState("");
  const [sourceCode, setSourceCode] = useState("");
  const [pdfRefresh, setPdfRefresh] = useState(0);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const loadGenVer = useCallback(async (genVerId: string) => {
    const gv = await apiFetch<GenVer>(`/api/v1/generated-versions/${genVerId}`);
    setGenVer(gv);
    try {
      const srcList = await apiFetch<{ files: string[] }>(`/api/v1/generated-versions/${genVerId}/source`);
      setSourceFiles(srcList.files);
      const target = srcList.files.find((f) => f.endsWith("main.tex")) ?? srcList.files[0];
      if (target) {
        setActiveFile(target);
        const doc = await apiFetch<{ content: string }>(
          `/api/v1/generated-versions/${genVerId}/source?path=${encodeURIComponent(target)}`
        );
        setSourceCode(doc.content);
      }
    } catch {
      // source not yet cloned
    }
  }, []);

  const loadVersions = useCallback(async () => {
    const res = await apiFetch<{ versions: { id: string; version_number: number; status: string }[] }>(
      `/api/v1/applications/${id}/generated`
    );
    setVersions(res.versions);
    if (res.versions.length > 0 && !genVer) {
      await loadGenVer(res.versions[0].id);
    }
  }, [id, genVer, loadGenVer]);

  useEffect(() => {
    loadVersions().catch(() => {});
  }, [loadVersions]);

  async function handleGenerate() {
    setBusy(true);
    setMsg(null);
    try {
      const created = await apiFetch<GenVer>(`/api/v1/applications/${id}/generate`, { method: "POST" });
      await loadGenVer(created.id);
      const res = await apiFetch<{ versions: { id: string; version_number: number; status: string }[] }>(
        `/api/v1/applications/${id}/generated`
      );
      setVersions(res.versions);
      setMsg("Generated new tailored CV draft with deterministic anti-hallucination checks.");
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "Generation failed.");
    } finally {
      setBusy(false);
    }
  }

  function mutateItem(group: GroupKey, itemId: string, updater: (it: TailoredItem) => TailoredItem) {
    if (!genVer) return;
    setGenVer({
      ...genVer,
      tailored_content: {
        ...genVer.tailored_content,
        [group]: (genVer.tailored_content[group] ?? []).map((it) => (it.id === itemId ? updater(it) : it)),
      },
    });
  }

  async function saveContent() {
    if (!genVer) return;
    setBusy(true);
    try {
      const res = await apiFetch<{ tailored_content: TailoredContent; validation_warnings: ValidationWarning[] }>(
        `/api/v1/generated-versions/${genVer.id}`,
        {
          method: "PATCH",
          body: JSON.stringify({ tailored_content: genVer.tailored_content }),
        }
      );
      setGenVer({
        ...genVer,
        tailored_content: res.tailored_content,
        validation_warnings: res.validation_warnings,
      });
      setMsg("Changes saved and re-validated.");
    } finally {
      setBusy(false);
    }
  }

  async function regenSection(group: GroupKey) {
    if (!genVer) return;
    setBusy(true);
    try {
      const res = await apiFetch<{ tailored_content: TailoredContent; validation_warnings: ValidationWarning[] }>(
        `/api/v1/generated-versions/${genVer.id}/sections/${group}/regenerate`,
        { method: "POST" }
      );
      setGenVer({
        ...genVer,
        tailored_content: res.tailored_content,
        validation_warnings: res.validation_warnings,
      });
      setMsg(`Regenerated ${group.replace("_", " ")}.`);
    } finally {
      setBusy(false);
    }
  }

  async function handleRenderCompile() {
    if (!genVer) return;
    setBusy(true);
    try {
      await saveContent();
      const res = await apiFetch<{ compile_status: string; has_pdf?: boolean; error?: string }>(
        `/api/v1/generated-versions/${genVer.id}/render-compile`,
        { method: "POST" }
      );
      await loadGenVer(genVer.id);
      setPdfRefresh((k) => k + 1);
      setMsg(res.compile_status === "succeeded" ? "Rendered & compiled cleanly." : `Compile failed: ${res.error ?? "check warnings"}`);
    } finally {
      setBusy(false);
    }
  }

  async function handleSaveLatex() {
    if (!genVer || !activeFile) return;
    setBusy(true);
    try {
      await apiFetch(`/api/v1/generated-versions/${genVer.id}/source`, {
        method: "PUT",
        body: JSON.stringify({ path: activeFile, content: sourceCode }),
      });
      setMsg(`Saved ${activeFile}. Click Render & Compile to rebuild PDF.`);
    } finally {
      setBusy(false);
    }
  }

  async function handleApprove() {
    if (!genVer) return;
    setBusy(true);
    try {
      await apiFetch(`/api/v1/generated-versions/${genVer.id}/approve`, { method: "POST" });
      await loadGenVer(genVer.id);
      setMsg("Version approved for final export.");
    } catch (e) {
      setMsg(e instanceof Error ? e.message : "Approval blocked.");
    } finally {
      setBusy(false);
    }
  }

  const groupLabels: { key: GroupKey; label: string }[] = [
    { key: "selected_experiences", label: "Experience" },
    { key: "selected_projects", label: "Projects" },
    { key: "technical_skills", label: "Technical Skills" },
    { key: "education", label: "Education" },
  ];

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-2xl font-semibold tracking-tight">Tailor & Preview</h1>
          <p className="text-sm text-muted-foreground">
            Review AI suggestions against original facts, splice deterministically into your LaTeX template, and preview the PDF.
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" onClick={handleGenerate} disabled={busy}>
            <Sparkles className="h-4 w-4" />
            {genVer ? "New Tailored Draft" : "Generate Tailored CV"}
          </Button>
          {genVer && (
            <>
              <Button variant="outline" onClick={handleRenderCompile} disabled={busy}>
                <RefreshCw className="h-4 w-4" />
                Render & Compile
              </Button>
              <Button onClick={handleApprove} disabled={busy}>
                <CheckCircle2 className="h-4 w-4" />
                {genVer.status === "approved" ? "Approved" : "Approve for Export"}
              </Button>
            </>
          )}
        </div>
      </div>

      <ApplicationTabs appId={id} />

      {msg && (
        <div className="rounded-md border border-border bg-neutral-50 px-4 py-2 text-sm">{msg}</div>
      )}

      {!genVer ? (
        <Card>
          <CardContent className="p-10 text-center text-sm text-muted-foreground">
            No tailored drafts yet. Click &quot;Generate Tailored CV&quot; to produce structured evidence-linked suggestions.
          </CardContent>
        </Card>
      ) : (
        <div className="grid gap-5 xl:grid-cols-2">
          {/* Left: Structured Content Review or LaTeX Source */}
          <div className="space-y-4">
            <div className="flex items-center justify-between gap-2">
              <div className="flex gap-1.5">
                <Button size="sm" variant={leftTab === "content" ? "default" : "outline"} onClick={() => setLeftTab("content")}>
                  Content Review
                </Button>
                <Button size="sm" variant={leftTab === "latex" ? "default" : "outline"} onClick={() => setLeftTab("latex")}>
                  LaTeX Source
                </Button>
              </div>
              <div className="flex items-center gap-2">
                {versions.length > 1 && (
                  <select
                    value={genVer.id}
                    onChange={(e) => loadGenVer(e.target.value)}
                    className="h-8 rounded-md border border-border bg-white px-2 text-xs"
                  >
                    {versions.map((v) => (
                      <option key={v.id} value={v.id}>
                        v{v.version_number} ({v.status})
                      </option>
                    ))}
                  </select>
                )}
                <Badge variant={genVer.status === "approved" ? "success" : "outline"}>
                  {genVer.status}
                </Badge>
              </div>
            </div>

            {(genVer.validation_warnings?.length ?? 0) > 0 && (
              <div className="space-y-1.5 rounded-md border border-amber-300 bg-amber-50 p-3 text-xs">
                <p className="font-semibold text-amber-900">
                  Validation Warnings ({genVer.validation_warnings.length})
                </p>
                {genVer.validation_warnings.map((w, i) => (
                  <p key={i} className={w.severity === "error" ? "text-red-700 font-medium" : "text-amber-800"}>
                    [{w.severity}] {w.code}: {w.message}
                  </p>
                ))}
              </div>
            )}

            {leftTab === "content" && (
              <div className="space-y-4">
                {groupLabels.map(({ key, label }) => {
                  const items = genVer.tailored_content?.[key] ?? [];
                  return (
                    <Card key={key}>
                      <CardHeader className="flex flex-row items-center justify-between py-3">
                        <CardTitle>{label}</CardTitle>
                        <Button size="sm" variant="outline" onClick={() => regenSection(key)} disabled={busy}>
                          Regenerate
                        </Button>
                      </CardHeader>
                      <CardContent className="space-y-3">
                        {items.map((it) => (
                          <div key={it.id} className="space-y-2 rounded-md border border-border p-3 text-xs">
                            <div className="flex items-center justify-between gap-2">
                              <Badge variant="outline">{it.change_type}</Badge>
                              <Badge
                                variant={
                                  it.decision === "accepted"
                                    ? "success"
                                    : it.decision === "rejected"
                                      ? "danger"
                                      : it.decision === "edited"
                                        ? "secondary"
                                        : "outline"
                                }
                              >
                                {it.decision}
                              </Badge>
                            </div>
                            {it.original_text && (
                              <p className="rounded bg-neutral-50 p-2 text-muted-foreground">
                                <span className="font-medium text-foreground">Original: </span>
                                {it.original_text}
                              </p>
                            )}
                            <textarea
                              rows={3}
                              value={it.tailored_text}
                              onChange={(e) =>
                                mutateItem(key, it.id, (cur) => ({
                                  ...cur,
                                  tailored_text: e.target.value,
                                  decision: "edited",
                                }))
                              }
                              className="w-full rounded border border-border p-2 text-xs"
                            />
                            <div className="flex flex-wrap items-center justify-between gap-2">
                              <span className="font-mono text-[10px] text-muted-foreground">
                                Sources: {(it.source_fact_ids ?? []).join(", ") || "NONE"}
                              </span>
                              <div className="flex gap-1">
                                <Button
                                  size="sm"
                                  variant="outline"
                                  onClick={() => mutateItem(key, it.id, (cur) => ({ ...cur, decision: "accepted" }))}
                                >
                                  <Check className="h-3 w-3" /> Accept
                                </Button>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  onClick={() => mutateItem(key, it.id, (cur) => ({ ...cur, decision: "rejected" }))}
                                >
                                  <X className="h-3 w-3" /> Reject
                                </Button>
                                <Button
                                  size="sm"
                                  variant="outline"
                                  onClick={() =>
                                    mutateItem(key, it.id, (cur) => ({
                                      ...cur,
                                      tailored_text: cur.original_text,
                                      decision: "edited",
                                    }))
                                  }
                                >
                                  <RotateCcw className="h-3 w-3" /> Restore
                                </Button>
                              </div>
                            </div>
                          </div>
                        ))}
                        {items.length === 0 && (
                          <p className="text-xs text-muted-foreground">No items in this section.</p>
                        )}
                      </CardContent>
                    </Card>
                  );
                })}
                <Button onClick={saveContent} disabled={busy}>
                  <Save className="h-4 w-4" />
                  Save & Re-validate Content
                </Button>
              </div>
            )}

            {leftTab === "latex" && (
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap gap-1">
                    {sourceFiles.map((f) => (
                      <button
                        key={f}
                        onClick={async () => {
                          setActiveFile(f);
                          const doc = await apiFetch<{ content: string }>(
                            `/api/v1/generated-versions/${genVer.id}/source?path=${encodeURIComponent(f)}`
                          );
                          setSourceCode(doc.content);
                        }}
                        className={`rounded border px-2 py-1 text-xs ${
                          activeFile === f ? "border-primary bg-primary text-primary-foreground" : "border-border bg-white"
                        }`}
                      >
                        {f}
                      </button>
                    ))}
                  </div>
                  <Button size="sm" onClick={handleSaveLatex} disabled={busy || !activeFile}>
                    <Save className="h-3.5 w-3.5" /> Save File
                  </Button>
                </div>
                <LatexEditor value={sourceCode} onChange={setSourceCode} className="h-[640px] w-full overflow-hidden rounded-md border border-border bg-white" />
              </div>
            )}
          </div>

          {/* Right: Live PDF.js Preview + Layout Warnings */}
          <div className="space-y-4">
            <PDFPreview
              url={genVer.has_pdf ? apiURL(`/api/v1/generated-versions/${genVer.id}/pdf`) : null}
              refreshKey={pdfRefresh}
              baselinePages={genVer.baseline_page_count}
            />
            {(genVer.layout_warnings?.length ?? 0) > 0 && (
              <Card>
                <CardHeader className="py-3">
                  <CardTitle>Layout & Compile Diagnostics</CardTitle>
                </CardHeader>
                <CardContent className="space-y-1.5 text-xs">
                  {genVer.layout_warnings.map((lw, i) => (
                    <p key={i} className={lw.type === "page_overflow" ? "font-medium text-amber-800" : "text-muted-foreground"}>
                      [{lw.type}] {lw.message}
                    </p>
                  ))}
                </CardContent>
              </Card>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
