import { useEffect, useRef, useState, type RefObject } from "react";
import { Pencil, Undo2, X } from "lucide-react";
import { APIError, request, type Project, type ReviewCue } from "./api";
import type { Drafts } from "./drafts";
import {
  readReviewTime,
  ReviewTimeFields,
  splitReviewTime,
} from "./ReviewTimeFields";

type Change = "timing" | "merge" | "delete";
type Layout = {
  version: number;
  generation: number;
  width: number;
  height: number;
  groups: ReviewCue[];
};
type Undo = {
  token: string;
  version: number;
  generation: number;
  depth?: number;
};
type Edit = {
  action: Exclude<Change, "merge">;
  layout: Layout;
  index: number;
  duration: number;
};
type ChangeResult = { project: Project; undo?: string; undo_depth?: number };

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
  const undoDepth =
    undo?.version === p.version && undo.generation === (p.generation ?? 0)
      ? (undo.depth ?? 1)
      : 0;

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
  function remember(project: Project, token?: string, depth?: number) {
    const next = token
      ? {
          token,
          version: project.version,
          generation: project.generation ?? 0,
          depth,
        }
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
    if (
      edit?.action === action &&
      edit.layout.groups[edit.index].ids[0] === cue.ids[0]
    )
      return;
    trigger.current = button;
    return perform(async () => {
      setEdit(null);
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
      if (action === "merge") {
        await apply("merge", layout, index);
      } else {
        setEdit({ action, layout, index, duration: before.duration_ms });
      }
    });
  }
  async function send(data: object) {
    return request<ChangeResult>(
      `/api/projects/${p.id}/review-structure`,
      "POST",
      data,
    );
  }
  async function apply(
    action: Change,
    layout: Layout,
    index: number,
    bounds?: { start_ms: number; end_ms: number },
  ) {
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
    if (result.undo) remember(result.project, result.undo, result.undo_depth);
  }
  function save(bounds?: { start_ms: number; end_ms: number }) {
    if (!edit) return;
    const { layout, index, action } = edit;
    return perform(async () => {
      await apply(action, layout, index, bounds);
      close();
      if (action === "delete")
        requestAnimationFrame(() =>
          undoButton.current?.focus({ preventScroll: true }),
        );
    }, true);
  }
  function undoLast() {
    if (!undoDepth || !undo) return;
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
        remember(result.project, result.undo, result.undo_depth);
      } catch (e) {
        if (e instanceof APIError && e.status === 409) remember(d.project);
        throw e;
      }
    });
  }
  return {
    edit,
    pending,
    undoDepth,
    open,
    save,
    close,
    undoLast,
    undoButton,
    formError,
  };
}

export function ReviewUndoButton({
  depth,
  disabled,
  onUndo,
  buttonRef,
}: {
  depth: number;
  disabled: boolean;
  onUndo: () => void;
  buttonRef: RefObject<HTMLButtonElement | null>;
}) {
  useEffect(() => {
    if (!depth || disabled) return;
    function keyDown(e: KeyboardEvent) {
      if (
        e.defaultPrevented ||
        e.repeat ||
        e.isComposing ||
        e.altKey ||
        e.shiftKey ||
        e.ctrlKey === e.metaKey ||
        e.key.toLowerCase() !== "z"
      )
        return;
      if (
        e.target instanceof Element &&
        e.target.closest(
          "input, textarea, select, [contenteditable]:not([contenteditable=false]), dialog[open], [role=dialog], [role=alertdialog]",
        )
      )
        return;
      e.preventDefault();
      onUndo();
    }
    window.addEventListener("keydown", keyDown);
    return () => window.removeEventListener("keydown", keyDown);
  }, [depth, disabled, onUndo]);

  return (
    <div className="review-undo">
      <button
        type="button"
        ref={buttonRef}
        className="review-undo-button"
        aria-label="Annuler la dernière modification"
        aria-keyshortcuts="Control+Z Meta+Z"
        disabled={!depth || disabled}
        onClick={onUndo}
      >
        <Undo2 size={16} aria-hidden="true" />
        Annuler{depth > 0 ? ` (${depth})` : ""}
        <kbd aria-hidden="true">Ctrl/⌘ Z</kbd>
      </button>
    </div>
  );
}

export function ReviewCommands({
  disabled,
  hasNext,
  expanded,
  open,
}: {
  disabled: boolean;
  hasNext: boolean;
  expanded: Edit["action"] | undefined;
  open: (change: Change, button: HTMLButtonElement) => void;
}) {
  return (
    <div className="review-commands">
      <button
        type="button"
        disabled={disabled}
        data-review-action="timing"
        aria-expanded={expanded === "timing"}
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
        aria-expanded={expanded === "delete"}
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
  const [startParts, setStart] = useState(() => splitReviewTime(cue.start_ms));
  const [endParts, setEnd] = useState(() => splitReviewTime(cue.end_ms));
  const focus = useRef<HTMLElement | null>(null);
  useEffect(() => {
    focus.current?.focus();
  }, []);
  const start = readReviewTime(startParts);
  const end = readReviewTime(endParts);
  const earliest = previous ? previous.start_ms + 1 : 0;
  const latest = Math.min(
    next ? next.end_ms - 1 : Infinity,
    duration > 0 ? duration : Infinity,
  );
  const invalid =
    !Number.isFinite(start) || !Number.isFinite(end)
      ? "Renseignez chaque valeur de minutage affichée."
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
  const heading =
    action === "timing" ? "Modifier le minutage" : "Supprimer ce sous-titre ?";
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
          <div className="review-time-fields">
            <ReviewTimeFields
              label="Début"
              parts={startParts}
              setParts={setStart}
              earliest={earliest}
              latest={latest}
              disabled={pending}
              firstInput={(element) => {
                focus.current = element;
              }}
              position={position}
            />
            <ReviewTimeFields
              label="Fin"
              parts={endParts}
              setParts={setEnd}
              earliest={earliest}
              latest={latest}
              disabled={pending}
              position={position}
            />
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
      ) : (
        <p>
          Les textes arabe et français de ce sous-titre seront supprimés. Les
          sous-titres voisins garderont leur minutage.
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
            : "Supprimer le sous-titre"}
        </button>
      </div>
    </form>
  );
}
