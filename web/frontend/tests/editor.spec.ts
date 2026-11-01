import { readFile } from "node:fs/promises";
import { test, expect, type Page } from "@playwright/test";
async function openGroupedFields(page: Page) {
  await expect(
    page.getByRole("heading", {
      name: "Relire arabe et français",
      exact: true,
    }),
  ).toBeVisible();
  await expect(page.locator(".segments")).toBeVisible();
  await expect(page.locator(".segments")).toHaveAttribute("aria-busy", "false");
  const button = page
    .getByRole("button", { name: "Modifier les textes", exact: true })
    .first();
  if (await button.count()) await button.click();
}
async function login(page: Page, user = "alice") {
  await page.goto("/");
  await page.getByRole("button", { name: `Compte test ${user}` }).click();
  await expect(
    page.getByRole("heading", { name: "Mes projets" }),
  ).toBeVisible();
}
for (const kind of ["cleanup", "translate"]) {
  test(`${kind} recovery stays neutral while provider waits and failures remain actionable`, async ({
    page,
  }) => {
    await login(page);
    const job = {
      id: "recovery",
      kind,
      state: "running",
      progress: 42,
      message: "",
    };
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      data.project.stage = kind === "cleanup" ? "cleaning" : "translating";
      data.jobs = [job];
      await route.fulfill({ response, json: data });
    });
    await page
      .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
      .click();
    const panel = page.locator(".job");
    for (const state of ["running", "waiting_provider", "running"]) {
      job.state = state;
      await expect(panel).toContainText("Traitement en cours…");
      await expect(panel).not.toContainText(
        /incomplète|mal structurée|plus court|échoué|Intervention nécessaire/,
      );
      await expect(page.locator(".segments textarea")).toHaveCount(0);
      await expect(
        panel.getByRole("button", { name: "Réessayer" }),
      ).toHaveCount(0);
      await expect(
        panel.getByRole("button", { name: "Annuler" }),
      ).toBeVisible();
      await expect(panel.getByRole("progressbar")).toHaveAttribute(
        "value",
        "42",
      );
    }
    job.state = "waiting_provider";
    job.message = "Le fournisseur est temporairement limité.";
    await expect(panel).toContainText("En attente — reprise automatique");
    await expect(
      panel.getByRole("button", { name: "Réessayer" }),
    ).toBeVisible();
    await expect(panel.getByRole("progressbar")).toHaveCount(0);
    job.state = "failed";
    job.message =
      "Le traitement n’a pas pu se terminer. Votre progression est conservée. Vous pouvez réessayer.";
    await expect(panel).toContainText(job.message);
    await expect(panel).toContainText("Intervention nécessaire");
    await expect(
      panel.getByRole("button", { name: "Réessayer" }),
    ).toBeVisible();
  });
}
test("download shows durable stages and stops claiming activity when polling fails", async ({
  page,
}) => {
  await login(page);
  let progress = 0;
  let disconnected = false;
  await page.route("**/api/projects/fixture", async (route) => {
    if (disconnected) return route.abort();
    const response = await route.fetch();
    const data = await response.json();
    data.project.media = "";
    data.project.stage = "preparing";
    data.jobs = [
      {
        id: "progress-fixture",
        kind: "download",
        state: "running",
        progress,
        message: progress
          ? "Téléchargement de l’audio…"
          : "Téléchargement de la vidéo…",
      },
    ];
    await route.fulfill({ response, json: data });
  });
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  const job = page.locator(".job");
  await expect(job).toContainText("Téléchargement de la vidéo…");
  await expect(job).toContainText("0 sur 6 étapes terminées");
  await expect(job).not.toContainText("% des morceaux");
  await expect(job.locator(".activity-spinner")).toBeVisible();
  progress = 16;
  await expect(job).toContainText("1 sur 6 étapes terminées");
  await expect(job).toContainText("Téléchargement de l’audio…");
  await expect(job.getByRole("progressbar")).toHaveAttribute("value", "1");
  disconnected = true;
  await expect(page.getByRole("alert")).toContainText(
    "progression affichée n’est plus à jour",
  );
  await expect(job.locator(".activity-spinner")).toHaveCount(0);
  disconnected = false;
  await expect(job.locator(".activity-spinner")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);
  await page.screenshot({
    path: "test-results/mobile-download-progress.png",
    fullPage: true,
  });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBeTruthy();
});
test("follow stays enabled on manual scroll, is explicit, and seeks the same subtitle", async ({
  page,
}) => {
  await login(page);
  await page.route("**/api/projects/fixture", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    data.project.segments = Array.from({ length: 15 }, (_, i) => ({
      id: `scroll-${i}`,
      start_ms: i * 200,
      end_ms: (i + 1) * 200,
      arabic: "السلام عليكم",
      french: "Bonjour",
      version: 1,
    }));
    data.jobs = [
      {
        id: "waiting",
        kind: "cleanup",
        state: "waiting_provider",
        progress: 0,
        message: "Le service est temporairement limité ou indisponible.",
      },
    ];
    await route.fulfill({ response, json: data });
  });
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const follow = page.getByRole("button", {
    name: "Suivi activé",
    exact: true,
  });
  await expect(follow).toHaveAttribute("aria-pressed", "true");
  // A historical preparation job must not claim to block a completed step.
  await expect(page.locator(".job")).toHaveCount(0);
  await page.locator(".segments").dispatchEvent("wheel", { deltaY: 500 });
  await page.locator(".segments").dispatchEvent("touchmove");
  await expect(follow).toHaveAttribute("aria-pressed", "true");
  const slider = page.getByRole("slider", { name: "Position de lecture" });
  await slider.fill("2");
  await expect(page.locator("#segment-scroll-10")).toHaveClass(/active/);
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  // Seeking within the same active segment must reposition, too.
  await slider.fill("2.1");
  await expect
    .poll(() =>
      page.locator("#segment-scroll-10").evaluate((el) => {
        const player = document
          .querySelector(".player")!
          .getBoundingClientRect();
        const rect = el.getBoundingClientRect();
        return rect.top >= 0 && rect.top < player.top;
      }),
    )
    .toBeTruthy();
  await follow.click();
  await expect(
    page.getByRole("button", { name: "Suivi désactivé" }),
  ).toHaveAttribute("aria-pressed", "false");
});
test("private projects, unchanged blur, offline draft, IME flush, review and real export", async ({
  page,
  browser,
}) => {
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const arabic = page.getByRole("textbox", { name: "Arabe one", exact: true });
  await expect(arabic).toHaveValue("السلام عليكم");
  let writes = 0;
  page.on("request", (r) => {
    if (r.method() === "PATCH" && r.url().includes("/segments/")) writes++;
  });
  await arabic.focus();
  await page.getByRole("heading", { name: "Relire arabe et français" }).click();
  await page.waitForTimeout(250);
  expect(writes).toBe(0);
  // Network failure preserves text; retry must not claim a successful save.
  await page.route("**/segments/one", (route) => route.abort());
  await arabic.fill("السلام عليكم جميعا");
  await arabic.blur();
  await expect(page.locator("small[role=status]")).toContainText("Échec");
  await expect(arabic).toHaveValue("السلام عليكم جميعا");
  await page.unroute("**/segments/one");
  await page.getByRole("button", { name: "Réessayer", exact: true }).click();
  await expect(page.locator("small[role=status]")).toContainText("Enregistré");
  await page.reload();
  await openGroupedFields(page);
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("textbox", { name: "Arabe one", exact: true }),
  ).toHaveValue("السلام عليكم جميعا");
  // A second account cannot enumerate the project or fetch its media.
  const context = await browser.newContext();
  const other = await context.newPage();
  await login(other, "bob");
  await expect(
    other.getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ }),
  ).toHaveCount(0);
  const response = await other.request.get("/api/projects/fixture/media");
  expect(response.status()).toBe(404);
  await context.close();
  const text = page.getByRole("textbox", { name: "Arabe one", exact: true });
  await text.focus();
  await text.dispatchEvent("compositionstart");
  await text.fill("السلام عليكم ورحمة الله");
  await text.dispatchEvent("compositionend", { data: "الله" });
  await text.blur();
  await expect(
    page.getByRole("textbox", { name: "Français one", exact: true }),
  ).toBeVisible({ timeout: 30000 });
  await expect(
    page.getByRole("textbox", { name: "Arabe one", exact: true }),
  ).toHaveValue("السلام عليكم ورحمة الله");
  await page
    .getByRole("textbox", { name: "Français one", exact: true })
    .fill("Bonjour à toutes et à tous.");
  await expect(
    page.getByRole("button", {
      name: "Télécharger les sous-titres",
      exact: true,
    }),
  ).toBeEnabled();
  const subtitleDownload = page.waitForEvent("download");
  await page
    .getByRole("button", { name: "Télécharger les sous-titres", exact: true })
    .click();
  const srt = await subtitleDownload;
  expect(srt.suggestedFilename()).toMatch(/_fr\.srt$/);
  const srtText = await readFile((await srt.path())!, "utf8");
  expect(srtText).toContain("Bonjour à toutes et à tous.");
  expect(srtText).toContain("00:00:00,000 --> 00:00:04,000");
  expect(srtText).toContain("Bienvenue à tous.");
  expect(srtText.match(/ --> /g)).toHaveLength(1);
  await expect(
    page.getByRole("heading", { name: "Exporter la vidéo" }),
  ).toBeVisible();
  await page.getByRole("button", { name: "Créer la vidéo" }).click();
  await expect(
    page.getByRole("link", { name: "Télécharger la vidéo" }),
  ).toBeVisible({ timeout: 30000 });
  const link = page.getByRole("link", { name: "Télécharger la vidéo" });
  const downloaded = page.waitForEvent("download");
  await link.click();
  const file = await downloaded;
  expect(await file.failure()).toBeNull();
  expect(file.suggestedFilename()).toMatch(/\.mp4$/);
  expect((await readFile((await file.path())!)).length).toBeGreaterThan(1000);
  const download = await page.request.get((await link.getAttribute("href"))!);
  expect(download.status()).toBe(200);
  expect(download.headers()["content-type"]).toContain("video/mp4");
  expect((await download.body()).length).toBeGreaterThan(1000);
  // Correcting an already rendered project invalidates that render without losing it.
  const originalExport = await link.getAttribute("href");
  await openGroupedFields(page);
  const revisedFrench = page.getByRole("textbox", {
    name: "Français one",
    exact: true,
  });
  await revisedFrench.fill(
    "Bonjour, voici la traduction corrigée après export.",
  );
  await revisedFrench.blur();
  await expect(
    page.getByRole("button", { name: "Créer la vidéo", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("link", { name: "Télécharger la vidéo" }),
  ).toHaveCount(0);
  expect((await page.request.get(originalExport!)).status()).toBe(200);

  await page.getByRole("button", { name: "Créer la vidéo" }).click();
  await expect(link).toBeVisible({ timeout: 30000 });
  expect(await link.getAttribute("href")).not.toBe(originalExport);
  await openGroupedFields(page);
  const revisedArabic = page.getByRole("textbox", {
    name: "Arabe one",
    exact: true,
  });
  await revisedArabic.fill("السلام عليكم ورحمة الله وبركاته");
  await revisedArabic.blur();
  await expect(
    page.getByRole("heading", {
      name: "Relire arabe et français",
      exact: true,
    }),
  ).toBeVisible();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("textbox", { name: "Français one", exact: true }),
  ).toHaveValue("Bonjour, voici la traduction corrigée après export.");
  await page.getByText("Retraduire avec l’IA", { exact: true }).click();
  const confirmation = page.getByRole("checkbox", {
    name: "Je confirme le remplacement de la traduction française.",
  });
  await expect(confirmation).toHaveCount(1);
  await confirmation.last().check();
  await expect(confirmation.first()).toBeChecked();
  const state = await (await page.request.get("/api/projects/fixture")).json();
  expect(state.project.segments[0].french).toBe(
    "Bonjour, voici la traduction corrigée après export.",
  );
  await page.screenshot({
    path: "test-results/mobile-review.png",
    fullPage: true,
  });
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth,
    ),
  ).toBeTruthy();
});
test("two tabs conflict keeps the second draft and blocks advancing", async ({
  page,
  context,
}) => {
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const second = await context.newPage();
  await second.goto("/");
  await second
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(second);
  const a = page.getByRole("textbox", { name: "Arabe one", exact: true }),
    b = second.getByRole("textbox", { name: "Arabe one", exact: true });
  await b.fill("مسودة النافذة الثانية");
  await a.fill("تعديل النافذة الأولى");
  await a.blur();
  await expect(page.locator("small[role=status]")).toContainText("Enregistré");
  await b.blur();
  await expect(second.locator("small[role=status]")).toContainText("Échec");
  await expect(b).toHaveValue("مسودة النافذة الثانية");
  await second.close();
});
test("file import is a first class creation path and real media converges to Arabic review", async ({
  page,
}) => {
  await login(page);
  await page.getByRole("button", { name: "+ Nouvelle vidéo" }).click();
  await page
    .getByRole("button", { name: "Importer une vidéo", exact: true })
    .click();
  await page.getByLabel("Titre", { exact: true }).fill("Vidéo importée");
  await page
    .getByLabel("Vidéo de votre appareil")
    .setInputFiles("/tmp/tarjama-storage/fixture.mp4");
  await page.getByRole("button", { name: "Commencer" }).click();
  await expect(
    page.getByRole("heading", { name: "Relire arabe et français" }),
  ).toBeVisible({ timeout: 30000 });
  await expect(page.getByRole("textbox", { name: /Arabe/ })).toHaveValue(
    "السلام عليكم",
  );
  await expect(page.getByRole("textbox", { name: /Français/ })).toBeVisible();
});

