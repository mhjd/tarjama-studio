import { useEffect, useRef, useState, type RefObject } from "react";
import { Pencil, X } from "lucide-react";
import { APIError, request, type Project, type ReviewCue } from "./api";
import type { Drafts } from "./drafts";

type Change = "timing" | "merge" | "delete";
type Layout = {
  version: number;
  generation: number;
  width: number;
  height: number;
  groups: ReviewCue[];
};
type Undo = { token: string; version: number; generation: number };
type Edit = { action: Change; layout: Layout; index: number; duration: number };
type ChangeResult = { project: Project; undo?: string };

const conflict =
  "Les sous-titres ont changé. Rouvrez la commande sur la version actuelle.";
const undoKey = (user: string, id: string) =>
  `tarjama-review-undo:${user}:${id}`;

function savedUndo(key: string): Undo | null {
  try {
    return JSON.parse(sessionStorage.getItem(key) || "null");
  } catch {
    return null;
  }
}

export function useReviewStructure(
  d: Drafts,
  user: string,
  flush: () => Promise<void>,
  lock: RefObject<boolean>,
  setError: (message: string) => void,
) {
  const key = undoKey(user, d.project.id);
  const [pending, setPending] = useState(false);
  const [edit, setEdit] = useState<Edit | null>(null);
  const [formError, setFormError] = useState("");
  const [undo, setUndo] = useState<Undo | null>(() => savedUndo(key));
  const trigger = useRef<HTMLButtonElement>(null);
  const undoButton = useRef<HTMLButtonElement>(null);
  const p = d.project;
  const canUndo =
    undo?.version === p.version && undo.generation === (p.generation ?? 0);

  async function perform(fn: () => Promise<void>, inForm = false) {
    if (lock.current) return;
    lock.current = true;
    setPending(true);
    setError("");
    setFormError("");
    try {
      await fn();
    } catch (e) {
      (inForm ? setFormError : setError)(
        e instanceof Error ? e.message : String(e),
      );
    } finally {
      lock.current = false;
      setPending(false);
    }
  }
  function close() {
    setEdit(null);
    setFormError("");
    if (edit) {
      const id = edit.layout.groups[edit.index].ids[0];
      requestAnimationFrame(() => {
        const button = document
          .getElementById(`segment-${id}`)
          ?.closest("article")
          ?.querySelector<HTMLButtonElement>(
            `button[data-review-action="${edit.action}"]`,
          );
        (button ?? trigger.current)?.focus({ preventScroll: true });
      });
    }
  }
  function remember(project: Project, token?: string) {
    const next = token
      ? { token, version: project.version, generation: project.generation ?? 0 }
      : null;
    setUndo(next);
    try {
      if (next) sessionStorage.setItem(key, JSON.stringify(next));
      else sessionStorage.removeItem(key);
    } catch {
      /* Undo still works in the current editor. */
    }
  }
  function open(
    action: Change,
    cue: ReviewCue,
    next: ReviewCue | undefined,
    button: HTMLButtonElement,
  ) {
    trigger.current = button;
    return perform(async () => {
      await flush();
      const before = d.project;
      const layout = await request<Layout>(
        `/api/projects/${before.id}/review-groups`,
      );
      const index = layout.groups.findIndex((g) => g.ids[0] === cue.ids[0]);
      // Flushing our own text draft can consolidate the visible group. A
      // different span or a different neighbour requires a fresh click.
      const same = (
        old: ReviewCue | undefined,
        current: ReviewCue | undefined,
      ) =>
        old &&
        current &&
        old.start_ms === current.start_ms &&
        old.end_ms === current.end_ms &&
        current.ids.every((id) => old.ids.includes(id));
      if (
        layout.version !== before.version ||
        layout.generation !== (before.generation ?? 0) ||
        layout.width !== (before.width ?? 0) ||
        layout.height !== (before.height ?? 0) ||
        !same(cue, layout.groups[index]) ||
        (action === "merge" && !same(next, layout.groups[index + 1]))
      )
        throw new Error(conflict);
      setEdit({ action, layout, index, duration: before.duration_ms });
    });
  }
  async function send(data: object) {
    return request<ChangeResult>(
      `/api/projects/${p.id}/review-structure`,
      "POST",
      data,
    );
  }
  function save(bounds?: { start_ms: number; end_ms: number }) {
    if (!edit) return;
    const { layout, index, action } = edit;
    return perform(async () => {
      const result = await send({
        version: layout.version,
        generation: layout.generation,
        width: layout.width,
        height: layout.height,
        action,
        first_id: layout.groups[index].ids[0],
        ...bounds,
      });
      d.adopt(result.project);
      if (result.undo) remember(result.project, result.undo);
      close();
      if (action === "delete")
        requestAnimationFrame(() =>
          undoButton.current?.focus({ preventScroll: true }),
        );
    }, true);
  }
  function undoLast() {
    if (!canUndo || !undo) return;
    return perform(async () => {
      await flush();
      if (
        d.project.version !== undo.version ||
        (d.project.generation ?? 0) !== undo.generation
      )
        throw new Error(
          "Le projet a changé depuis cette modification. L’annulation n’est plus disponible.",
        );
      try {
        const result = await send({
          action: "undo",
          undo: undo.token,
          version: undo.version,
          generation: undo.generation,
        });
        d.adopt(result.project);
        remember(result.project);
      } catch (e) {
        if (e instanceof APIError && e.status === 409) remember(d.project);
        throw e;
      }
    });
  }
  return {
    edit,
    pending,
    canUndo,
    open,
    save,
    close,
    undoLast,
    undoButton,
    formError,
  };
}

