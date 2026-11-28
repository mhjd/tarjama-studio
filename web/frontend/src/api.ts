export type Segment = {
  id: string;
  start_ms: number;
  end_ms: number;
  arabic: string;
  french: string;
  version: number;
  review_boundary?: boolean;
};
export type ReviewCue = Pick<
  Segment,
  "start_ms" | "end_ms" | "arabic" | "french"
> & {
  ids: string[];
  versions: number[];
};
export type Project = {
  id: string;
  title: string;
  archived?: boolean;
  url?: string;
  stage: string;
  version: number;
  arabic_version: number;
  translation_source: number;
  duration_ms: number;
  width?: number;
  height?: number;
  media?: string;
  generation?: number;
  media_uploaded?: boolean;
  media_expired?: boolean;
  media_expires_at?: string;
  segments: Segment[];
};
export type Job = {
  generation?: number;
  id: string;
  kind: string;
  state: string;
  progress: number;
  message: string;
  next_attempt_at: string;
  source_version: number;
};
export type Field = "arabic" | "french";
export let csrf = "";
let sessionExpired = false;
export function setCSRF(value: string) {
  csrf = value;
  sessionExpired = false;
}
function expireSession(): never {
  if (!sessionExpired) {
    sessionExpired = true;
    window.dispatchEvent(new Event("tarjama:session-expired"));
  }
  throw new APIError(
    "Votre session a expiré. Reconnectez-vous pour continuer.",
    401,
  );
}
function checkSession(response: Response) {
  if (response.type === "opaqueredirect" || response.status === 401)
    expireSession();
}
export class APIError extends Error {
  constructor(
    message: string,
    public status: number,
    public code = "",
    public projectId = "",
  ) {
    super(message);
  }
}
export async function request<T>(
  path: string,
  method = "GET",
  body?: unknown,
): Promise<T> {
  if (
    sessionExpired &&
    !["/auth/development", "/api/session", "/api/config"].includes(path)
  )
    expireSession();
  const response = await fetch(path, {
    method,
    redirect: "manual",
    headers: {
      ...(body !== undefined ? { "Content-Type": "application/json" } : {}),
      ...(method !== "GET" ? { "X-CSRF-Token": csrf } : {}),
    },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  checkSession(response);
  if (!response.ok) {
    const text = await response.text();
    let details: { message?: string; code?: string; project_id?: string } = {};
    if (response.headers.get("Content-Type")?.includes("application/json")) {
      try {
        details = JSON.parse(text);
      } catch {
        /* Preserve an unstructured error. */
      }
    }
    throw new APIError(
      details?.message || text,
      response.status,
      details?.code,
      details?.project_id,
    );
  }
  return response.status === 204 ? (undefined as T) : response.json();
}
export async function downloadSubtitles(project: Project, track: "ar" | "fr") {
  if (sessionExpired) expireSession();
  const response = await fetch(
    `/api/projects/${project.id}/subtitles/${track}.srt?version=${project.version}`,
    { redirect: "manual" },
  );
  checkSession(response);
  if (!response.ok) throw new Error(await response.text());
  const disposition = response.headers.get("Content-Disposition") || "";
  const encoded = disposition.match(/filename\*=UTF-8''([^;]+)/i);
  const plain = disposition.match(/filename="?([^";]+)"?/i);
  const filename = encoded
    ? decodeURIComponent(encoded[1])
    : plain?.[1] || `sous-titres_${track}.srt`;
  const url = URL.createObjectURL(await response.blob());
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
export async function upload(project: string, file: File, restore = false) {
  if (sessionExpired) expireSession();
  const response = await fetch(
    `/api/projects/${project}/media${restore ? "/reimport" : ""}`,
    {
      method: "PUT",
      redirect: "manual",
      headers: { "X-CSRF-Token": csrf },
      body: file,
    },
  );
  checkSession(response);
  if (!response.ok) throw new Error(await response.text());
  return response.json() as Promise<Project>;
}
export const stageNames: Record<string, string> = {
  upload: "Ajouter la vidéo",
  preparing: "Préparation de la vidéo",
  transcribing: "Transcription arabe",
  cleaning: "Nettoyage de l’arabe",
  arabic: "Corriger l’arabe",
  translating: "Traduction en français",
  review: "Relire la traduction",
  ready: "Exporter la vidéo",
};
export function time(ms: number) {
  const s = Math.floor(ms / 1000);
  return (
    (s >= 3600 ? `${Math.floor(s / 3600)}:` : "") +
    `${Math.floor(s / 60) % 60}`.padStart(2, "0") +
    ":" +
    `${s % 60}`.padStart(2, "0")
  );
}