test("blur saves only that field and never overwrites characters typed during a slow response", async ({
  page,
}) => {
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const a = page.getByRole("textbox", { name: "Arabe one", exact: true }),
    b = page.getByRole("textbox", { name: "Arabe two", exact: true });
  let release: () => void = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/segments/one", async (route) => {
    const result = await route.fetch();
    await held;
    await route.fulfill({ response: result });
  });
  let secondWrites = 0;
  page.on("request", (r) => {
    if (r.method() === "PATCH" && r.url().endsWith("/segments/two"))
      secondWrites++;
  });
  await a.fill("نص محفوظ عند الخروج");
  await b.focus();
  await b.fill("ما زلت أكتب هنا");
  release();
  await page.waitForTimeout(500);
  expect(secondWrites).toBe(0);
  await expect(b).toHaveValue("ما زلت أكتب هنا");
  await b.blur();
  await expect(page.locator("small[role=status]")).toContainText("Enregistré");
  expect(secondWrites).toBe(1);
});

test("step waits for compositionend when clicked while Arabic composition is active", async ({
  page,
}) => {
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Vidéo importée/ })
    .click();
  const field = page.getByRole("textbox", { name: /Arabe/ });
  await field.focus();
  await field.dispatchEvent("compositionstart");
  await field.fill("كلمات أثناء الكتابة");
  let advanced = false;
  page.on("request", (r) => {
    if (r.url().endsWith("/advance")) advanced = true;
  });
  await page
    .getByRole("button", { name: "Créer la vidéo", exact: true })
    .last()
    .evaluate((button: HTMLButtonElement) => button.click());
  await page.waitForTimeout(100);
  expect(advanced).toBe(false);
  await field.evaluate((el: HTMLTextAreaElement) => {
    el.value = "كلمات عربية مكتملة";
    el.dispatchEvent(
      new CompositionEvent("compositionend", { bubbles: true, data: "مكتملة" }),
    );
  });
  await expect(page.getByRole("textbox", { name: /Français/ })).toBeVisible({
    timeout: 30000,
  });
  await expect(page.getByRole("textbox", { name: /Arabe/ })).toHaveValue(
    "كلمات عربية مكتملة",
  );
});