export function ReviewCommands({
  disabled,
  hasNext,
  open,
}: {
  disabled: boolean;
  hasNext: boolean;
  open: (change: Change, button: HTMLButtonElement) => void;
}) {
  return (
    <div className="review-commands">
      <button
        type="button"
        disabled={disabled}
        data-review-action="timing"
        onClick={(e) => open("timing", e.currentTarget)}
      >
        <Pencil size={16} aria-hidden="true" /> Modifier le minutage
      </button>
      <button
        type="button"
        disabled={disabled || !hasNext}
        data-review-action="merge"
        onClick={(e) => open("merge", e.currentTarget)}
      >
        Fusionner avec le suivant
      </button>
      <button
        type="button"
        className="review-remove"
        aria-label="Supprimer ce sous-titre"
        disabled={disabled}
        data-review-action="delete"
        onClick={(e) => open("delete", e.currentTarget)}
      >
        <X size={20} aria-hidden="true" />
      </button>
    </div>
  );
}

function preciseTime(ms: number) {
  const h = Math.floor(ms / 3600000);
  const min = Math.floor(ms / 60000) % 60;
  const sec = Math.floor(ms / 1000) % 60;
  return `${String(h).padStart(2, "0")}:${String(min).padStart(2, "0")}:${String(sec).padStart(2, "0")},${String(ms % 1000).padStart(3, "0")}`;
}
function parseTime(input: string) {
  const parts = /^(?:(?:(\d+):)?(\d{1,2}):)?(\d+)(?:[,.](\d{1,3}))?$/.exec(
    input.trim(),
  );
  if (
    !parts ||
    Number(parts[2] ?? 0) >= 60 ||
    (parts[2] && Number(parts[3]) >= 60)
  )
    return NaN;
  const ms =
    ((Number(parts[1] ?? 0) * 60 + Number(parts[2] ?? 0)) * 60 +
      Number(parts[3])) *
      1000 +
    Number((parts[4] ?? "").padEnd(3, "0"));
  return Number.isSafeInteger(ms) ? ms : NaN;
}

