import { test, expect } from "@playwright/test";

test.use({ video: { mode: "on", size: { width: 1280, height: 960 } } });

for (const [name, viewport] of [
  ["desktop", { width: 1280, height: 960 }],
  ["pixel", { width: 412, height: 915 }],
] as const) {
  test.describe(name, () => {
    test.use({ viewport });
    test("personalization saves, survives navigation, and resets each field", async ({
      page,
    }, testInfo) => {
      await page.goto("/projets");
      await page.getByRole("button", { name: "Compte test alice" }).click();
      await page.getByRole("button", { name: "Compte", exact: true }).click();
      await page
        .getByRole("button", { name: "Personnalisation", exact: true })
        .click();
      await expect(page).toHaveURL(/\/compte\/personnalisation$/);
      const correction = page.getByLabel("Vos consignes de correction");
      const translation = page.getByLabel("Vos consignes de traduction");
      await expect(correction).toBeEnabled();
      await correction.fill(
        "Le conférencier s’appelle عبد الرحمن. Conserve cette orthographe.",
      );
      await translation.click();
      await expect(page.getByRole("status")).toHaveText("Enregistré");
      await translation.fill(
        "Utilise un français simple. Traduis التقوى par « piété ».",
      );
      await page
        .getByRole("heading", { name: "Traduction en français", exact: true })
        .click();
      await expect(page.getByRole("status")).toHaveText("Enregistré");
      await page.waitForTimeout(900);
      await page.screenshot({
        path: testInfo.outputPath(`${name}-instructions.png`),
        fullPage: true,
      });
      await page.reload();
      await expect(correction).toHaveValue(/عبد الرحمن/);
      await expect(translation).toHaveValue(/piété/);
      // Navigating directly from a focused field must await the last edit.
      await translation.fill(
        "Traduis التقوى par « piété ». Évite les mots compliqués.",
      );
      await page.getByRole("button", { name: "← Retour", exact: true }).click();
      await expect(page).toHaveURL(/\/projets$/);
      await page.goto("/compte/personnalisation");
      await expect(translation).toHaveValue(/Évite les mots compliqués/);
      await page.waitForTimeout(700);
      await page
        .locator("section")
        .filter({
          has: page.getByRole("heading", {
            name: "Correction de l’arabe",
            exact: true,
          }),
        })
        .last()
        .getByRole("button", { name: "Effacer ces consignes" })
        .click();
      await expect(correction).toHaveValue("");
      await expect(translation).toHaveValue(/Évite les mots compliqués/);
      await page
        .locator("section")
        .filter({
          has: page.getByRole("heading", {
            name: "Traduction en français",
            exact: true,
          }),
        })
        .last()
        .getByRole("button", { name: "Effacer ces consignes" })
        .click();
      await expect(page.getByRole("status")).toHaveText("Enregistré");
      await page.reload();
      await expect(correction).toHaveValue("");
      await expect(translation).toHaveValue("");
      await expect(page.getByText(/prompt/i)).toHaveCount(0);
      expect(
        await page.evaluate(
          () => document.documentElement.scrollWidth <= innerWidth,
        ),
      ).toBe(true);
      await page.waitForTimeout(900);
    });
  });
}

test("failed save retains instructions and blocks navigation until retry", async ({
  page,
}) => {
  await page.goto("/compte/personnalisation");
  await page.getByRole("button", { name: "Compte test bob" }).click();
  const translation = page.getByLabel("Vos consignes de traduction");
  await expect(translation).toBeEnabled();
  let fail = true;
  await page.route("**/api/personalization", (route) => {
    if (fail && route.request().method() === "PUT")
      return route.fulfill({ status: 503, body: "Service indisponible" });
    return route.continue();
  });
  await translation.fill("Utilise des phrases simples.");
  await page.getByRole("button", { name: "← Retour", exact: true }).click();
  await expect(page).toHaveURL(/\/compte\/personnalisation$/);
  await expect(translation).toHaveValue("Utilise des phrases simples.");
  await expect(
    page.getByRole("alert").filter({ hasText: "Enregistrement impossible" }),
  ).toBeVisible();
  fail = false;
  await page.getByRole("button", { name: "← Retour", exact: true }).click();
  await expect(page).toHaveURL(/\/projets$/);
  await page.goto("/compte/personnalisation");
  await expect(translation).toHaveValue("Utilise des phrases simples.");
  await translation.fill("");
  await translation.blur();
  await expect(page.getByRole("status")).toHaveText("Enregistré");
});

test("saving keeps both instruction fields visible after save and reload", async ({
  page,
}) => {
  await page.goto("/compte/personnalisation");
  await page.getByRole("button", { name: "Compte test alice" }).click();
  const correction = page.getByLabel("Vos consignes de correction");
  const translation = page.getByLabel("Vos consignes de traduction");
  await expect(correction).toBeEnabled();
  const arabicInstruction =
    "Le conférencier s’appelle عبد الرحمن. Conserve cette orthographe.";
  const frenchInstruction =
    "Utilise un français simple. Traduis التقوى par « piété ».";
  await correction.fill(arabicInstruction);
  await correction.blur();
  await expect(page.getByRole("status")).toHaveText("Enregistré");
  await expect(correction).toHaveValue(arabicInstruction);
  await page.waitForTimeout(2000);
  await translation.fill(frenchInstruction);
  await translation.blur();
  await expect(page.getByRole("status")).toHaveText("Enregistré");
  await expect(correction).toHaveValue(arabicInstruction);
  await expect(translation).toHaveValue(frenchInstruction);
  await page.waitForTimeout(2000);
  await page.reload();
  await expect(correction).toHaveValue(arabicInstruction);
  await expect(translation).toHaveValue(frenchInstruction);
  await correction.scrollIntoViewIfNeeded();
  await page.waitForTimeout(2000);
  await translation.scrollIntoViewIfNeeded();
  await page.waitForTimeout(2000);
});