test("audio keeps playing while editing without stealing focus", async ({
  page,
}) => {
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Vidéo importée/ })
    .click();
  const field = page.getByRole("textbox", { name: /Français/ });
  await expect(field).toBeVisible();
  await page.getByRole("button", { name: "Lecture", exact: true }).click();
  await field.focus();
  await expect
    .poll(() =>
      page.locator("video").evaluate((v: HTMLVideoElement) => v.currentTime),
    )
    .toBeGreaterThan(0);
  await expect(field).toBeFocused();
  await expect
    .poll(() =>
      page.locator("video").evaluate((v: HTMLVideoElement) => v.paused),
    )
    .toBe(false);
  await page.getByRole("button", { name: "Pause", exact: true }).click();
});

test("desktop playback shortcuts preserve text, range and button keyboard behavior", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 932 });
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const video = page.locator("video");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).readyState))
    .toBeGreaterThan(0);
  await page.locator("body").click({ position: { x: 5, y: 5 } });
  await page.keyboard.press("ArrowRight");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).currentTime))
    .toBeCloseTo(4, 0);
  await page.keyboard.press("ArrowLeft");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).currentTime))
    .toBe(0);
  await page.getByRole("textbox", { name: "Titre du projet" }).focus();
  await page.keyboard.press("ArrowRight");
  expect(await video.evaluate((v) => (v as HTMLVideoElement).currentTime)).toBe(
    0,
  );
  await page.getByRole("textbox", { name: "Arabe one", exact: true }).focus();
  await page.keyboard.press("ArrowRight");
  expect(await video.evaluate((v) => (v as HTMLVideoElement).currentTime)).toBe(
    0,
  );
  const slider = page.getByRole("slider", { name: "Position de lecture" });
  await slider.focus();
  await page.keyboard.press("ArrowRight");
  await expect(slider).toHaveValue("0.1");
  await page.getByRole("button", { name: "Suivi activé", exact: true }).click();
  await page.locator("body").click({ position: { x: 5, y: 5 } });
  const scroll = await page.evaluate(() => scrollY);
  await page.keyboard.down("Space");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).paused))
    .toBe(false);
  await page.keyboard.down("Space"); // Holding the key must not toggle repeatedly.
  await page.keyboard.up("Space");
  expect(await video.evaluate((v) => (v as HTMLVideoElement).paused)).toBe(
    false,
  );
  expect(await page.evaluate(() => scrollY)).toBe(scroll);
  await page.keyboard.press("Space");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).paused))
    .toBe(true);
  const text = page.getByRole("textbox", { name: "Arabe one", exact: true });
  await text.focus();
  await page.keyboard.press("Space");
  expect(await video.evaluate((v) => (v as HTMLVideoElement).paused)).toBe(
    true,
  );
  await page.keyboard.press("Backspace");
  await slider.focus();
  await page.keyboard.press("Space");
  expect(await video.evaluate((v) => (v as HTMLVideoElement).paused)).toBe(
    true,
  );
  await page.getByRole("button", { name: "Lecture", exact: true }).focus();
  await page.keyboard.press("Space");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).paused))
    .toBe(false);
  await page.keyboard.press("Space");
  await expect
    .poll(() => video.evaluate((v) => (v as HTMLVideoElement).paused))
    .toBe(true);
});

