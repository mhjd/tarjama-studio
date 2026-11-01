import { test, expect } from "@playwright/test";

test("legacy Arabic project translates on opening and remains one accessible page", async ({
  page,
}) => {
  await page.goto("/projets/fixture/corriger");
  await page.getByRole("button", { name: "Compte test alice" }).click();
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("list", { name: "Étapes du projet" }),
  ).toHaveCount(0);
  await expect(
    page.getByRole("heading", { name: "Exporter la vidéo", exact: true }),
  ).toBeVisible();
  await expect(
    page.getByRole("heading", {
      name: "Exporter les sous-titres",
      exact: true,
    }),
  ).toBeVisible();
  const modifiers = page.getByRole("button", {
    name: "Modifier les textes",
    exact: true,
  });
  await expect(modifiers.first()).toBeVisible();
  await modifiers.first().click();
  const field = page.getByRole("textbox", {
    name: "Français one",
    exact: true,
  });
  await field.fill("Ma correction française conservée.");
  await page.getByRole("button", { name: "Terminer la modification" }).click();
  await expect(
    page.getByText("Ma correction française conservée.", { exact: false }),
  ).toBeVisible();
  await page.reload();
  await expect(
    page.getByText(/Ma correction française conservée/),
  ).toBeVisible();
  await page
    .getByRole("button", { name: "Créer la vidéo", exact: true })
    .click();
  await expect(
    page.getByRole("link", { name: "Télécharger la vidéo", exact: true }),
  ).toBeVisible({ timeout: 30000 });
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("checkbox", { name: "Ajouter une version doublée" }),
  ).toBeDisabled();
  const download = await Promise.all([
    page.waitForEvent("download"),
    page
      .getByRole("link", { name: "Télécharger la vidéo", exact: true })
      .click(),
  ]);
  expect(download[0].suggestedFilename()).toMatch(/\.mp4$/);
});

test("three provisional voices are saved privately without enabling generation", async ({
  page,
}) => {
  await page.goto("/compte/voix");
  await page.getByRole("button", { name: "Compte test bob" }).click();
  await expect(page.getByRole("radio")).toHaveCount(3);
  await page.getByRole("radio").nth(1).check();
  await expect(page.getByRole("status")).toHaveText("Enregistré");
  await page.reload();
  await expect(page.getByRole("radio").nth(1)).toBeChecked();
});