export function ReviewChangeForm({
  edit,
  pending,
  position,
  close,
  save,
  error,
}: {
  edit: Edit;
  pending: boolean;
  position?: () => number | undefined;
  close: () => void;
  save: (bounds?: { start_ms: number; end_ms: number }) => void;
  error: string;
}) {
  const { action, layout, index, duration } = edit;
  const cue = layout.groups[index];
  const previous = layout.groups[index - 1];
  const next = layout.groups[index + 1];
  const [startText, setStart] = useState(preciseTime(cue.start_ms));
  const [endText, setEnd] = useState(preciseTime(cue.end_ms));
  const focus = useRef<HTMLElement | null>(null);
  useEffect(() => {
    focus.current?.focus();
  }, []);
  const start = parseTime(startText);
  const end = parseTime(endText);
  const invalid =
    !Number.isFinite(start) || !Number.isFinite(end)
      ? "Saisissez un temps au format 00:00:00,000."
      : end <= start
        ? "La fin doit être au moins 1 ms après le début."
        : duration > 0 && end > duration
          ? `La fin doit être à ${preciseTime(duration)} ou avant.`
          : previous && start <= previous.start_ms
            ? `Le début doit être à ${preciseTime(previous.start_ms + 1)} ou après pour conserver le sous-titre précédent.`
            : next && end >= next.end_ms
              ? `La fin doit être à ${preciseTime(next.end_ms - 1)} ou avant pour conserver le sous-titre suivant.`
              : "";
  const changed = start !== cue.start_ms || end !== cue.end_ms;
  const gaps: string[] = [];
  if (previous && start !== cue.start_ms && start > previous.end_ms)
    gaps.push(
      `${((start - previous.end_ms) / 1000).toLocaleString("fr-FR")} s de blanc avant.`,
    );
  if (next && end !== cue.end_ms && end < next.start_ms)
    gaps.push(
      `${((next.start_ms - end) / 1000).toLocaleString("fr-FR")} s de blanc après.`,
    );
  function takePosition(set: (text: string) => void) {
    const ms = position?.();
    if (ms !== undefined) set(preciseTime(ms));
  }
  const heading =
    action === "timing"
      ? "Modifier le minutage"
      : action === "merge"
        ? "Fusionner les sous-titres"
        : "Supprimer ce sous-titre ?";
  return (
    <form
      className="review-change-form"
      aria-label={heading}
      onKeyDown={(e) => {
        if (e.key === "Escape" && !pending) {
          e.preventDefault();
          close();
        }
      }}
      onSubmit={(e) => {
        e.preventDefault();
        if (action !== "timing") save();
        else if (!invalid && changed) save({ start_ms: start, end_ms: end });
      }}
    >
      <h3>{heading}</h3>
      {action === "timing" ? (
        <>
          <p className="muted">
            Format 00:00:00,000 (heures, minutes, secondes, millisecondes).
          </p>
          <div className="review-time-fields">
            {(
              [
                ["Début", startText, setStart],
                ["Fin", endText, setEnd],
              ] as const
            ).map(([label, value, set], i) => (
              <div key={label}>
                <label>
                  {label}
                  <input
                    ref={
                      i === 0
                        ? (element) => {
                            focus.current = element;
                          }
                        : undefined
                    }
                    value={value}
                    disabled={pending}
                    onChange={(e) => set(e.target.value)}
                  />
                </label>
                {position && (
                  <button
                    type="button"
                    disabled={pending}
                    onClick={() => takePosition(set)}
                    aria-label={`Prendre la position du lecteur pour ${i === 0 ? "le début" : "la fin"}`}
                  >
                    Prendre la position du lecteur
                  </button>
                )}
              </div>
            ))}
          </div>
          <div className="review-effects" aria-live="polite">
            {invalid ? (
              <p>{invalid}</p>
            ) : (
              <>
                {previous && start < previous.end_ms && (
                  <p>
                    La fin du sous-titre précédent reculera à{" "}
                    {preciseTime(start)}.
                  </p>
                )}
                {next && end > next.start_ms && (
                  <p>
                    Le début du sous-titre suivant avancera à {preciseTime(end)}
                    .
                  </p>
                )}
                {gaps.map((gap) => (
                  <p key={gap}>{gap}</p>
                ))}
              </>
            )}
          </div>
        </>
      ) : action === "delete" ? (
        <p>
          Les textes arabe et français de ce sous-titre seront supprimés. Les
          sous-titres voisins garderont leur minutage.
        </p>
      ) : (
        <p>
          Les deux textes arabes et les deux textes français seront réunis, de{" "}
          {preciseTime(cue.start_ms)} à {preciseTime(next.end_ms)}.{" "}
          {next.start_ms > cue.end_ms &&
            "Le blanc entre les deux sera couvert."}
        </p>
      )}
      {error && (
        <p className="error" role="alert">
          {error}
        </p>
      )}
      <div className="review-change-actions">
        <button
          ref={
            action !== "timing"
              ? (element) => {
                  focus.current = element;
                }
              : undefined
          }
          type="button"
          disabled={pending}
          onClick={close}
        >
          Annuler
        </button>
        <button
          className={action === "delete" ? "danger" : "primary"}
          disabled={pending || (action === "timing" && (!!invalid || !changed))}
        >
          {action === "timing"
            ? "Enregistrer le minutage"
            : action === "merge"
              ? "Fusionner"
              : "Supprimer le sous-titre"}
        </button>
      </div>
    </form>
  );
}
