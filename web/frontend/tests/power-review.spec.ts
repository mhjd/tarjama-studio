import { readFile } from "node:fs/promises";
import { expect, test } from "@playwright/test";

test.describe("Relecture power user sur PostgreSQL et API réels", () => {
  test.skip(process.env.FIXTURE_POWER_REVIEW !== "1", "fixture isolée requise");

  // A single scenario owns this project, including the reload and true exports.
  // Run each browser with a fresh fixture database.
  test("minutage, fusion et suppression sur mobile et bureau", async ({
    page,
    browser,
    baseURL,
  }) => {
    test.setTimeout(90000);
    await page.setViewportSize({ width: 390, height: 844 });
    await page.goto("/projets/power-review");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    const rows = page.locator(".segments article");
    const a = rows.filter({
      has: page.getByRole("textbox", { name: "Français a", exact: true }),
    });
    const b = rows.filter({
      has: page.getByRole("textbox", { name: "Français b", exact: true }),
    });
    const openPersonalization = async () => {
      await page.getByRole("button", { name: "Compte", exact: true }).click();
      await page
        .getByRole("button", { name: "Personnalisation", exact: true })
        .click();
    };
    const option = page.getByRole("checkbox", { name: "Mode power user" });
    const undo = page.getByRole("button", {
      name: "Annuler la dernière modification",
    });
    const timing = page.getByRole("form", { name: "Modifier le minutage" });

    await expect(rows).toHaveCount(4);
    await expect(a.getByRole("textbox", { name: "Français a" })).toHaveValue(
      "Approchez un peu.",
    );
    await expect(a.getByRole("textbox", { name: "Arabe a" })).toBeEditable();
    await expect(
      page.getByRole("button", { name: "Modifier le minutage" }),
    ).toHaveCount(0);
    await expect
      .poll(() =>
        page.locator("video").evaluate((v: HTMLVideoElement) => v.readyState),
      )
      .toBeGreaterThan(0);
    await b.locator(".timestamp").click();
    expect(
      await page
        .locator("video")
        .evaluate((v: HTMLVideoElement) => v.currentTime),
    ).toBeCloseTo(5.25, 2);

    await expect(option).toHaveCount(0);
    await openPersonalization();
    await expect(option).not.toBeChecked();
    await option.click();
    await expect(option).toBeChecked();

    const second = await browser.newContext({ baseURL });
    try {
      const fresh = await second.newPage();
      await fresh.goto("/compte/personnalisation");
      await fresh.getByRole("button", { name: "Compte test alice" }).click();
      await expect(
        fresh.getByRole("checkbox", { name: "Mode power user" }),
      ).toBeChecked();
      await fresh.goto("/projets/power-review");
      await expect(
        fresh.getByRole("button", { name: "Modifier le minutage" }).first(),
      ).toBeEnabled();
    } finally {
      await second.close();
    }

    await page.getByRole("button", { name: "← Retour" }).click();
    await expect(rows).toHaveCount(4);
    await page.reload();
    await expect(rows).toHaveCount(4);
    await expect(
      a.getByRole("button", { name: "Modifier le minutage" }),
    ).toBeEnabled();
    const player = page.getByRole("region", { name: "Lecteur vidéo" });
    const timeline = player.locator(".player-timeline");
    await expect(
      timeline.getByRole("button", {
        name: "Annuler la dernière modification",
      }),
    ).toHaveCount(1);
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 844 });
      await b.scrollIntoViewIfNeeded();
      const [outer, button, slider, playback] = await Promise.all([
        player.boundingBox(),
        undo.boundingBox(),
        timeline
          .getByRole("slider", { name: "Position de lecture" })
          .boundingBox(),
        player
          .getByRole("button", { name: "Lecture", exact: true })
          .boundingBox(),
      ]);
      expect(outer && button && slider && playback).toBeTruthy();
      expect(button!.x).toBeGreaterThanOrEqual(outer!.x);
      expect(button!.x + button!.width).toBeLessThanOrEqual(
        outer!.x + outer!.width,
      );
      expect(button!.y + button!.height).toBeLessThanOrEqual(
        outer!.y + outer!.height,
      );
      expect(slider!.width).toBeGreaterThanOrEqual(64);
      expect(button!.x).toBeGreaterThanOrEqual(slider!.x + slider!.width);
      expect(button!.y).toBeGreaterThanOrEqual(playback!.y + playback!.height);
    }
    await page.setViewportSize({ width: 390, height: 844 });
    const lastMerge = rows
      .last()
      .getByRole("button", { name: "Fusionner avec le suivant" });
    await expect(lastMerge).toBeDisabled();
    await expect(lastMerge).toHaveCSS("cursor", "default");

    const projectRoute = "**/api/projects/power-review";
    const groupsRoute = "**/api/projects/power-review/review-groups";
    let offset = 10 * 60_000;
    await page.route(projectRoute, async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      data.project.duration_ms = 2 * 3_600_000;
      await route.fulfill({ response, json: data });
    });
    await page.route(groupsRoute, async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      for (const cue of data.groups) {
        cue.start_ms += offset;
        cue.end_ms += offset;
      }
      await route.fulfill({ response, json: data });
    });
    for (const at of [
      { offset: 10 * 60_000, minute: "10", hourVisible: false },
      { offset: 3_596_000, minute: "59", hourVisible: true },
      { offset: 70 * 60_000, minute: "10", hourVisible: false },
    ]) {
      offset = at.offset;
      await page.reload();
      await a.getByRole("button", { name: "Modifier le minutage" }).click();
      await expect(
        timing.getByRole("textbox", { name: "Début — Minutes" }),
      ).toHaveValue(at.minute);
      await expect(
        timing.getByRole("textbox", { name: "Début — Heures" }),
      ).toHaveCount(at.hourVisible ? 1 : 0);
      await timing
        .getByRole("button", { name: "Annuler", exact: true })
        .click();
    }
    await page.unroute(projectRoute);
    await page.unroute(groupsRoute);
    await page.reload();
    await expect
      .poll(() =>
        page.locator("video").evaluate((v: HTMLVideoElement) => v.readyState),
      )
      .toBeGreaterThan(0);

    await b.locator(".timestamp").click();
    await a.getByRole("button", { name: "Modifier le minutage" }).click();
    const part = (boundary: "Début" | "Fin", unit: string) =>
      timing.getByRole("textbox", {
        name: `${boundary} — ${unit}`,
        exact: true,
      });
    const write = async (
      boundary: "Début" | "Fin",
      seconds: string,
      ms: string,
    ) => {
      await part(boundary, "Secondes").fill(seconds);
      await part(boundary, "Millisecondes").fill(ms);
    };
    for (const width of [320, 390, 1440]) {
      await page.setViewportSize({ width, height: 844 });
      await expect(
        timing.getByText("ms", { exact: true }).first(),
      ).toBeVisible();
      const fields = await timing
        .locator(".review-time-part input")
        .evaluateAll((nodes) =>
          nodes.map((node) => {
            const { x, y, width, height } = node.getBoundingClientRect();
            return { x, y, width, height };
          }),
        );
      const actions = await timing
        .locator(".review-change-actions")
        .boundingBox();
      expect(actions).not.toBeNull();
      expect(fields).toHaveLength(4);
      expect(
        fields.every((field) => field.width <= 64 && field.height >= 44),
      ).toBe(true);
      expect(
        fields.every((field) => field.y + field.height + 6 <= actions!.y),
      ).toBe(true);
      for (const [i, field] of fields.entries()) {
        for (const other of fields.slice(i + 1)) {
          expect(
            other.x >= field.x + field.width + 6 ||
              field.x >= other.x + other.width + 6 ||
              other.y >= field.y + field.height + 6 ||
              field.y >= other.y + other.height + 6,
          ).toBe(true);
        }
      }
    }
    await page.setViewportSize({ width: 390, height: 844 });

    await part("Début", "Millisecondes").fill("501");
    const aTiming = a.getByRole("button", { name: "Modifier le minutage" });
    const bTiming = b.getByRole("button", { name: "Modifier le minutage" });
    await expect(bTiming).toBeEnabled();
    await expect(
      b.getByRole("button", { name: "Fusionner avec le suivant" }),
    ).toBeEnabled();
    await bTiming.click();
    await expect(
      b.getByRole("form", { name: "Modifier le minutage" }),
    ).toBeVisible();
    await expect(timing).toHaveCount(1);
    await aTiming.click();
    await expect(
      a.getByRole("form", { name: "Modifier le minutage" }),
    ).toBeVisible();
    await expect(timing).toHaveCount(1);
    await expect(part("Début", "Secondes")).toHaveValue("00");
    await expect(part("Début", "Millisecondes")).toHaveValue("750");
    await expect(part("Début", "Heures")).toHaveCount(0);
    await expect(part("Fin", "Minutes")).toHaveCount(0);
    await timing
      .getByRole("button", {
        name: "Prendre la position du lecteur pour la fin",
      })
      .click();
    await expect(part("Fin", "Secondes")).toHaveValue("05");
    await expect(part("Fin", "Millisecondes")).toHaveValue("250");
    await write("Fin", "04", "750");
    await expect(timing.getByText("0,5 s de blanc après.")).toBeVisible();
    await write("Fin", "05", "751");
    await expect(
      timing.getByText(/Le début du sous-titre suivant avancera/),
    ).toHaveText(/05,751/);
    await write("Fin", "09", "750");
    await expect(timing.getByText(/La fin doit être à .*09,749/)).toBeVisible();
    const saveTiming = timing.getByRole("button", {
      name: "Enregistrer le minutage",
    });
    await expect(saveTiming).toBeDisabled();
    await expect(saveTiming).toHaveCSS("cursor", "default");
    await timing.getByRole("button", { name: "Annuler", exact: true }).click();
    await expect(timing).toHaveCount(0);
    await expect(undo).toBeDisabled();
    await undo.hover();
    await expect(undo).toHaveCSS("cursor", "default");

    // Click a structural action straight from an edited text field. The text
    // acknowledgement must land before the version used to change timings.
    const frenchA = a.getByRole("textbox", { name: "Français a" });
    await frenchA.fill("Approchez un peu, je vous prie.");
    await a.getByRole("button", { name: "Modifier le minutage" }).click();
    await write("Début", "00", "501");
    await write("Fin", "05", "751");
    await expect(
      timing.getByText(/La fin du sous-titre précédent reculera/),
    ).toHaveText(/00,501/);
    await timing
      .getByRole("button", { name: "Enregistrer le minutage" })
      .click();
    await expect(undo).toBeEnabled();
    const fetchSRT = async () => {
      const dl = page.waitForEvent("download");
      await page
        .getByRole("button", { name: "Télécharger les sous-titres" })
        .click();
      return readFile((await (await dl).path())!, "utf8");
    };
    let srt = await fetchSRT();
    expect(srt).toContain("00:00:00,501 --> 00:00:05,751");
    expect(srt).toContain("00:00:05,751 --> 00:00:09,750");
    expect(srt.replace(/\s+/g, " ")).toContain(
      "Approchez un peu, je vous prie.",
    );
    await undo.click();
    await expect(
      a.getByRole("button", { name: "Modifier le minutage" }),
    ).toBeEnabled();
    await expect(frenchA).toHaveValue("Approchez un peu, je vous prie.");

    await page.setViewportSize({ width: 1440, height: 980 });
    await bTiming.click();
    await expect(timing).toBeVisible();
    await a.getByRole("button", { name: "Fusionner avec le suivant" }).click();
    await expect(timing).toHaveCount(0);
    await expect(
      page.getByRole("form", { name: "Fusionner les sous-titres" }),
    ).toHaveCount(0);
    await expect(rows).toHaveCount(3);
    await expect(frenchA).toHaveValue(
      "Approchez un peu, je vous prie. Écoutez bien le passage.",
    );
    await undo.click();
    await expect(rows).toHaveCount(4);
    await aTiming.click();
    await expect(timing).toBeVisible();
    await a.getByRole("button", { name: "Fusionner avec le suivant" }).click();
    await expect(timing).toHaveCount(0);
    await expect(
      page.getByRole("form", { name: "Fusionner les sous-titres" }),
    ).toHaveCount(0);
    await expect(rows).toHaveCount(3);

    await openPersonalization();
    await option.click();
    await expect(option).not.toBeChecked();
    await page.getByRole("button", { name: "← Retour" }).click();
    await expect(rows).toHaveCount(3);
    await page.reload();
    await expect(rows).toHaveCount(3);
    await expect(a.getByRole("textbox", { name: "Arabe a" })).toHaveValue(
      "اقتربوا من فضلكم استمعوا جيدا",
    );
    await expect(frenchA).toBeEditable();
    await expect(a.getByRole("button")).toHaveCount(1);
    srt = await fetchSRT();
    expect(srt.match(/ --> /g)).toHaveLength(3);
    expect(srt).toContain("00:00:00,750 --> 00:00:09,750");

    await openPersonalization();
    await option.click();
    await expect(option).toBeChecked();
    await page.getByRole("button", { name: "← Retour" }).click();
    await a.getByRole("button", { name: "Supprimer ce sous-titre" }).click();
    const confirm = page.getByRole("form", {
      name: "Supprimer ce sous-titre ?",
    });
    await expect(confirm.getByText(/textes arabe et français/)).toBeVisible();
    await confirm.getByRole("button", { name: "Annuler", exact: true }).click();
    await expect(rows).toHaveCount(3);
    await a.getByRole("button", { name: "Supprimer ce sous-titre" }).click();
    await confirm
      .getByRole("button", { name: "Supprimer le sous-titre", exact: true })
      .click();
    await expect(rows).toHaveCount(2);
    await page.reload();
    await expect(rows).toHaveCount(2);
    srt = await fetchSRT();
    expect(srt.match(/ --> /g)).toHaveLength(2);
    expect(srt).toContain("00:00:00,000 --> 00:00:00,750");
    expect(srt).toContain("00:00:09,750 --> 00:00:12,000");
    await expect(undo).toContainText("(2)");
    await page.keyboard.press("Control+z");
    await expect(rows).toHaveCount(3);
    await expect(frenchA).toHaveValue(
      "Approchez un peu, je vous prie. Écoutez bien le passage.",
    );
    await expect(undo).toContainText("(1)");
    await frenchA.focus();
    await page.keyboard.press("Control+z");
    await expect(rows).toHaveCount(3);
    await expect(undo).toContainText("(1)");
    await undo.focus();
    await page.keyboard.press("Meta+z");
    await expect(rows).toHaveCount(4);
    await expect(undo).toBeDisabled();
    await a.getByRole("button", { name: "Fusionner avec le suivant" }).click();
    await expect(rows).toHaveCount(3);

    // Exercise the ordinary export worker on the actual portrait fixture.
    await page
      .getByRole("button", { name: "Créer la vidéo", exact: true })
      .click();
    await expect(
      page.getByRole("link", { name: "Télécharger la vidéo", exact: true }),
    ).toBeVisible({ timeout: 25000 });
    const video = page.waitForEvent("download");
    await page
      .getByRole("link", { name: "Télécharger la vidéo", exact: true })
      .click();
    const bytes = await readFile((await (await video).path())!);
    expect(bytes.subarray(4, 8).toString()).toBe("ftyp");
  });
});
