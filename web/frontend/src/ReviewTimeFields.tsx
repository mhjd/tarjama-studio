const hour = 3_600_000;
const minute = 60_000;

const units = [
  { key: "hours", name: "Heures", short: "h", digits: 2, max: 999_999 },
  { key: "minutes", name: "Minutes", short: "min", digits: 2, max: 59 },
  { key: "seconds", name: "Secondes", short: "s", digits: 2, max: 59 },
  {
    key: "milliseconds",
    name: "Millisecondes",
    short: "ms",
    digits: 3,
    max: 999,
  },
] as const;

type TimeParts = Record<(typeof units)[number]["key"], string>;

export function splitReviewTime(ms: number): TimeParts {
  return {
    hours: String(Math.floor(ms / hour)).padStart(2, "0"),
    minutes: String(Math.floor(ms / minute) % 60).padStart(2, "0"),
    seconds: String(Math.floor(ms / 1000) % 60).padStart(2, "0"),
    milliseconds: String(ms % 1000).padStart(3, "0"),
  };
}

export function readReviewTime(parts: TimeParts) {
  if (
    units.some(
      ({ key, max }) => !/^\d+$/.test(parts[key]) || Number(parts[key]) > max,
    )
  )
    return NaN;
  return (
    Number(parts.hours) * hour +
    Number(parts.minutes) * minute +
    Number(parts.seconds) * 1000 +
    Number(parts.milliseconds)
  );
}

export function ReviewTimeFields({
  label,
  parts,
  setParts,
  earliest,
  latest,
  disabled,
  firstInput,
  position,
}: {
  label: "Début" | "Fin";
  parts: TimeParts;
  setParts: (parts: TimeParts) => void;
  earliest: number;
  latest: number;
  disabled: boolean;
  firstInput?: (element: HTMLInputElement | null) => void;
  position?: () => number | undefined;
}) {
  const firstHour = Math.floor(earliest / hour);
  const showHours =
    Number(parts.hours) !== firstHour ||
    (Number.isFinite(latest)
      ? Math.floor(latest / hour) > firstHour
      : Number(parts.minutes) === 59);
  const showMinutes =
    showHours ||
    latest - firstHour * hour >= minute ||
    Number(parts.minutes) > 0;
  const visible = units.slice(showHours ? 0 : showMinutes ? 1 : 2);
  return (
    <fieldset className="review-time">
      <legend>{label}</legend>
      <div className="review-time-parts">
        {!showHours && firstHour > 0 && (
          <span className="muted review-time-fixed">{firstHour} h</span>
        )}
        {visible.map(({ key, name, short, digits, max }, i) => (
          <div className="review-time-part" key={key}>
            <input
              ref={i === 0 ? firstInput : undefined}
              aria-label={`${label} — ${name}`}
              inputMode="numeric"
              type="text"
              disabled={disabled}
              maxLength={String(max).length}
              value={parts[key]}
              onFocus={(e) => e.currentTarget.select()}
              onChange={(e) => {
                const value = e.target.value;
                if (/^\d*$/.test(value)) setParts({ ...parts, [key]: value });
              }}
              onBlur={() => {
                if (parts[key] !== "")
                  setParts({
                    ...parts,
                    [key]: parts[key].padStart(digits, "0"),
                  });
              }}
            />
            <span aria-hidden="true">{short}</span>
          </div>
        ))}
      </div>
      {position && (
        <button
          type="button"
          disabled={disabled}
          onClick={() => {
            const ms = position();
            if (ms !== undefined) setParts(splitReviewTime(ms));
          }}
          aria-label={`Prendre la position du lecteur pour ${label === "Début" ? "le début" : "la fin"}`}
        >
          Prendre la position du lecteur
        </button>
      )}
    </fieldset>
  );
}
