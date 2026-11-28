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
  const subtitles = page.locator(".segments article");
  await expect(subtitles).toHaveCount(1);
  const subtitle = subtitles.first();
  await expect(subtitle.locator(".review-arabic")).not.toBeEmpty();
  await expect(subtitle.locator(".review-french")).not.toBeEmpty();
  await expect(subtitle.getByRole("button")).toHaveCount(1);
  await expect(subtitle.getByRole("button")).toHaveText("00:00 — 00:04");
  await expect(subtitle.getByRole("textbox")).toHaveCount(0);
  const french = await subtitle.locator(".review-french").textContent();
  await page.reload();
  await expect(subtitle.locator(".review-french")).toHaveText(french!);
  await expect(page).toHaveURL(/\/projets\/fixture$/);
  await expect(
    page.getByRole("button", { name: "Créer la vidéo", exact: true }),
  ).toBeEnabled();
  await expect(
    page.getByRole("checkbox", { name: "Ajouter une version doublée" }),
  ).toBeDisabled();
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
