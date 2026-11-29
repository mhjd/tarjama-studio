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
    await expect(
      rows.last().getByRole("button", { name: "Fusionner avec le suivant" }),
    ).toBeDisabled();

    await b.locator(".timestamp").click();
    await a.getByRole("button", { name: "Modifier le minutage" }).click();
    await expect(timing.getByRole("textbox", { name: "Début" })).toHaveValue(
      "00:00:00,750",
    );
    await timing
      .getByRole("button", {
        name: "Prendre la position du lecteur pour la fin",
      })
      .click();
    const end = timing.getByRole("textbox", { name: "Fin" });
    await expect(end).toHaveValue("00:00:05,250");
    await end.fill("00:00:04,750");
    await expect(timing.getByText("0,5 s de blanc après.")).toBeVisible();
    await end.fill("00:00:05,751");
    await expect(
      timing.getByText(/Le début du sous-titre suivant avancera/),
    ).toHaveText(/05,751/);
    await end.fill("00:00:09,750");
    await expect(timing.getByText(/La fin doit être à .*09,749/)).toBeVisible();
    await expect(
      timing.getByRole("button", { name: "Enregistrer le minutage" }),
    ).toBeDisabled();
    await timing.getByRole("button", { name: "Annuler", exact: true }).click();
    await expect(timing).toHaveCount(0);
    await expect(undo).toHaveCount(0);

    // Click a structural action straight from an edited text field. The text
    // acknowledgement must land before the version used to change timings.
    const frenchA = a.getByRole("textbox", { name: "Français a" });
    await frenchA.fill("Approchez un peu, je vous prie.");
    await a.getByRole("button", { name: "Modifier le minutage" }).click();
    await timing.getByRole("textbox", { name: "Début" }).fill("00:00:00,501");
    await end.fill("00:00:05,751");
    await expect(
      timing.getByText(/La fin du sous-titre précédent reculera/),
    ).toHaveText(/00,501/);
    await timing
      .getByRole("button", { name: "Enregistrer le minutage" })
      .click();
    await expect(undo).toBeVisible();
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
    await a.getByRole("button", { name: "Fusionner avec le suivant" }).click();
    await page
      .getByRole("form", { name: "Fusionner les sous-titres" })
      .getByRole("button", { name: "Fusionner", exact: true })
      .click();
    await expect(rows).toHaveCount(3);
    await expect(frenchA).toHaveValue(
      "Approchez un peu, je vous prie. Écoutez bien le passage.",
    );
    await undo.click();
    await expect(rows).toHaveCount(4);
    await a.getByRole("button", { name: "Fusionner avec le suivant" }).click();
    await page
      .getByRole("form", { name: "Fusionner les sous-titres" })
      .getByRole("button", { name: "Fusionner", exact: true })
      .click();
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
    await undo.click();
    await expect(rows).toHaveCount(3);
    await expect(frenchA).toHaveValue(
      "Approchez un peu, je vous prie. Écoutez bien le passage.",
    );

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
