import { test, expect } from "@playwright/test";

for (const width of [393, 412, 1440]) {
  test(`export quality and busy state survive navigation at ${width}px`, async ({
    page,
  }) => {
    await page.setViewportSize({ width, height: width === 393 ? 852 : 915 });
    await page.goto("/projets");
    await page.getByRole("button", { name: "Compte test alice" }).click();
    let state = "running";
    let stale = false;
    let requests = 0;
    await page.route("**/api/projects/fixture", async (route) => {
      const response = await route.fetch();
      const data = await response.json();
      Object.assign(data.project, {
        stage: "ready",
        translation_source: data.project.arabic_version,
      });
      data.project.segments.forEach((s: { french: string }) => {
        s.french = "Texte de test.";
      });
      data.jobs = [
        {
          id: "high-render",
          kind: "export_fr_high",
          state,
          progress: 1,
          message: "",
          generation: data.project.generation,
          source_version: data.project.version - (stale ? 1 : 0),
        },
      ];
      await route.fulfill({ response, json: data });
    });
    page.on("request", (r) => {
      if (r.method() === "POST" && r.url().endsWith("/exports")) requests++;
    });
    await page.goto("/projets/fixture/exporter");
    const quality = page.getByRole("combobox", {
      name: "Qualité",
      exact: true,
    });
    await expect(quality).toHaveValue("high");
    await expect(
      page.getByRole("button", { name: "Création en cours…", exact: true }),
    ).toBeDisabled();
    await quality.selectOption("low");
    // Switching qualities must not enable another render while High is active.
    await expect(
      page.getByRole("button", { name: "Création en cours…", exact: true }),
    ).toBeDisabled();
    await quality.selectOption("high");
    await page
      .getByRole("button", { name: "← Mes projets", exact: true })
      .click();
    await page
      .getByRole("button", { name: /^Ouvrir le projet Cours d’arabe/ })
      .click();
    await page
      .getByRole("button", { name: "4. Exporter", exact: true })
      .click();
    await expect(quality).toHaveValue("high");
    await expect(
      page.getByRole("button", { name: "Création en cours…", exact: true }),
    ).toBeDisabled();
    await page.reload();
    await expect(quality).toHaveValue("high");
    state = "succeeded";
    await expect(
      page.getByRole("link", { name: "Télécharger la vidéo", exact: true }),
    ).toBeVisible();
    await quality.selectOption("low");
    await expect(
      page.getByRole("link", {
        name: "Télécharger · Haute qualité",
        exact: true,
      }),
    ).toBeVisible();
    await page.reload();
    await expect(quality).toHaveValue("low");
    await expect(
      page.getByRole("link", {
        name: "Télécharger · Haute qualité",
        exact: true,
      }),
    ).toBeVisible();
    stale = true;
    await expect(
      page.getByText("Les textes ont été modifiés depuis le dernier rendu.", {
        exact: false,
      }),
    ).toBeVisible();
    await expect(page.locator('a[href$="/exports/high-render"]')).toHaveCount(
      0,
    );
    await expect(
      page.getByRole("button", { name: "Créer la vidéo", exact: true }),
    ).toBeEnabled();
    expect(requests).toBe(0);
  });
}
