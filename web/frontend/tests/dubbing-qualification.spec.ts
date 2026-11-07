import { expect, test } from "@playwright/test";

for (const width of [393, 1440]) {
  test(`the original stays available while a separate dub progresses at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto("/projets");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    let version = 0,
      generation = 0,
      dubState = "";
    await page.route("**/api/voice", (route) =>
      route.fulfill({
        json: { voice_id: "4482", voices: [], available: true },
      }),
    );
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      Object.assign(data.project, {
        stage: "ready",
        translation_source: data.project.arabic_version,
        confirmed_review: data.project.version,
      });
      data.project.segments.forEach((segment: { french: string }) => {
        segment.french = "Texte vérifié.";
      });
      version = data.project.version;
      generation = data.project.generation;
      data.jobs = [
        {
          id: "original-test",
          kind: "export_fr_low",
          state: "succeeded",
          progress: 3,
          message: "",
          generation,
          source_version: version,
        },
        {
          id: "original-high-test",
          kind: "export_fr_high",
          state: "succeeded",
          progress: 3,
          message: "",
          generation,
          source_version: version,
        },
      ];
      await route.fulfill({ response, json: data });
    });
    await page.route("**/api/projects/fixture/doublages", (route) =>
      route.fulfill({
        json: dubState
          ? [
              {
                id: "dub-test",
                state: dubState,
                source_version: version,
                generation,
                quality: "high",
                remaining_seconds: null,
              },
            ]
          : [],
      }),
    );
    await page.route("**/api/projects/fixture/exports", async (route) => {
      const body = route.request().postDataJSON();
      expect(body.dub).toBe(true);
      expect(body.quality).toBe("high");
      dubState = "queued";
      await route.fulfill({ json: {} });
    });
    await page.goto("/projets/fixture/exporter");
    const original = page.getByRole("link", {
      name: "Télécharger la vidéo",
      exact: true,
    });
    await expect(original).toBeVisible();
    const quality = page.getByRole("combobox", {
      name: "Qualité",
      exact: true,
    });
    await quality.selectOption("high");
    await expect(
      page.getByRole("checkbox", { name: "Ajouter une version doublée" }),
    ).toBeEnabled();
    await page
      .getByRole("checkbox", { name: "Ajouter une version doublée" })
      .check();
    await page
      .getByRole("button", { name: "Créer la version doublée" })
      .click();
    await expect(
      page.getByText("Doublage en attente…", { exact: false }),
    ).toBeVisible();
    await expect(original).toBeVisible();
    dubState = "succeeded";
    await expect(
      page.getByRole("link", { name: "Télécharger la vidéo doublée" }),
    ).toBeVisible();
    await expect(original).toBeVisible();
  });
}
