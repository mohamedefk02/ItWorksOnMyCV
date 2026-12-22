"use client";

import { useCallback, useEffect, useState } from "react";
import { Check, RefreshCw, Save, Upload } from "lucide-react";
import { LatexEditor } from "@/components/latex-editor/latex-editor";
import { PDFPreview } from "@/components/pdf-preview/pdf-preview";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch, apiURL } from "@/lib/api";

interface MasterCV {
  id: string;
  name: string;
  active_version_id: string | null;
  version_count: number;
}

interface CVVersion {
  id: string;
  master_cv_id: string;
  version_number: number;
  entry_file: string;
  detected_engine: string;
  parse_status: string;
  parse_confidence: number | null;
  compile_status: string;
  baseline_page_count: number | null;
  has_pdf: boolean;
  notes: string;
}

interface Fact {
  id: string;
  fact_type: string;
  original_text: string;
  is_verified: boolean;
}

interface Section {
  id: string;
  section_key: string;
  section_type: string;
  title: string;
  source_file: string;
  facts: Fact[];
}

export default function MasterCVPage() {
  const [list, setList] = useState<MasterCV[]>([]);
  const [selectedCV, setSelectedCV] = useState<MasterCV | null>(null);
  const [versions, setVersions] = useState<CVVersion[]>([]);
  const [selectedVer, setSelectedVer] = useState<CVVersion | null>(null);
  const [newName, setNewName] = useState("");
  const [uploadFile, setUploadFile] = useState<File | null>(null);
  const [uploadNotes, setUploadNotes] = useState("");
  const [files, setFiles] = useState<string[]>([]);
  const [activeFile, setActiveFile] = useState<string>("");
  const [sourceCode, setSourceCode] = useState("");
  const [sections, setSections] = useState<Section[]>([]);
  const [tab, setTab] = useState<"source" | "facts" | "pdf">("source");
  const [pdfRefresh, setPdfRefresh] = useState(0);
  const [message, setMessage] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const loadList = useCallback(async () => {
    const res = await apiFetch<{ master_cvs: MasterCV[] }>("/api/v1/master-cvs");
    setList(res.master_cvs);
    if (!selectedCV && res.master_cvs.length > 0) {
      setSelectedCV(res.master_cvs[0]);
    }
  }, [selectedCV]);

  useEffect(() => {
    loadList().catch(() => {});
  }, [loadList]);

  const loadCVDetail = useCallback(async (id: string) => {
    const res = await apiFetch<{ master_cv: MasterCV; versions: CVVersion[] }>(`/api/v1/master-cvs/${id}`);
    setSelectedCV(res.master_cv);
    setVersions(res.versions);
    if (res.versions.length > 0) {
      const active =
        res.versions.find((v) => v.id === res.master_cv.active_version_id) ?? res.versions[0];
      setSelectedVer(active);
    } else {
      setSelectedVer(null);
    }
  }, []);

  useEffect(() => {
    if (selectedCV?.id) {
      loadCVDetail(selectedCV.id).catch(() => {});
    }
  }, [selectedCV?.id, loadCVDetail]);

  const loadVersionData = useCallback(async (ver: CVVersion) => {
    const [fList, factsRes] = await Promise.all([
      apiFetch<{ entry_file: string; files: string[] }>(`/api/v1/cv-versions/${ver.id}/files`),
      apiFetch<{ sections: Section[] }>(`/api/v1/cv-versions/${ver.id}/facts`),
    ]);
    setFiles(fList.files);
    setSections(factsRes.sections);
    const target = fList.files.includes(fList.entry_file) ? fList.entry_file : fList.files[0];
    if (target) {
      setActiveFile(target);
      const doc = await apiFetch<{ content: string }>(
        `/api/v1/cv-versions/${ver.id}/files?path=${encodeURIComponent(target)}`
      );
      setSourceCode(doc.content);
    }
  }, []);

  useEffect(() => {
    if (selectedVer) {
      loadVersionData(selectedVer).catch(() => {});
    }
  }, [selectedVer, loadVersionData]);

  async function handleCreateCV() {
    if (!newName.trim()) return;
    setBusy(true);
    try {
      const created = await apiFetch<MasterCV>("/api/v1/master-cvs", {
        method: "POST",
        body: JSON.stringify({ name: newName.trim() }),
      });
      setNewName("");
      await loadList();
      setSelectedCV(created);
      setMessage(`Created "${created.name}". Now upload a .tex file or ZIP project.`);
    } finally {
      setBusy(false);
    }
  }

  async function handleUpload() {
    if (!selectedCV || !uploadFile) return;
    setBusy(true);
    setMessage(null);
    try {
      const fd = new FormData();
      fd.append("file", uploadFile);
      fd.append("notes", uploadNotes);
      const res = await apiFetch<{ version: CVVersion; parse: { status: string; confidence: number; warnings: string[] } }>(
        `/api/v1/master-cvs/${selectedCV.id}/versions`,
        { method: "POST", body: fd }
      );
      setUploadFile(null);
      setUploadNotes("");
      await loadCVDetail(selectedCV.id);
      setSelectedVer(res.version);
      setMessage(
        `Uploaded v${res.version.version_number} (${res.parse.status}, confidence ${Math.round(res.parse.confidence * 100)}%).`
      );
    } catch (e) {
      setMessage(e instanceof Error ? e.message : "Upload failed");
    } finally {
      setBusy(false);
    }
  }

  async function handleSelectFile(relPath: string) {
    if (!selectedVer) return;
    setActiveFile(relPath);
    const doc = await apiFetch<{ content: string }>(
      `/api/v1/cv-versions/${selectedVer.id}/files?path=${encodeURIComponent(relPath)}`
    );
    setSourceCode(doc.content);
  }

  async function handleSaveNewVersion() {
    if (!selectedCV || !selectedVer || !activeFile) return;
    setBusy(true);
    try {
      const created = await apiFetch<CVVersion>(`/api/v1/master-cvs/${selectedCV.id}/versions/edit`, {
        method: "POST",
        body: JSON.stringify({
          base_version_id: selectedVer.id,
          file_path: activeFile,
          content: sourceCode,
          notes: `Edited ${activeFile}`,
        }),
      });
      await loadCVDetail(selectedCV.id);
      setSelectedVer(created);
      setMessage(`Saved as immutable version v${created.version_number}. Previous version preserved.`);
    } finally {
      setBusy(false);
    }
  }

  async function handleSetActive(verId: string) {
    if (!selectedCV) return;
    await apiFetch(`/api/v1/master-cvs/${selectedCV.id}/active-version`, {
      method: "POST",
      body: JSON.stringify({ version_id: verId }),
    });
    await loadCVDetail(selectedCV.id);
    setMessage("Active master version updated.");
  }

  async function handleCompile(engine?: string) {
    if (!selectedVer) return;
    setBusy(true);
    try {
      const updated = await apiFetch<CVVersion>(`/api/v1/cv-versions/${selectedVer.id}/compile`, {
        method: "POST",
        body: JSON.stringify(engine ? { engine } : {}),
      });
      setSelectedVer(updated);
      setPdfRefresh((k) => k + 1);
      setMessage(`Baseline compile: ${updated.compile_status}`);
    } finally {
      setBusy(false);
    }
  }

  async function toggleVerifyFact(fact: Fact) {
    if (!selectedVer) return;
    await apiFetch(`/api/v1/cv-versions/${selectedVer.id}/facts/${fact.id}`, {
      method: "PATCH",
      body: JSON.stringify({ is_verified: !fact.is_verified }),
    });
    await loadVersionData(selectedVer);
  }

  return (
    <div className="mx-auto max-w-6xl space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">Master CV</h1>
        <p className="text-sm text-muted-foreground">
          Upload and version your LaTeX CV project. Original versions are immutable and never overwritten during tailoring.
        </p>
      </div>

      {message && (
        <div className="rounded-md border border-border bg-neutral-50 px-4 py-2.5 text-sm">{message}</div>
      )}

      <div className="grid gap-6 lg:grid-cols-3">
        <Card>
          <CardHeader>
            <CardTitle>Profiles</CardTitle>
            <CardDescription>Create or select a master CV profile.</CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <div className="flex gap-2">
              <input
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                placeholder="e.g. Software Engineer Master"
                className="h-9 flex-1 rounded-md border border-border px-3 text-sm"
              />
              <Button size="sm" onClick={handleCreateCV} disabled={busy || !newName.trim()}>
                Add
              </Button>
            </div>
            <div className="space-y-1.5">
              {list.map((cv) => (
                <button
                  key={cv.id}
                  onClick={() => setSelectedCV(cv)}
                  className={`flex w-full items-center justify-between rounded-md border px-3 py-2 text-left text-sm ${
                    selectedCV?.id === cv.id
                      ? "border-primary bg-neutral-50 font-medium"
                      : "border-border hover:bg-neutral-50"
                  }`}
                >
                  <span className="truncate">{cv.name}</span>
                  <Badge variant="outline">{cv.version_count ?? 0}v</Badge>
                </button>
              ))}
              {list.length === 0 && (
                <p className="text-xs text-muted-foreground">No master CVs created yet.</p>
              )}
            </div>

            {selectedCV && (
              <div className="space-y-2 border-t border-border pt-4">
                <p className="text-xs font-medium">Upload new version (.tex or .zip)</p>
                <input
                  type="file"
                  accept=".tex,.zip"
                  onChange={(e) => setUploadFile(e.target.files?.[0] ?? null)}
                  className="w-full text-xs"
                />
                <input
                  value={uploadNotes}
                  onChange={(e) => setUploadNotes(e.target.value)}
                  placeholder="Version notes (optional)"
                  className="h-8 w-full rounded-md border border-border px-2.5 text-xs"
                />
                <Button size="sm" className="w-full" onClick={handleUpload} disabled={busy || !uploadFile}>
                  <Upload className="h-3.5 w-3.5" />
                  Upload Version
                </Button>
              </div>
            )}

            {versions.length > 0 && (
              <div className="space-y-1.5 border-t border-border pt-4">
                <p className="text-xs font-medium">Version History</p>
                {versions.map((v) => {
                  const isActive = selectedCV?.active_version_id === v.id;
                  return (
                    <div
                      key={v.id}
                      onClick={() => setSelectedVer(v)}
                      className={`cursor-pointer rounded-md border p-2.5 text-xs ${
                        selectedVer?.id === v.id ? "border-primary bg-neutral-50" : "border-border"
                      }`}
                    >
                      <div className="flex items-center justify-between">
                        <span className="font-medium">v{v.version_number} · {v.detected_engine}</span>
                        <div className="flex items-center gap-1">
                          {isActive && <Badge variant="success">Active</Badge>}
                          <Badge variant="outline">{v.compile_status}</Badge>
                        </div>
                      </div>
                      <div className="mt-1 flex items-center justify-between text-muted-foreground">
                        <span>{v.parse_status}</span>
                        {!isActive && (
                          <button
                            onClick={(e) => {
                              e.stopPropagation();
                              handleSetActive(v.id);
                            }}
                            className="font-medium text-foreground underline"
                          >
                            Set active
                          </button>
                        )}
                      </div>
                    </div>
                  );
                })}
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="lg:col-span-2">
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
            <div>
              <CardTitle>
                {selectedVer ? `Version v${selectedVer.version_number} Inspector` : "Select or upload a version"}
              </CardTitle>
              <CardDescription>
                {selectedVer
                  ? `Entry: ${selectedVer.entry_file} · Engine: ${selectedVer.detected_engine}`
                  : "Upload a .tex or multi-file .zip LaTeX CV project to inspect it."}
              </CardDescription>
            </div>
            {selectedVer && (
              <div className="flex gap-1.5">
                <Button size="sm" variant="outline" onClick={() => setTab("source")}>
                  Source
                </Button>
                <Button size="sm" variant="outline" onClick={() => setTab("facts")}>
                  Facts ({sections.reduce((acc, s) => acc + s.facts.length, 0)})
                </Button>
                <Button size="sm" variant="outline" onClick={() => setTab("pdf")}>
                  PDF
                </Button>
              </div>
            )}
          </CardHeader>
          <CardContent>
            {!selectedVer && (
              <p className="py-12 text-center text-sm text-muted-foreground">
                No version selected yet.
              </p>
            )}
            {selectedVer && tab === "source" && (
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap gap-1">
                    {files.map((f) => (
                      <button
                        key={f}
                        onClick={() => handleSelectFile(f)}
                        className={`rounded border px-2 py-1 text-xs ${
                          activeFile === f
                            ? "border-primary bg-primary text-primary-foreground"
                            : "border-border bg-white"
                        }`}
                      >
                        {f}
                      </button>
                    ))}
                  </div>
                  <Button size="sm" onClick={handleSaveNewVersion} disabled={busy}>
                    <Save className="h-3.5 w-3.5" />
                    Save as New Version
                  </Button>
                </div>
                <LatexEditor value={sourceCode} onChange={setSourceCode} />
              </div>
            )}
            {selectedVer && tab === "facts" && (
              <div className="space-y-4">
                {sections.map((sec) => (
                  <div key={sec.id} className="rounded-md border border-border p-3">
                    <div className="mb-2 flex items-center justify-between">
                      <div>
                        <span className="text-sm font-medium">{sec.title}</span>
                        <span className="ml-2 text-xs text-muted-foreground">({sec.source_file})</span>
                      </div>
                      <Badge variant="secondary">{sec.section_type}</Badge>
                    </div>
                    <div className="space-y-2">
                      {sec.facts.map((fact) => (
                        <div
                          key={fact.id}
                          className="flex items-start justify-between gap-3 rounded bg-neutral-50 p-2 text-xs"
                        >
                          <div className="space-y-1">
                            <p>{fact.original_text}</p>
                            <p className="font-mono text-[10px] text-muted-foreground">
                              {fact.fact_type} · {fact.id}
                            </p>
                          </div>
                          <button
                            onClick={() => toggleVerifyFact(fact)}
                            className={`shrink-0 rounded border px-2 py-1 text-[11px] ${
                              fact.is_verified
                                ? "border-emerald-300 bg-emerald-50 text-emerald-700"
                                : "border-border bg-white text-muted-foreground"
                            }`}
                          >
                            <Check className="mr-1 inline h-3 w-3" />
                            {fact.is_verified ? "Verified" : "Verify"}
                          </button>
                        </div>
                      ))}
                    </div>
                  </div>
                ))}
                {sections.length === 0 && (
                  <p className="text-sm text-muted-foreground">
                    No sections extracted automatically. Wrap sections with % CVTAILOR:BEGIN/END comments or upload a standard template.
                  </p>
                )}
              </div>
            )}
            {selectedVer && tab === "pdf" && (
              <div className="space-y-3">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex gap-2">
                    <Button size="sm" variant="outline" onClick={() => handleCompile("pdflatex")} disabled={busy}>
                      <RefreshCw className="h-3.5 w-3.5" />
                      Compile (pdfLaTeX)
                    </Button>
                    <Button size="sm" variant="outline" onClick={() => handleCompile("xelatex")} disabled={busy}>
                      <RefreshCw className="h-3.5 w-3.5" />
                      Compile (XeLaTeX)
                    </Button>
                  </div>
                  <Badge variant="outline">
                    Status: {selectedVer.compile_status}
                    {selectedVer.baseline_page_count ? ` · ${selectedVer.baseline_page_count}p` : ""}
                  </Badge>
                </div>
                <PDFPreview
                  url={selectedVer.has_pdf ? apiURL(`/api/v1/cv-versions/${selectedVer.id}/pdf`) : null}
                  refreshKey={pdfRefresh}
                />
              </div>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
