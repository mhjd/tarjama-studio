import {
  request,
  type Project,
  type Segment,
  type Field,
  type ReviewCue,
} from "./api";
type Group = { ids: string[]; versions: number[]; generation: number };
type Draft = {
  id: string;
  field: Field;
  text: string;
  base: string;
  version: number;
  group?: Group;
};
// One serial queue per editor. DOM values are captured before every navigation or
// workflow action; acknowledgements never replace a newer local draft.
export class Drafts {
  project: Project;
  drafts = new Map<string, Draft>();
  status = "Enregistré";
  error = "";
  private pending: Promise<void> = Promise.resolve();
  private storageKey: string;
  constructor(
    project: Project,
    user: string,
    private changed: () => void,
  ) {
    this.project = project;
    this.storageKey = `tarjama-draft:${user}:${project.id}`;
    try {
      const saved = JSON.parse(
        localStorage.getItem(this.storageKey) || "[]",
      ) as Draft[];
      for (const d of saved) {
        if (project.segments.some((s) => s.id === d.id))
          this.drafts.set(`${d.id}:${d.field}`, d);
      }
    } catch {
      /* Storage may be unavailable on a private browser. */
    }
  }
  value(segment: Segment, field: Field, cue?: ReviewCue) {
    return (
      this.drafts.get(`${segment.id}:${field}`)?.text ?? (cue ?? segment)[field]
    );
  }
  edit(segment: Segment, field: Field, text: string, cue?: ReviewCue) {
    const id = segment.id;
    const key = `${id}:${field}`;
    let d = this.drafts.get(key);
    if (!d) {
      const base = (cue ?? segment)[field];
      if (text === base) return;
      // An acknowledgement can arrive before React replaces the old DOM and
      // cue props. A navigation or structural action may capture it again.
      // Skip an exact saved value without rebasing a different local draft.
      const saved = this.project.segments.find((row) => row.id === id);
      if (saved && (!cue || saved.review_boundary) && text === saved[field])
        return;
      const group = cue && {
        ids: cue.ids,
        versions: cue.versions,
        generation: this.project.generation ?? 0,
      };
      d = { id, field, text, base, version: segment.version, group };
    } else {
      if (d.text === text) return;
      d = { ...d, text };
    }
    this.drafts.set(key, d);
    this.status = "Modification en cours";
    this.persist();
    this.changed();
  }
  private persist() {
    try {
      localStorage.setItem(
        this.storageKey,
        JSON.stringify(
          [...this.drafts.values()].filter((d) => d.text !== d.base),
        ),
      );
    } catch {
      /* In-memory draft remains intact. */
    }
  }
  get dirty() {
    return [...this.drafts.values()].some((d) => d.text !== d.base);
  }
  adopt(p: Project) {
    for (const [key, d] of this.drafts)
      if (d.text === d.base) this.drafts.delete(key);
    this.project = p;
    this.changed();
  }
  flush(only?: string): Promise<void> {
    const snapshots = [...this.drafts.entries()].filter(
      ([key, d]) => d.text !== d.base && (!only || key === only),
    );
    const run = async () => {
      this.error = "";
      try {
        for (const [key, snapshot] of snapshots) {
          const currentDraft = this.drafts.get(key);
          if (!currentDraft || currentDraft.base === snapshot.text) continue;
          this.status = "Enregistrement…";
          this.changed();
          const group = currentDraft.group;
          const p = await request<Project>(
            `/api/projects/${this.project.id}/${group ? "review-groups" : "segments"}/${snapshot.id}`,
            "PATCH",
            {
              field: snapshot.field,
              text: snapshot.text,
              ...(group ?? { version: currentDraft.version }),
            },
          );
          this.project = p;
          const acknowledged = p.segments.find((s) => s.id === snapshot.id)!;
          for (const [k, d] of this.drafts) {
            if (d.id === snapshot.id) {
              const acknowledgedGroup =
                acknowledged.review_boundary && d.group
                  ? {
                      ids: [acknowledged.id],
                      versions: [acknowledged.version],
                      generation: p.generation ?? 0,
                    }
                  : d.group;
              this.drafts.set(k, {
                ...d,
                group: acknowledgedGroup,
                version: acknowledged.version,
                base:
                  !d.group || acknowledged.review_boundary
                    ? acknowledged[d.field]
                    : d.base,
              });
            }
          }
          const current = this.drafts.get(key)!;
          if (current.text === current.base) this.drafts.delete(key);
          this.persist();
        }
        this.status = this.dirty ? "Modification en cours" : "Enregistré";
      } catch (e) {
        this.status = "Échec — réessayer";
        this.error =
          e instanceof Error ? e.message : "Enregistrement impossible";
        throw e;
      } finally {
        this.changed();
      }
    };
    const promise = this.pending.catch(() => {}).then(run);
    this.pending = promise;
    return promise;
  }
  async resolve() {
    const { project } = await request<{ project: Project }>(
      `/api/projects/${this.project.id}`,
    );
    this.project = project;
    for (const [k, d] of this.drafts) {
      const s = project.segments.find((s) => s.id === d.id);
      if (s && !d.group) {
        this.drafts.set(k, { ...d, base: s[d.field], version: s.version });
      } else if (s && d.group?.generation === (project.generation ?? 0)) {
        const members = d.group.ids.map((id) =>
          project.segments.find((s) => s.id === id),
        );
        if (members.every((member): member is Segment => !!member)) {
          const base = members
            .map((member) => member[d.field].trim())
            .join(" ");
          this.drafts.set(k, {
            ...d,
            base,
            group: {
              ...d.group,
              versions: members.map((member) => member.version),
            },
          });
        }
      }
    }
    this.error = "";
    this.persist();
    this.changed();
  }
  clear() {
    localStorage.removeItem(this.storageKey);
  }
}
export function purgeDrafts() {
  for (let i = localStorage.length - 1; i >= 0; i--) {
    const k = localStorage.key(i);
    if (k?.startsWith("tarjama-draft:")) localStorage.removeItem(k);
  }
}
