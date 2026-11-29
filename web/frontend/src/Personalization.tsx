import { useEffect, useRef, useState } from "react";
import { request } from "./api";

type Instructions = { cleanup: string; translate: string };
const empty: Instructions = { cleanup: "", translate: "" };
const same = (a: Instructions, b: Instructions) =>
  a.cleanup === b.cleanup && a.translate === b.translate;

export function Personalization({
  close,
  powerUser,
  savePowerUser,
  register,
}: {
  close: () => void;
  powerUser: boolean;
  savePowerUser: (enabled: boolean) => Promise<void>;
  register: (fn: (() => Promise<void>) | null) => void;
}) {
  const [values, setValues] = useState(empty);
  const draft = useRef(empty);
  const saved = useRef(empty);
  const pending = useRef<Promise<void> | null>(null);
  const [loaded, setLoaded] = useState(false);
  const [message, setMessage] = useState("");
  const [error, setError] = useState("");
  const [reviewSaving, setReviewSaving] = useState(false);
  const [reviewError, setReviewError] = useState("");

  async function changePowerUser(enabled: boolean) {
    setReviewSaving(true);
    setReviewError("");
    try {
      await savePowerUser(enabled);
    } catch {
      setReviewError(
        "Impossible d’enregistrer le mode de relecture. Réessayez.",
      );
    } finally {
      setReviewSaving(false);
    }
  }

  async function flush() {
    if (pending.current) await pending.current;
    if (same(draft.current, saved.current)) return;
    const save = async () => {
      setError("");
      while (!same(draft.current, saved.current)) {
        setMessage("Enregistrement…");
        const snapshot = { ...draft.current };
        const result = await request<Instructions>(
          "/api/personalization",
          "PUT",
          snapshot,
        );
        saved.current = result;
        // Do not overwrite newer typing while an earlier save is in flight.
        if (same(draft.current, snapshot)) {
          draft.current = result;
          setValues(result);
        }
      }
      setMessage("Enregistré");
    };
    pending.current = save();
    try {
      await pending.current;
    } catch (e) {
      setMessage("");
      setError(
        "Enregistrement impossible. Vos instructions sont conservées sur cette page. Réessayez en quittant le champ.",
      );
      throw e;
    } finally {
      pending.current = null;
    }
  }
  const flushRef = useRef(flush);
  flushRef.current = flush;
  useEffect(() => {
    register(() => flushRef.current());
    return () => register(null);
  }, [register]);
  useEffect(() => {
    let cancelled = false;
    void request<Instructions>("/api/personalization")
      .then((v) => {
        if (cancelled) return;
        draft.current = v;
        saved.current = v;
        setValues(v);
        setLoaded(true);
      })
      .catch(() => {
        if (!cancelled)
          setError(
            "Impossible de charger vos instructions. Rechargez cette page.",
          );
      });
    return () => {
      cancelled = true;
    };
  }, []);
  function change(field: keyof Instructions, value: string) {
    draft.current = { ...draft.current, [field]: value };
    setValues(draft.current);
    setMessage(
      same(draft.current, saved.current)
        ? "Enregistré"
        : "Modifications non enregistrées",
    );
  }
  function reset(field: keyof Instructions) {
    change(field, "");
    void flush().catch(() => {});
  }
  return (
    <section className="panel personalization">
      <button onClick={close}>← Retour</button>
      <h1>Personnalisation</h1>
      <section>
        <h2>Relecture</h2>
        <label className="power-user-option">
          <input
            type="checkbox"
            checked={powerUser}
            disabled={reviewSaving}
            onChange={(event) => void changePowerUser(event.target.checked)}
            aria-describedby="power-user-help"
          />
          Mode power user
        </label>
        <p id="power-user-help" className="muted">
          Permet de modifier le minutage, de fusionner ou de supprimer des
          sous-titres dans tous vos projets.
        </p>
        {reviewError && (
          <p role="alert" className="error">
            {reviewError}
          </p>
        )}
      </section>
      <p>
        Ajoutez des consignes pour la correction de l’arabe et la traduction en
        français.
      </p>
      <p className="muted">
        Elles s’appliquent à vos prochains traitements. Les textes déjà créés
        restent inchangés. Laissez un champ vide pour garder le fonctionnement
        habituel.
      </p>
      {!loaded && !error && <p role="status">Chargement…</p>}
      <div className="personalization-fields">
        <section>
          <h2>Correction de l’arabe</h2>
          <p id="cleanup-help">
            Précisez les noms ou les termes que le correcteur doit reconnaître.
          </p>
          <label htmlFor="cleanup-instructions">
            Vos consignes de correction
          </label>
          <textarea
            id="cleanup-instructions"
            aria-describedby="cleanup-help"
            rows={5}
            maxLength={2000}
            disabled={!loaded}
            placeholder="Exemple : Le conférencier s’appelle عبد الرحمن. Conserve cette orthographe."
            value={values.cleanup}
            onChange={(e) => change("cleanup", e.target.value)}
            onBlur={() => void flush().catch(() => {})}
          />
          <button
            disabled={!loaded || !values.cleanup}
            onClick={() => reset("cleanup")}
          >
            Effacer ces consignes
          </button>
        </section>
        <section>
          <h2>Traduction en français</h2>
          <p id="translate-help">
            Indiquez le style souhaité ou la traduction de certains mots.
          </p>
          <label htmlFor="translate-instructions">
            Vos consignes de traduction
          </label>
          <textarea
            id="translate-instructions"
            aria-describedby="translate-help"
            rows={5}
            maxLength={2000}
            disabled={!loaded}
            placeholder="Exemple : Utilise un français simple. Traduis التقوى par « piété »."
            value={values.translate}
            onChange={(e) => change("translate", e.target.value)}
            onBlur={() => void flush().catch(() => {})}
          />
          <button
            disabled={!loaded || !values.translate}
            onClick={() => reset("translate")}
          >
            Effacer ces consignes
          </button>
        </section>
      </div>
      <p className="muted">
        Écrivez des consignes courtes et précises. Elles complètent les règles
        de Tarjama ; le sens et les repères de temps restent préservés.
      </p>
      <p role="status">
        {message ||
          (loaded ? "Enregistrement automatique à la sortie du champ." : "")}
      </p>
      {error && (
        <p role="alert" className="error">
          {error}
        </p>
      )}
    </section>
  );
}