test("source link copies the exact URL and reports clipboard refusal", async ({
  page,
  context,
}) => {
  const source = "https://www.youtube.com/watch?v=b1MKJ5gHig0";
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.route("**/api/projects/fixture", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    data.project.url = source;
    await route.fulfill({ response, json: data });
  });
  await login(page);
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await openGroupedFields(page);
  const copy = page.getByRole("button", { name: "Copier le lien YouTube" });
  await expect(copy).toContainText(source);
  await copy.click();
  await expect(page.getByText("Lien copié", { exact: true })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    source,
  );
  await expect(
    page.getByRole("link", { name: "Ouvrir la vidéo YouTube" }),
  ).toHaveAttribute("href", source);
  await page.evaluate(() => {
    navigator.clipboard.writeText = async () => {
      throw new Error("denied");
    };
  });
  await copy.click();
  await expect(page.getByText(/Copie indisponible/)).toBeVisible();
});

test("link download offers upload only after failure or cancellation", async ({
  page,
}) => {
  await login(page);
  let state = "queued";
  await page.route("**/api/projects/fixture", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    data.project.media = "";
    data.project.segments = [];
    data.project.stage = "preparing";
    data.project.url = "https://www.youtube.com/watch?v=b1MKJ5gHig0";
    data.jobs = [
      { id: "choice", kind: "download", state, progress: 0, message: state },
    ];
    await route.fulfill({ response, json: data });
  });
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  const file = page.getByLabel("Importer la vidéo depuis mon appareil");
  for (const active of ["queued", "running", "waiting_provider"]) {
    state = active;
    await expect(page.locator(".job")).toContainText(active);
    await expect(file).toHaveCount(0);
    if (active === "waiting_provider")
      await expect(
        page.getByRole("button", { name: "Annuler", exact: true }),
      ).toBeVisible();
  }
  state = "failed";
  await expect(file).toBeVisible();
  await page.screenshot({ path: "test-results/download-fallback.png" });
  state = "cancelled";
  await expect(
    page.getByText("Traitement annulé.", { exact: false }),
  ).toBeVisible();
  await expect(file).toBeVisible();
  state = "running";
  await expect(file).toHaveCount(0);
  await page.screenshot({ path: "test-results/download-exclusive.png" });
});

