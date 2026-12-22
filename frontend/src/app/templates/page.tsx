"use client";

import { useEffect, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@/components/ui/card";
import { apiFetch } from "@/lib/api";

interface Template {
  id: string;
  name: string;
  engine: string;
  entry_file: string;
  baseline_pages: number | null;
}

export default function TemplatesPage() {
  const [templates, setTemplates] = useState<Template[]>([]);
  const [name, setName] = useState("");
  const [engine, setEngine] = useState("pdflatex");
  const [entryFile, setEntryFile] = useState("main.tex");

  async function load() {
    const res = await apiFetch<{ templates: Template[] }>("/api/v1/templates");
    setTemplates(res.templates);
  }

  useEffect(() => {
    load().catch(() => {});
  }, []);

  async function handleCreate() {
    if (!name.trim()) return;
    await apiFetch("/api/v1/templates", {
      method: "POST",
      body: JSON.stringify({ name: name.trim(), engine, entry_file: entryFile }),
    });
    setName("");
    await load();
  }

  return (
    <div className="mx-auto max-w-4xl space-y-6">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">LaTeX Templates</h1>
        <p className="text-sm text-muted-foreground">
          Register reusable LaTeX layout configurations (engine, entry file, and slot mappings).
        </p>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Register Template</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-wrap gap-2">
          <input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="e.g. Jake's Resume (1 page)"
            className="h-9 flex-1 min-w-[200px] rounded-md border border-border px-3 text-sm"
          />
          <select
            value={engine}
            onChange={(e) => setEngine(e.target.value)}
            className="h-9 rounded-md border border-border bg-white px-3 text-sm"
          >
            <option value="pdflatex">pdfLaTeX</option>
            <option value="xelatex">XeLaTeX</option>
          </select>
          <input
            value={entryFile}
            onChange={(e) => setEntryFile(e.target.value)}
            placeholder="main.tex"
            className="h-9 w-36 rounded-md border border-border px-3 text-sm"
          />
          <Button onClick={handleCreate}>Save</Button>
        </CardContent>
      </Card>

      <div className="grid gap-4 sm:grid-cols-2">
        {templates.map((tpl) => (
          <Card key={tpl.id}>
            <CardHeader>
              <div className="flex items-center justify-between">
                <CardTitle>{tpl.name}</CardTitle>
                <Badge variant="secondary">{tpl.engine}</Badge>
              </div>
              <CardDescription>
                Entry: {tpl.entry_file}
                {tpl.baseline_pages ? ` · ${tpl.baseline_pages} page(s)` : ""}
              </CardDescription>
            </CardHeader>
          </Card>
        ))}
        {templates.length === 0 && (
          <p className="text-sm text-muted-foreground">No templates registered yet.</p>
        )}
      </div>
    </div>
  );
}
