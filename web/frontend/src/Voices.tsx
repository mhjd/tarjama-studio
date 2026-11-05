import { useEffect, useRef, useState } from "react";
import { request } from "./api";
type Voice = { id: string; name: string; description: string; license: string };
export type VoiceSettings = {
  voice_id: string;
  voices: Voice[];
  available: boolean;
  message: string;
};
export function Voices({
  close,
  register,
}: {
  close: () => void;
  register: (fn: (() => Promise<void>) | null) => void;
}) {
  const [settings, setSettings] = useState<VoiceSettings | null>(null);
  const [message, setMessage] = useState("");
  const pending = useRef<Promise<void>>(Promise.resolve());
  useEffect(() => {
    register(() => pending.current);
    return () => register(null);
  }, [register]);
  useEffect(() => {
    let live = true;
    void request<VoiceSettings>("/api/voice")
      .then((v) => {
        if (live) setSettings(v);
      })
      .catch(() => setMessage("Chargement impossible. Rechargez cette page."));
    return () => {
      live = false;
    };
  }, []);
  function choose(id: string) {
    const snapshot = settings!;
    setSettings({ ...snapshot, voice_id: id });
    setMessage("Enregistrement…");
    pending.current = pending.current
      .catch(() => {})
      .then(async () => {
        await request("/api/voice", "PUT", { voice_id: id });
        setMessage("Enregistré");
      })
      .catch((e) => {
        setMessage(
          "Enregistrement impossible. Choisissez à nouveau la voix pour réessayer.",
        );
        throw e;
      });
    void pending.current.catch(() => {});
  }
  return (
    <section className="panel keys">
      <button onClick={close}>← Retour</button>
      <h1>Voix du doublage</h1>
      {settings && (
        <>
          <p>Choisissez la voix de vos prochaines versions doublées.</p>
          {!settings.available && <p className="notice">{settings.message}</p>}
          {settings.voices.map((v) => (
            <label className="voice-choice" key={v.id}>
              <input
                type="radio"
                name="voice"
                checked={settings.voice_id === v.id}
                onChange={() => choose(v.id)}
              />
              <span>
                <strong>{v.name}</strong>
                <br />
                {v.description}
              </span>
            </label>
          ))}
          <details>
            <summary>Crédits des voix</summary>
            <p>
              Références vocales CML-TTS, préparées par Kyutai et améliorées
              par ai-coustics, sous licence CC BY 4.0. Elles ont été nettoyées
              et servent à générer une voix de synthèse.
            </p>
            <a
              href="https://huggingface.co/kyutai/tts-voices#cml-ttsfr"
              target="_blank"
              rel="noreferrer"
            >
              Sources et licence des voix
            </a>
            <p>
              Synthèse vocale : {" "}
              <a
                href="https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-Base"
                target="_blank"
                rel="noreferrer"
              >
                Qwen3-TTS Base 1.7B
              </a>{" "}
              (licence Apache 2.0).
            </p>
          </details>
        </>
      )}
      {message.startsWith("Enregistrement impossible") && (
        <button onClick={() => settings && choose(settings.voice_id)}>
          Réessayer
        </button>
      )}
      <p role="status">{message}</p>
    </section>
  );
}