test("raw Arabic is hidden until automatic cleanup has finished", async ({
  page,
}) => {
  await login(page);
  let stage = "cleaning";
  await page.route("**/api/projects/fixture", async (route) => {
    const response = await route.fetch();
    const data = await response.json();
    data.project.stage = stage;
    data.project.segments = [
      { id: "raw", start_ms: 0, end_ms: 2000, arabic: "نص خام", version: 1 },
    ];
    data.jobs =
      stage === "cleaning"
        ? [
            {
              id: "cleanup",
              kind: "cleanup",
              state: "failed",
              progress: 49,
              message: "Réponse incomplète",
            },
          ]
        : [];
    await route.fulfill({ response, json: data });
  });
  await page
    .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
    .click();
  await expect(
    page.getByText(/Vous pourrez relire et modifier l’arabe/),
  ).toBeVisible();
  await expect(page.getByRole("textbox", { name: /Arabe/ })).toHaveCount(0);
  await expect(page.getByText("نص خام", { exact: true })).toHaveCount(0);
  await expect(
    page.getByRole("button", { name: "Valider et traduire", exact: true }),
  ).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Suivi activé" })).toHaveCount(
    0,
  );
  stage = "arabic";
  await expect(
    page.getByRole("textbox", { name: "Arabe raw", exact: true }),
  ).toBeEditable();
  await expect(
    page.getByText(/Vous pourrez relire et modifier l’arabe/),
  ).toHaveCount(0);
});

