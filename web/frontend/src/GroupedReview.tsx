import { useEffect, useRef, useState, type ReactNode } from "react";
import { request, time, type Project, type Segment, type Field } from "./api";
import type { Drafts } from "./drafts";

type Group = { ids: string[]; start_ms: number; end_ms: number };

export function GroupedReview({
  project,
  drafts,
  active,
  french,
  focused,
  seek,
  field,
  flush,
}: {
  project: Project;
  drafts: Drafts;
  active?: string;
  french: boolean;
  focused: boolean;
  seek: (ms: number) => void;
  field: (s: Segment, f: Field) => ReactNode;
  flush: () => Promise<void>;
}) {
  const [loading, setLoading] = useState(true);
  const [groups, setGroups] = useState<Group[]>([]);
  const [error, setError] = useState("");
  const [editing, setEditing] = useState<string | null>(null);
  const hold = useRef(false);
  hold.current = focused || drafts.dirty || editing !== null;
  useEffect(() => {
    if (focused || drafts.dirty || editing) return;
    let cancelled = false;
    setLoading(true);
    void request<{ version: number; groups: Group[] }>(
      `/api/projects/${project.id}/review-groups`,
    )
      .then((result) => {
        if (
          !cancelled &&
          !hold.current &&
          result.version === drafts.project.version
        ) {
          setGroups(result.groups);
          setError("");
        }
      })
      .catch(() => {
        if (!cancelled)
          setError(
            "Le regroupement est indisponible. Les textes restent accessibles séparément.",
          );
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [project.id, project.version, focused, editing]);
  const byID = new Map(project.segments.map((s) => [s.id, s]));
  const covered = groups.flatMap((g) => g.ids);
  const valid =
    covered.length === project.segments.length &&
    covered.every((id, i) => id === project.segments[i].id);
  const shown = valid
    ? groups
    : project.segments.map((s) => ({
        ids: [s.id],
        start_ms: s.start_ms,
        end_ms: s.end_ms,
      }));
  return (
    <div className="segments" aria-busy={loading}>
      {french && loading && groups.length === 0 && (
        <p role="status">Préparation de la relecture…</p>
      )}
      {error && <p role="status">{error}</p>}
      {(!french || !loading || groups.length > 0) &&
        shown.map((g) => {
          const rows = g.ids.map((id) => byID.get(id)!);
          const key = g.ids.join(":");
          const open = editing === key || rows.length === 1;
          return (
            <article
              key={key}
              className={`segment ${g.ids.includes(active || "") ? "active" : ""}`}
            >
              {g.ids.map((id) => (
                <span
                  key={id}
                  id={`segment-${id}`}
                  className={`group-anchor ${id === active ? "active" : ""}`}
                />
              ))}
              <button className="timestamp" onClick={() => seek(g.start_ms)}>
                {time(g.start_ms)} — {time(g.end_ms)}
              </button>
              {open ? (
                <>
                  {rows.map((s) => (
                    <div
                      key={s.id}
                      className={french ? "fields bilingual" : "fields"}
                    >
                      {rows.length > 1 && (
                        <button
                          className="timestamp"
                          onClick={() => seek(s.start_ms)}
                        >
                          {time(s.start_ms)} — {time(s.end_ms)}
                        </button>
                      )}
                      {project.stage === "translating" ? (
                        <p className="readonly-arabic" lang="ar" dir="rtl">
                          {s.arabic}
                        </p>
                      ) : (
                        field(s, "arabic")
                      )}
                      {french && field(s, "french")}
                    </div>
                  ))}
                  {rows.length > 1 && (
                    <button
                      onClick={() =>
                        void flush()
                          .then(() => setEditing(null))
                          .catch(() => {})
                      }
                    >
                      Terminer la modification
                    </button>
                  )}
                </>
              ) : (
                <>
                  <p className="review-arabic" lang="ar" dir="rtl">
                    {rows.map((s) => drafts.value(s, "arabic")).join(" ")}
                  </p>
                  {french && (
                    <p className="review-french" lang="fr">
                      {rows.map((s) => drafts.value(s, "french")).join(" ")}
                    </p>
                  )}
                  <button onClick={() => setEditing(key)}>
                    Modifier les textes
                  </button>
                </>
              )}
            </article>
          );
        })}
    </div>
  );
}
