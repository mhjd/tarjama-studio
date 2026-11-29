import { useEffect, useState, type ReactNode } from "react";
import {
  request,
  time,
  type Field,
  type Project,
  type ReviewCue,
  type Segment,
} from "./api";

type Review = {
  id: string;
  version: number;
  generation: number;
  width: number;
  height: number;
  groups: ReviewCue[];
  error?: boolean;
};

export function useReviewLayout(project: Project, enabled: boolean) {
  const { id, version, generation, width, height, stage } = project;
  const [review, setReview] = useState<Review>();
  const [attempt, setAttempt] = useState(0);
  useEffect(() => {
    if (!enabled) {
      setReview(undefined);
      return;
    }
    let cancelled = false;
    void request<Omit<Review, "id" | "error">>(
      `/api/projects/${id}/review-groups`,
    )
      .then((result) => {
        if (!cancelled) setReview({ id, ...result });
      })
      .catch(() => {
        if (!cancelled)
          setReview((previous) => ({
            id,
            version,
            generation: generation ?? 0,
            width: width ?? 0,
            height: height ?? 0,
            groups:
              previous?.id === id && previous.generation === (generation ?? 0)
                ? previous.groups
                : [],
            error: true,
          }));
      });
    return () => {
      cancelled = true;
    };
  }, [id, version, generation, width, height, stage, enabled, attempt]);
  return {
    review:
      review?.id === id && review.generation === (generation ?? 0)
        ? review
        : undefined,
    retry: () => setAttempt((value) => value + 1),
  };
}

export function GroupedReview({
  project,
  active,
  french,
  seek,
  field,
  review,
  retry,
  commands,
}: {
  project: Project;
  active?: string;
  french: boolean;
  seek: (ms: number) => void;
  field: (s: Segment, f: Field, cue?: ReviewCue) => ReactNode;
  review?: Review;
  retry: () => void;
  commands?: (cue: ReviewCue, next?: ReviewCue) => ReactNode;
}) {
  const { stage } = project;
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

  const segments = new Map(
    project.segments.map((segment) => [segment.id, segment]),
  );
  return (
    <div className="segments" aria-busy={!review}>
      {!review && <p role="status">Préparation de la relecture…</p>}
      {review?.error && (
        <div>
          <p role="status">Les sous-titres n’ont pas pu être préparés.</p>
          <button onClick={retry}>Réessayer la préparation</button>
        </div>
      )}
      {review?.groups.map((previous, index) => {
        const segment = segments.get(previous.ids[0]);
        if (!segment) return null;
        const subtitle = segment.review_boundary
          ? { ...segment, ids: [segment.id], versions: [segment.version] }
          : previous;
        return (
          <article
            key={segment.id}
            className={`segment ${subtitle.ids.includes(active || "") ? "active" : ""}`}
          >
            {subtitle.ids.map((id) => (
              <span
                key={id}
                id={`segment-${id}`}
                className={`group-anchor ${id === active ? "active" : ""}`}
              />
            ))}
            <button
              className="timestamp"
              onClick={() => seek(subtitle.start_ms)}
            >
              {time(subtitle.start_ms)} — {time(subtitle.end_ms)}
            </button>
            <div className="fields">
              {field(segment, "arabic", subtitle)}
              {field(segment, "french", subtitle)}
            </div>
            {commands?.(subtitle, review.groups[index + 1])}
          </article>
        );
      })}
    </div>
  );
}