for (const state of ["cancelled", "failed"]) {
  test(`export ${state}: primary action resumes the existing job and exposes its state`, async ({
    page,
  }) => {
    await login(page);
    const job = {
      id: "existing-low-export",
      generation: 0,
      kind: "export_fr_low",
      state,
      progress: 33,
      message: "",
      source_version: 0,
    };
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      data.project.stage = "ready";
      job.source_version = data.project.version;
      job.generation = data.project.generation;
      data.jobs = [job];
      await route.fulfill({ response, json: data });
    });
    let creates = 0;
    page.on("request", (r) => {
      if (r.method() === "POST" && r.url().endsWith("/exports")) creates++;
    });
    let retries = 0;
    let release!: () => void;
    const held = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route("**/jobs/existing-low-export/retry", async (route) => {
      expect(route.request().method()).toBe("POST");
      retries++;
      await held;
      job.state = "queued";
      await route.fulfill({ status: 204 });
    });
    await page.goto("/projets/fixture/exporter");
    const panel = page.locator(".export-panel");
    await panel
      .getByRole("button", {
        name:
          state === "cancelled"
            ? "Reprendre la création"
            : "Réessayer la création",
      })
      .click();
    await expect(
      panel.getByRole("button", { name: "Envoi de la demande…" }),
    ).toBeDisabled();
    expect(retries).toBe(1);
    expect(creates).toBe(0);
    release();
    await expect(
      panel.getByRole("button", { name: "Création en cours…" }),
    ).toBeDisabled();
    for (const active of ["running", "waiting_provider"]) {
      job.state = active;
      await page.reload();
      await expect(
        panel.getByRole("button", { name: "Création en cours…" }),
      ).toBeDisabled();
    }
    job.state = "succeeded";
    await expect(
      panel.getByRole("link", { name: "Télécharger la vidéo" }),
    ).toBeEnabled();
    await expect(
      panel.getByRole("link", { name: "Télécharger la vidéo" }),
    ).toBeVisible();
    await panel.getByLabel("Qualité").selectOption("high");
    await expect(
      panel.getByRole("button", { name: "Créer la vidéo" }),
    ).toBeEnabled();
    await panel.getByLabel("Qualité").selectOption("low");
    await expect(
      panel.getByRole("link", { name: "Télécharger la vidéo" }),
    ).toBeEnabled();
    expect(retries).toBe(1);
    expect(creates).toBe(0);
  });
}

