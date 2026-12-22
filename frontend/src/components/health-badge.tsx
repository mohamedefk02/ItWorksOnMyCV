"use client";

import { useEffect, useState } from "react";
import { Badge } from "@/components/ui/badge";
import { fetchHealth, type HealthResponse } from "@/lib/api";

type State =
  | { kind: "loading" }
  | { kind: "ok"; data: HealthResponse }
  | { kind: "degraded"; data: HealthResponse }
  | { kind: "error" };

export function HealthBadge() {
  const [state, setState] = useState<State>({ kind: "loading" });

  useEffect(() => {
    let active = true;
    fetchHealth()
      .then((data) => {
        if (!active) return;
        setState({ kind: data.status === "ok" ? "ok" : "degraded", data });
      })
      .catch(() => {
        if (!active) return;
        setState({ kind: "error" });
      });
    return () => {
      active = false;
    };
  }, []);

  if (state.kind === "loading") {
    return <Badge variant="outline">API: checking…</Badge>;
  }
  if (state.kind === "ok") {
    const db = state.data.services?.database ?? "unknown";
    return (
      <Badge variant="success">
        API v{state.data.version} · DB {db}
      </Badge>
    );
  }
  if (state.kind === "degraded") {
    return <Badge variant="warning">API degraded (DB unavailable)</Badge>;
  }
  return <Badge variant="danger">API unreachable</Badge>;
}
