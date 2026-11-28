import { useEffect, useState, type ReactNode } from "react";
import { request, time, type Field, type Project, type Segment } from "./api";

type Subtitle = {
  ids: string[];
  start_ms: number;
  end_ms: number;
  arabic: string;
  french: string;
};

type Review = {
  id: string;
  version: number;
  groups: Subtitle[];
  error?: boolean;
};

export function GroupedReview({
  project,
  active,
  french,
  seek,
  field,
}: {
  project: Project;
  active?: string;
  french: boolean;
  seek: (ms: number) => void;
  field: (s: Segment, f: Field) => ReactNode;
}) {
  const { id, stage, version } = project;
  const [review, setReview] = useState<Review>();

  useEffect(() => {
    if (!french) return;
    let cancelled = false;
    void request<{ version: number; groups: Subtitle[] }>(
      `/api/projects/${id}/review-groups`,
    )
      .then((result) => {
        if (!cancelled) setReview({ id, ...result });
      })
      .catch(() => {
        if (!cancelled) setReview({ id, version, groups: [], error: true });
      });
    return () => {
      cancelled = true;
    };
  }, [id, version, french]);

  if (!french) {
    return (
      <div className="segments" aria-busy={false}>
        {project.segments.map((segment) => (
          <article
            key={segment.id}
            className={`segment ${segment.id === active ? "active" : ""}`}
          >
            <span
              className={`group-anchor ${segment.id === active ? "active" : ""}`}
              id={`segment-${segment.id}`}
            />
            <button
              className="timestamp"
              onClick={() => seek(segment.start_ms)}
            >
              {time(segment.start_ms)} — {time(segment.end_ms)}
            </button>
            <div className="fields">
              {stage === "translating" ? (
                <p className="readonly-arabic" lang="ar" dir="rtl">
                  {segment.arabic}
                </p>
              ) : (
                field(segment, "arabic")
              )}
            </div>
          </article>
        ))}
      </div>
    );
  }

  const current =
    review?.id === id && review.version === version ? review : undefined;
  return (
    <div className="segments" aria-busy={!current}>
      {!current && <p role="status">Préparation de la relecture…</p>}
      {current?.error && (
        <p role="status">Les sous-titres n’ont pas pu être préparés.</p>
      )}
      {current?.groups.map((subtitle) => (
        <article
          key={subtitle.ids[0]}
          className={`segment ${subtitle.ids.includes(active || "") ? "active" : ""}`}
        >
          {subtitle.ids.map((id) => (
            <span
              key={id}
              id={`segment-${id}`}
              className={`group-anchor ${id === active ? "active" : ""}`}
            />
          ))}
          <button className="timestamp" onClick={() => seek(subtitle.start_ms)}>
            {time(subtitle.start_ms)} — {time(subtitle.end_ms)}
          </button>
          <p className="review-arabic" lang="ar" dir="rtl">
            {subtitle.arabic}
          </p>
          <p className="review-french" lang="fr">
            {subtitle.french}
          </p>
        </article>
      ))}
    </div>
  );
}