for (const uploaded of [true, false]) {
  test(`expired ${uploaded ? "uploaded" : "YouTube"} video keeps subtitles and offers the correct recovery`, async ({
    page,
  }) => {
    await login(page);
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      data.project.stage = "ready";
      data.project.media = "";
      data.project.media_expired = true;
      data.project.media_uploaded = uploaded;
      data.project.url = uploaded
        ? ""
        : "https://www.youtube.com/watch?v=b1MKJ5gHig0";
      data.project.translation_source = data.project.arabic_version;
      data.project.segments.forEach((s: { french: string }) => {
        s.french = "Ma traduction conservée";
      });
      data.jobs = [
        {
          id: "expired",
          kind: "export_fr_low",
          source_version: data.project.version,
          generation: data.project.generation,
          state: "expired",
          progress: 100,
          message: "",
        },
      ];
      await route.fulfill({ response, json: data });
    });
    await page.goto("/projets/fixture/exporter");
    await expect(page.locator(".segments")).toBeVisible();
    await expect(page.locator("video")).toHaveCount(0);
    await expect(page.locator(".job")).toHaveCount(0);
    if (uploaded) {
      await expect(
        page.getByLabel("Réimporter la vidéo originale"),
      ).toBeEnabled();
      await expect(
        page.getByRole("button", { name: "Créer la vidéo", exact: true }),
      ).toBeDisabled();
      await expect(
        page.getByRole("region", { name: "Lecteur indisponible" }),
      ).toContainText("une semaine");
    } else {
      await expect(
        page.getByRole("button", { name: "Créer la vidéo", exact: true }),
      ).toBeEnabled();
      await expect(
        page.getByRole("button", {
          name: "Récupérer la vidéo",
        }),
      ).toBeEnabled();
      await expect(
        page.getByRole("region", { name: "Lecteur indisponible" }),
      ).toContainText("depuis YouTube");
    }
    await expect(
      page.getByRole("heading", {
        name: "Exporter les sous-titres",
        exact: true,
      }),
    ).toBeVisible();
    await expect(
      page.getByRole("button", { name: "Télécharger les sous-titres" }),
    ).toBeEnabled();
    await openGroupedFields(page);
    await expect(
      page.getByRole("textbox", { name: "Français one", exact: true }),
    ).toHaveValue("Ma traduction conservée");
    await page.unrouteAll({ behavior: "wait" });
  });
}
